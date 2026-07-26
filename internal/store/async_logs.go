package store

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// AsyncLogWriter buffers request/schedule log inserts to reduce SQLite write contention.
type AsyncLogWriter struct {
	store   *Store
	enabled bool
	log     *slog.Logger

	reqCh   chan RequestLog
	schCh   chan ScheduleLog
	wg      sync.WaitGroup
	once    sync.Once
	closed  chan struct{}
	stopped atomic.Bool // set in Close; post-Close inserts go straight to the store
}

func NewAsyncLogWriter(st *Store, enabled bool, log *slog.Logger) *AsyncLogWriter {
	if log == nil {
		log = slog.Default()
	}
	w := &AsyncLogWriter{
		store:   st,
		enabled: enabled,
		log:     log,
		reqCh:   make(chan RequestLog, 2048),
		schCh:   make(chan ScheduleLog, 4096),
		closed:  make(chan struct{}),
	}
	if enabled {
		w.wg.Add(1)
		go w.loop()
	}
	return w
}

func (w *AsyncLogWriter) Enabled() bool {
	return w != nil && w.enabled
}

func (w *AsyncLogWriter) InsertRequestLog(ctx context.Context, l RequestLog) error {
	if w == nil || !w.enabled || w.stopped.Load() {
		return w.store.InsertRequestLog(ctx, l)
	}
	select {
	case w.reqCh <- l:
		return nil
	default:
		// drop buffer pressure: fall back to sync write
		return w.store.InsertRequestLog(ctx, l)
	}
}

func (w *AsyncLogWriter) InsertScheduleLog(ctx context.Context, l ScheduleLog) error {
	if w == nil || !w.enabled || w.stopped.Load() {
		return w.store.InsertScheduleLog(ctx, l)
	}
	select {
	case w.schCh <- l:
		return nil
	default:
		return w.store.InsertScheduleLog(ctx, l)
	}
}

func (w *AsyncLogWriter) loop() {
	defer w.wg.Done()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-w.closed:
			w.drain()
			return
		case l := <-w.reqCh:
			if err := w.store.InsertRequestLog(context.Background(), l); err != nil {
				w.log.Warn("async request log", "err", err)
			}
		case l := <-w.schCh:
			if err := w.store.InsertScheduleLog(context.Background(), l); err != nil {
				w.log.Warn("async schedule log", "err", err)
			}
		case <-ticker.C:
			// keep loop responsive when idle
		}
	}
}

func (w *AsyncLogWriter) drain() {
	for {
		select {
		case l := <-w.reqCh:
			_ = w.store.InsertRequestLog(context.Background(), l)
		default:
			goto sched
		}
	}
sched:
	for {
		select {
		case l := <-w.schCh:
			_ = w.store.InsertScheduleLog(context.Background(), l)
		default:
			return
		}
	}
}

// Close flushes remaining buffered logs. Later Insert* calls write to the
// store synchronously instead of enqueueing into channels nobody consumes.
func (w *AsyncLogWriter) Close() {
	if w == nil || !w.enabled {
		return
	}
	w.once.Do(func() {
		// Divert new inserts before stopping the consumer so they cannot be
		// parked in the channels after the final drain.
		w.stopped.Store(true)
		close(w.closed)
		w.wg.Wait()
	})
}
