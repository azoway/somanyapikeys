package probe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

type Worker struct {
	Store       *store.Store
	Pool        *keypool.Pool
	DefaultBase string // fallback if key has no endpoint
	Client      *http.Client
	Concurrency int
	Timeout     time.Duration
	Log         *slog.Logger

	enabled  atomic.Bool
	running  atomic.Bool
	interval atomic.Int64 // nanoseconds
	kick     chan struct{}
}

type RunResult struct {
	Total   int `json:"total"`
	Valid   int `json:"valid"`
	Invalid int `json:"invalid"`
	Other   int `json:"other"`
}

func (w *Worker) SetEnabled(v bool) {
	w.enabled.Store(v)
}

func (w *Worker) Enabled() bool {
	return w.enabled.Load()
}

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
		return 30 * time.Minute
	}
	return time.Duration(n)
}

func (w *Worker) Start(ctx context.Context) {
	if w.interval.Load() <= 0 {
		w.interval.Store(int64(30 * time.Minute))
	}
	w.kick = make(chan struct{}, 1)
	go w.loop(ctx)
}

func (w *Worker) loop(ctx context.Context) {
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
			continue
		case <-timer.C:
			if w.enabled.Load() {
				_, _ = w.RunAll(ctx)
			}
		}
	}
}

func (w *Worker) RunAll(ctx context.Context) (*RunResult, error) {
	keys, err := w.Store.ListEnabledForProbe(ctx)
	if err != nil {
		return nil, err
	}
	return w.runKeys(ctx, keys)
}

func (w *Worker) RunIDs(ctx context.Context, ids []int64) (*RunResult, error) {
	keys, err := w.Store.ListByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return w.runKeys(ctx, keys)
}

func (w *Worker) runKeys(ctx context.Context, keys []store.APIKey) (*RunResult, error) {
	if !w.running.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("probe already running")
	}
	defer w.running.Store(false)

	res := &RunResult{Total: len(keys)}
	if len(keys) == 0 {
		_ = w.Store.MarkProbeFinished(ctx)
		return res, nil
	}

	conc := w.Concurrency
	if conc < 1 {
		conc = 5
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, k := range keys {
		k := k
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ok, cr := w.probeOne(ctx, k)
			_ = w.Pool.RecordProbe(ctx, k.ID, cr, ok)
			mu.Lock()
			if ok {
				res.Valid++
			} else if cr.Status == store.StatusInvalid || cr.Status == store.StatusExhausted {
				res.Invalid++
			} else {
				res.Other++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	_ = w.Store.MarkProbeFinished(ctx)
	w.log().Info("probe finished", "total", res.Total, "valid", res.Valid, "invalid", res.Invalid, "other", res.Other)
	return res, nil
}

func (w *Worker) probeOne(ctx context.Context, k store.APIKey) (bool, keypool.ClassifyResult) {
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base := strings.TrimRight(k.EndpointURL, "/")
	if base == "" {
		base = strings.TrimRight(w.DefaultBase, "/")
	}
	url := base + "/models"
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return false, keypool.ClassifyResult{Status: store.StatusError, Message: err.Error(), Retryable: true}
	}
	req.Header.Set("Authorization", "Bearer "+k.Key)
	req.Header.Set("User-Agent", "somanyapikeys-probe/1.0")

	client := w.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, keypool.ClassifyResult{Status: store.StatusError, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return true, keypool.ClassifyResult{Status: store.StatusValid}
	}
	cr := keypool.Classify(resp.StatusCode, string(body))
	return false, cr
}

func (w *Worker) Running() bool {
	return w.running.Load()
}

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}
