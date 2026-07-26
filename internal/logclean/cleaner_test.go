package logclean

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

func newWorker(t *testing.T) (*Worker, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &Worker{Store: st}, st
}

// ---------------------------------------------------------------------------
// SetInterval / Interval
// ---------------------------------------------------------------------------

func TestSetIntervalClamps(t *testing.T) {
	cases := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"negative", -time.Hour, time.Minute},
		{"zero", 0, time.Minute},
		{"one nanosecond", time.Nanosecond, time.Minute},
		{"just below min", time.Minute - time.Nanosecond, time.Minute},
		{"exactly min", time.Minute, time.Minute},
		{"just above min", time.Minute + time.Nanosecond, time.Minute + time.Nanosecond},
		{"mid range", 90 * time.Minute, 90 * time.Minute},
		{"just below max", 24*time.Hour - time.Nanosecond, 24*time.Hour - time.Nanosecond},
		{"exactly max", 24 * time.Hour, 24 * time.Hour},
		{"just above max", 24*time.Hour + time.Nanosecond, 24 * time.Hour},
		{"far above max", 30 * 24 * time.Hour, 24 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &Worker{}
			w.SetInterval(tc.in)
			if got := w.Interval(); got != tc.want {
				t.Fatalf("SetInterval(%v) -> Interval() = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestIntervalDefaultsToHourWhenUnset(t *testing.T) {
	w := &Worker{}
	if got := w.Interval(); got != time.Hour {
		t.Fatalf("unset Interval() = %v, want 1h", got)
	}
}

// TestSetIntervalKicksLoopWithoutBlocking pins that SetInterval never blocks:
// the kick channel is buffered size 1 and sends are non-blocking, so repeated
// changes with no reader must still return.
func TestSetIntervalKicksLoopWithoutBlocking(t *testing.T) {
	w := &Worker{}
	w.kick = make(chan struct{}, 1)
	for i := 0; i < 10; i++ {
		w.SetInterval(time.Duration(i+2) * time.Minute)
	}
	if got := w.Interval(); got != 11*time.Minute {
		t.Fatalf("Interval() = %v, want 11m", got)
	}
	select {
	case <-w.kick:
	default:
		t.Fatal("SetInterval did not signal the loop")
	}
}

// ---------------------------------------------------------------------------
// SetKeep / KeepRequest / KeepSchedule
// ---------------------------------------------------------------------------

func TestSetKeepClamps(t *testing.T) {
	cases := []struct {
		name         string
		req, sched   int
		wantR, wantS int
	}{
		{"both mid range", 5000, 20000, 5000, 20000},
		{"request below min", 99, 20000, 100, 20000},
		{"request zero", 0, 20000, 100, 20000},
		{"request negative", -10, 20000, 100, 20000},
		{"request exactly min", 100, 20000, 100, 20000},
		{"request just inside min", 101, 20000, 101, 20000},
		{"request exactly max", 1_000_000, 20000, 1_000_000, 20000},
		{"request just above max", 1_000_001, 20000, 1_000_000, 20000},
		{"request far above max", 50_000_000, 20000, 1_000_000, 20000},
		{"schedule exactly min", 5000, 100, 5000, 100},
		{"schedule exactly max", 5000, 3_000_000, 5000, 3_000_000},
		{"schedule just above max", 5000, 3_000_001, 5000, 3_000_000},
		// schedule < 100 is not clamped to 100 — it derives from request*3.
		{"schedule below min derives", 5000, 99, 5000, 15000},
		{"schedule zero derives", 7000, 0, 7000, 21000},
		{"schedule negative derives", 200, -1, 200, 600},
		// derive runs *after* the request clamp, then the schedule cap applies.
		{"derive from clamped request", 50, 0, 100, 300},
		{"derive hits schedule cap", 5_000_000, 0, 1_000_000, 3_000_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &Worker{}
			w.SetKeep(tc.req, tc.sched)
			if got := w.KeepRequest(); got != tc.wantR {
				t.Fatalf("SetKeep(%d, %d) KeepRequest() = %d, want %d", tc.req, tc.sched, got, tc.wantR)
			}
			if got := w.KeepSchedule(); got != tc.wantS {
				t.Fatalf("SetKeep(%d, %d) KeepSchedule() = %d, want %d", tc.req, tc.sched, got, tc.wantS)
			}
		})
	}
}

func TestKeepDefaultsWhenUnset(t *testing.T) {
	w := &Worker{}
	if got := w.KeepRequest(); got != 5000 {
		t.Fatalf("unset KeepRequest() = %d, want 5000", got)
	}
	if got := w.KeepSchedule(); got != 15000 {
		t.Fatalf("unset KeepSchedule() = %d, want 3x KeepRequest (15000)", got)
	}
}

func TestSetKeepIsIdempotent(t *testing.T) {
	w := &Worker{}
	w.SetKeep(300, 0) // derives 900
	w.SetKeep(w.KeepRequest(), w.KeepSchedule())
	if w.KeepRequest() != 300 || w.KeepSchedule() != 900 {
		t.Fatalf("re-applying read-back values drifted: %d/%d, want 300/900",
			w.KeepRequest(), w.KeepSchedule())
	}
}

// ---------------------------------------------------------------------------
// SeedLastRunAt
// ---------------------------------------------------------------------------

func TestSeedLastRunAtOnlyOnce(t *testing.T) {
	w := &Worker{}
	if got := w.LastRunAt(); got != nil {
		t.Fatalf("fresh LastRunAt() = %v, want nil", got)
	}

	first := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w.SeedLastRunAt(first)
	got := w.LastRunAt()
	if got == nil || !got.Equal(first) {
		t.Fatalf("LastRunAt() = %v, want %v", got, first)
	}
	if loc := got.Location(); loc != time.UTC {
		t.Fatalf("LastRunAt() location = %v, want UTC", loc)
	}

	// CompareAndSwap(0, ...) semantics: a second seed must not overwrite.
	second := time.Date(2027, 6, 7, 8, 9, 10, 0, time.UTC)
	w.SeedLastRunAt(second)
	got = w.LastRunAt()
	if got == nil || !got.Equal(first) {
		t.Fatalf("second seed overwrote: LastRunAt() = %v, want %v", got, first)
	}
}

func TestSeedLastRunAtIgnoresZeroTime(t *testing.T) {
	w := &Worker{}
	w.SeedLastRunAt(time.Time{})
	if got := w.LastRunAt(); got != nil {
		t.Fatalf("zero seed set LastRunAt() = %v, want nil", got)
	}
	// A later real seed must still work.
	real := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	w.SeedLastRunAt(real)
	if got := w.LastRunAt(); got == nil || !got.Equal(real) {
		t.Fatalf("LastRunAt() = %v, want %v", got, real)
	}
}

func TestSeedLastRunAtNormalizesTimezone(t *testing.T) {
	w := &Worker{}
	zone := time.FixedZone("UTC+8", 8*60*60)
	in := time.Date(2026, 1, 2, 12, 0, 0, 0, zone)
	w.SeedLastRunAt(in)
	got := w.LastRunAt()
	if got == nil || !got.Equal(in) {
		t.Fatalf("LastRunAt() = %v, want same instant as %v", got, in)
	}
	if got.Hour() != 4 {
		t.Fatalf("LastRunAt() = %v, want UTC hour 4", got)
	}
}

// TestSeedLastRunAtDoesNotOverrideCompletedRun: a Run already recorded a
// timestamp, so boot restore must not rewind it.
func TestSeedLastRunAtDoesNotOverrideCompletedRun(t *testing.T) {
	w, _ := newWorker(t)
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	afterRun := w.LastRunAt()
	if afterRun == nil {
		t.Fatal("Run did not set LastRunAt")
	}
	w.SeedLastRunAt(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	if got := w.LastRunAt(); got == nil || !got.Equal(*afterRun) {
		t.Fatalf("seed rewound LastRunAt: %v, want %v", got, afterRun)
	}
}

// ---------------------------------------------------------------------------
// Enabled
// ---------------------------------------------------------------------------

func TestSetEnabled(t *testing.T) {
	w := &Worker{}
	if w.Enabled() {
		t.Fatal("zero Worker should be disabled")
	}
	w.SetEnabled(true)
	if !w.Enabled() {
		t.Fatal("SetEnabled(true) not observed")
	}
	w.SetEnabled(false)
	if w.Enabled() {
		t.Fatal("SetEnabled(false) not observed")
	}
}

// ---------------------------------------------------------------------------
// Run
// ---------------------------------------------------------------------------

func seedRequestLogs(t *testing.T, st *store.Store, n int) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		err := st.InsertRequestLog(ctx, store.RequestLog{
			RequestID:  "req",
			Method:     "POST",
			Path:       "/v1/chat/completions",
			StatusCode: 200,
			Success:    true,
		})
		if err != nil {
			t.Fatalf("InsertRequestLog: %v", err)
		}
	}
}

func seedScheduleLogs(t *testing.T, st *store.Store, n int) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		if err := st.InsertScheduleLog(ctx, store.ScheduleLog{RequestID: "req", Action: "attempt"}); err != nil {
			t.Fatalf("InsertScheduleLog: %v", err)
		}
	}
}

func TestRunTrimsAndRecordsState(t *testing.T) {
	w, st := newWorker(t)
	ctx := context.Background()
	seedRequestLogs(t, st, 250)
	seedScheduleLogs(t, st, 300)
	w.SetKeep(100, 150)

	before := time.Now().UTC()
	res, err := w.Run(ctx)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res == nil {
		t.Fatal("Run returned nil result")
	}
	if res.RequestDeleted != 150 {
		t.Fatalf("RequestDeleted = %d, want 150", res.RequestDeleted)
	}
	if res.ScheduleDeleted != 150 {
		t.Fatalf("ScheduleDeleted = %d, want 150", res.ScheduleDeleted)
	}
	if res.RequestTotal != 100 || res.ScheduleTotal != 150 {
		t.Fatalf("totals = %d/%d, want 100/150", res.RequestTotal, res.ScheduleTotal)
	}

	reqN, schedN, err := st.LogCounts(ctx)
	if err != nil {
		t.Fatalf("LogCounts: %v", err)
	}
	if reqN != 100 || schedN != 150 {
		t.Fatalf("db counts = %d/%d, want 100/150", reqN, schedN)
	}

	// LastRunAt / LastDeleted must reflect this pass.
	last := w.LastRunAt()
	if last == nil {
		t.Fatal("LastRunAt = nil after Run")
	}
	if last.Before(before.Add(-time.Second)) || last.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("LastRunAt = %v, not within this test's window", last)
	}
	gotR, gotS := w.LastDeleted()
	if gotR != 150 || gotS != 150 {
		t.Fatalf("LastDeleted = %d/%d, want 150/150", gotR, gotS)
	}
	if w.Running() {
		t.Fatal("Running() still true after Run returned")
	}

	// The last-run meta is what runtimecfg re-seeds at boot.
	meta, err := st.GetMeta(ctx, "log_cleanup_last_at")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta == "" {
		t.Fatal("log_cleanup_last_at not persisted")
	}
	parsed, err := time.Parse(time.RFC3339, meta)
	if err != nil {
		t.Fatalf("log_cleanup_last_at = %q, not RFC3339: %v", meta, err)
	}
	if d := parsed.Sub(*last); d > time.Second || d < -time.Second {
		t.Fatalf("persisted %v differs from LastRunAt %v", parsed, last)
	}
}

func TestRunOnEmptyDBDeletesNothing(t *testing.T) {
	w, st := newWorker(t)
	ctx := context.Background()
	res, err := w.Run(ctx)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res == nil {
		t.Fatal("Run returned nil result")
	}
	if res.RequestDeleted != 0 || res.ScheduleDeleted != 0 {
		t.Fatalf("deleted %d/%d on empty db, want 0/0", res.RequestDeleted, res.ScheduleDeleted)
	}
	if w.LastRunAt() == nil {
		t.Fatal("LastRunAt = nil after an empty Run")
	}
	if v, _ := st.GetMeta(ctx, "log_cleanup_last_at"); v == "" {
		t.Fatal("log_cleanup_last_at not persisted for an empty Run")
	}
}

func TestRunUnderKeepLimitIsNoOp(t *testing.T) {
	w, st := newWorker(t)
	seedRequestLogs(t, st, 20)
	w.SetKeep(100, 300)
	res, err := w.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.RequestDeleted != 0 {
		t.Fatalf("RequestDeleted = %d, want 0", res.RequestDeleted)
	}
	if res.RequestTotal != 20 {
		t.Fatalf("RequestTotal = %d, want 20", res.RequestTotal)
	}
}

// TestRunIsSerialized pins the CompareAndSwap guard: while one Run holds the
// worker, a concurrent Run must return (nil, nil) rather than double-trim.
// Deterministic — the in-flight Run is parked on w.mu, which the test holds.
func TestRunIsSerialized(t *testing.T) {
	w, st := newWorker(t)
	ctx := context.Background()
	seedRequestLogs(t, st, 20)

	w.mu.Lock() // Run's own w.mu.Lock() will block here, after its CAS

	type result struct {
		res *store.TrimLogsResult
		err error
	}
	first := make(chan result, 1)
	go func() {
		res, err := w.Run(ctx)
		first <- result{res, err}
	}()

	// Wait for the goroutine to win the CAS. It cannot progress past w.mu, so
	// once Running() is true it stays true until we unlock.
	deadline := time.Now().Add(2 * time.Second)
	for !w.Running() {
		if time.Now().After(deadline) {
			w.mu.Unlock()
			t.Fatal("Run never marked the worker as running")
		}
		time.Sleep(time.Millisecond)
	}

	// Every concurrent attempt must lose.
	for i := 0; i < 3; i++ {
		res, err := w.Run(ctx)
		if res != nil || err != nil {
			w.mu.Unlock()
			t.Fatalf("concurrent Run #%d = (%v, %v), want (nil, nil)", i, res, err)
		}
	}

	w.mu.Unlock()
	got := <-first
	if got.err != nil {
		t.Fatalf("first Run: %v", got.err)
	}
	if got.res == nil {
		t.Fatal("first Run returned nil result")
	}
	if w.Running() {
		t.Fatal("Running() still true after the winner finished")
	}
	// The lock is free again and a later Run succeeds.
	res, err := w.Run(ctx)
	if err != nil || res == nil {
		t.Fatalf("Run after release = (%v, %v), want a result", res, err)
	}
}

func TestConcurrentRunsProduceOneWinner(t *testing.T) {
	w, st := newWorker(t)
	seedRequestLogs(t, st, 400)
	w.SetKeep(100, 300)

	const n = 8
	start := make(chan struct{})
	results := make(chan *store.TrimLogsResult, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			<-start
			res, err := w.Run(context.Background())
			results <- res
			errs <- err
		}()
	}
	close(start)

	var deleted int64
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res := <-results; res != nil {
			deleted += res.RequestDeleted
		}
	}
	// Whether one or several passes ran, exactly 300 rows can ever be deleted.
	if deleted != 300 {
		t.Fatalf("total RequestDeleted across concurrent runs = %d, want 300", deleted)
	}
	reqN, _, err := st.LogCounts(context.Background())
	if err != nil {
		t.Fatalf("LogCounts: %v", err)
	}
	if reqN != 100 {
		t.Fatalf("remaining request_logs = %d, want 100", reqN)
	}
}

func TestRunUsesCurrentKeepValues(t *testing.T) {
	w, st := newWorker(t)
	ctx := context.Background()
	seedRequestLogs(t, st, 500)

	w.SetKeep(300, 900)
	if _, err := w.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n, _, _ := st.LogCounts(ctx); n != 300 {
		t.Fatalf("after keep=300: %d rows, want 300", n)
	}

	w.SetKeep(100, 300)
	if _, err := w.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n, _, _ := st.LogCounts(ctx); n != 100 {
		t.Fatalf("after keep=100: %d rows, want 100", n)
	}
}

func TestRunErrorLeavesLastRunAtUntouched(t *testing.T) {
	w, st := newWorker(t)
	_ = st.Close() // every query fails from here

	res, err := w.Run(context.Background())
	if err == nil {
		t.Fatal("Run on a closed store = nil error, want failure")
	}
	if res != nil {
		t.Fatalf("Run returned %+v alongside an error", res)
	}
	if got := w.LastRunAt(); got != nil {
		t.Fatalf("failed Run set LastRunAt = %v, want nil", got)
	}
	if w.Running() {
		t.Fatal("Running() still true after a failed Run")
	}
}

// ---------------------------------------------------------------------------
// Start / loop
// ---------------------------------------------------------------------------

func TestStartSeedsDefaultsAndStopsWithContext(t *testing.T) {
	w, _ := newWorker(t)
	ctx, cancel := context.WithCancel(context.Background())
	w.Start(ctx)

	if got := w.Interval(); got != time.Hour {
		t.Fatalf("Start() Interval() = %v, want 1h default", got)
	}
	if got := w.KeepRequest(); got != 5000 {
		t.Fatalf("Start() KeepRequest() = %d, want 5000", got)
	}
	if got := w.KeepSchedule(); got != 15000 {
		t.Fatalf("Start() KeepSchedule() = %d, want 15000", got)
	}
	if w.kick == nil {
		t.Fatal("Start() did not create the kick channel")
	}
	// SetInterval is safe to call against a live loop.
	w.SetInterval(5 * time.Minute)
	if got := w.Interval(); got != 5*time.Minute {
		t.Fatalf("Interval() = %v, want 5m", got)
	}
	cancel()
	// The loop parks on a 30s startup timer; nothing to await, just prove that
	// cancel plus a settle does not trip the race detector or run a trim.
	time.Sleep(20 * time.Millisecond)
	if w.LastRunAt() != nil {
		t.Fatalf("loop ran a trim within 20ms, want the 30s startup delay")
	}
}

func TestStartPreservesConfiguredValues(t *testing.T) {
	w, _ := newWorker(t)
	w.SetInterval(10 * time.Minute)
	w.SetKeep(777, 2331)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Start(ctx)

	if got := w.Interval(); got != 10*time.Minute {
		t.Fatalf("Start() overwrote interval: %v", got)
	}
	if got := w.KeepRequest(); got != 777 {
		t.Fatalf("Start() overwrote keep_request: %d", got)
	}
	if got := w.KeepSchedule(); got != 2331 {
		t.Fatalf("Start() overwrote keep_schedule: %d", got)
	}
}
