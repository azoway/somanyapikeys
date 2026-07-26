package logclean

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

// dailyUsageKeepDays bounds the daily_usage rollup table. Fixed rather than a
// setting: at one year of retained chart data plus margin, the table stays tiny
// (rows = days × models × endpoints × access keys), so a knob would only add
// surface area.
const dailyUsageKeepDays = 400

// Worker periodically trims request_logs / schedule_logs to configured keep limits.
type Worker struct {
	Store *store.Store
	Log   *slog.Logger

	enabled      atomic.Bool
	running      atomic.Bool
	interval     atomic.Int64 // nanoseconds
	keepRequest  atomic.Int64
	keepSchedule atomic.Int64
	lastRunAt    atomic.Int64 // unix nano
	lastDeletedR atomic.Int64
	lastDeletedS atomic.Int64

	kick chan struct{}
	mu   sync.Mutex
}

func (w *Worker) SetEnabled(v bool) { w.enabled.Store(v) }
func (w *Worker) Enabled() bool     { return w.enabled.Load() }

func (w *Worker) SetInterval(d time.Duration) {
	if d < time.Minute {
		d = time.Minute
	}
	if d > 24*time.Hour {
		d = 24 * time.Hour
	}
	w.interval.Store(int64(d))
	if w.kick != nil {
		select {
		case w.kick <- struct{}{}:
		default:
		}
	}
}

func (w *Worker) Interval() time.Duration {
	n := w.interval.Load()
	if n <= 0 {
		return time.Hour
	}
	return time.Duration(n)
}

func (w *Worker) SetKeep(request, schedule int) {
	if request < 100 {
		request = 100
	}
	if request > 1_000_000 {
		request = 1_000_000
	}
	if schedule < 100 {
		schedule = request * 3
	}
	if schedule > 3_000_000 {
		schedule = 3_000_000
	}
	w.keepRequest.Store(int64(request))
	w.keepSchedule.Store(int64(schedule))
}

func (w *Worker) KeepRequest() int {
	n := int(w.keepRequest.Load())
	if n <= 0 {
		return 5000
	}
	return n
}

func (w *Worker) KeepSchedule() int {
	n := int(w.keepSchedule.Load())
	if n <= 0 {
		return w.KeepRequest() * 3
	}
	return n
}

func (w *Worker) Running() bool { return w.running.Load() }

// SeedLastRunAt restores the persisted last-run timestamp at boot so the
// dashboard does not show "never ran" after a restart.
func (w *Worker) SeedLastRunAt(t time.Time) {
	if t.IsZero() {
		return
	}
	w.lastRunAt.CompareAndSwap(0, t.UTC().UnixNano())
}

func (w *Worker) LastRunAt() *time.Time {
	n := w.lastRunAt.Load()
	if n <= 0 {
		return nil
	}
	t := time.Unix(0, n).UTC()
	return &t
}

func (w *Worker) LastDeleted() (req, sched int64) {
	return w.lastDeletedR.Load(), w.lastDeletedS.Load()
}

func (w *Worker) Start(ctx context.Context) {
	if w.interval.Load() <= 0 {
		w.interval.Store(int64(time.Hour))
	}
	if w.keepRequest.Load() <= 0 {
		w.keepRequest.Store(5000)
	}
	if w.keepSchedule.Load() <= 0 {
		w.keepSchedule.Store(15000)
	}
	w.kick = make(chan struct{}, 1)
	go w.loop(ctx)
}

func (w *Worker) loop(ctx context.Context) {
	// Run once shortly after start so oversized DBs shrink without waiting a full interval.
	startup := time.NewTimer(30 * time.Second)
	defer startup.Stop()
	select {
	case <-ctx.Done():
		return
	case <-startup.C:
		if w.enabled.Load() {
			_, _ = w.Run(ctx)
		}
	}

	for {
		d := w.Interval()
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-w.kick:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			// Interval/settings changed — restart wait with new interval.
			continue
		case <-timer.C:
			if w.enabled.Load() {
				_, _ = w.Run(ctx)
			}
		}
	}
}

// Run performs one trim pass. Concurrent runs are serialized.
func (w *Worker) Run(ctx context.Context) (*store.TrimLogsResult, error) {
	if !w.running.CompareAndSwap(false, true) {
		return nil, nil
	}
	defer w.running.Store(false)

	w.mu.Lock()
	defer w.mu.Unlock()

	opts := store.TrimLogsOpts{
		KeepRequest:  w.KeepRequest(),
		KeepSchedule: w.KeepSchedule(),
	}
	res, err := w.Store.TrimLogs(ctx, opts)
	if err != nil {
		if w.Log != nil {
			w.Log.Error("log cleanup failed", "err", err)
		}
		return nil, err
	}
	// Bound the daily_usage rollup alongside the log trim. Failure here must
	// not fail the pass — the trim already succeeded.
	if n, err := w.Store.PurgeDailyUsageOlderThan(ctx, dailyUsageKeepDays); err != nil {
		if w.Log != nil {
			w.Log.Warn("daily_usage purge failed", "err", err)
		}
	} else if n > 0 && w.Log != nil {
		w.Log.Info("daily_usage purge", "deleted", n, "keep_days", dailyUsageKeepDays)
	}
	w.lastRunAt.Store(time.Now().UTC().UnixNano())
	if res != nil {
		w.lastDeletedR.Store(res.RequestDeleted)
		w.lastDeletedS.Store(res.ScheduleDeleted)
		if w.Log != nil && (res.RequestDeleted > 0 || res.ScheduleDeleted > 0) {
			w.Log.Info("log cleanup",
				"request_deleted", res.RequestDeleted,
				"schedule_deleted", res.ScheduleDeleted,
				"request_total", res.RequestTotal,
				"schedule_total", res.ScheduleTotal,
				"keep_request", opts.KeepRequest,
				"keep_schedule", opts.KeepSchedule,
			)
		}
		_ = w.Store.SetMeta(ctx, "log_cleanup_last_at", time.Now().UTC().Format(time.RFC3339))
	}
	return res, nil
}
