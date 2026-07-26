package runtimecfg

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/store"
)

// fixture wires a real store plus real (unstarted) workers so the tests pin the
// behaviour operators actually get, not a mock's.
type fixture struct {
	m    *Manager
	st   *store.Store
	pr   *probe.Worker
	pool *keypool.Pool
	lc   *logclean.Worker
	cfg  *config.Config
}

// baseCfg is the "env default" side of the restore precedence contract. Values
// are deliberately non-default and in-bounds so an override is unambiguous.
func baseCfg() *config.Config {
	return &config.Config{
		ProbeEnabled:       true,
		ProbeSmart:         false,
		ProbeInterval:      30 * time.Minute,
		ProbeAutoDisable:   true,
		LogCleanupEnabled:  false,
		LogCleanupInterval: 2 * time.Hour,
		LogKeepRequest:     1234,
		LogKeepSchedule:    4321,
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := baseCfg()
	pool := keypool.New(st, keypool.Config{})
	pr := &probe.Worker{Store: st, Pool: pool}
	lc := &logclean.Worker{Store: st}
	return &fixture{
		m:    &Manager{Store: st, Probe: pr, Pool: pool, LogClean: lc, Cfg: cfg},
		st:   st,
		pr:   pr,
		pool: pool,
		lc:   lc,
		cfg:  cfg,
	}
}

// snapshot is the full live-worker state Apply/Restore may touch.
type snapshot struct {
	probeEnabled bool
	probeSmart   bool
	probeIval    time.Duration
	autoDisable  bool
	lcEnabled    bool
	lcIval       time.Duration
	keepReq      int
	keepSched    int
}

func (f *fixture) snap() snapshot {
	return snapshot{
		probeEnabled: f.pr.Enabled(),
		probeSmart:   f.pr.Smart(),
		probeIval:    f.pr.Interval(),
		autoDisable:  f.pool.AutoDisable(),
		lcEnabled:    f.lc.Enabled(),
		lcIval:       f.lc.Interval(),
		keepReq:      f.lc.KeepRequest(),
		keepSched:    f.lc.KeepSchedule(),
	}
}

// allMetaKeys is every key this package may persist; used to prove that a
// rejected patch wrote nothing.
var allMetaKeys = []string{
	KeyProbeEnabled, KeyProbeAutoDisable, KeyProbeInterval, KeyProbeSmart,
	KeyLogCleanupEnabled, KeyLogCleanupInterval, KeyLogKeepRequest,
	KeyLogKeepSchedule, KeyLogCleanupLastAt,
}

func (f *fixture) metaSnap(t *testing.T, ctx context.Context) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, k := range allMetaKeys {
		v, err := f.st.GetMeta(ctx, k)
		if err != nil {
			t.Fatalf("GetMeta(%q): %v", k, err)
		}
		out[k] = v
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// ---------------------------------------------------------------------------
// Apply: bounds
// ---------------------------------------------------------------------------

func TestApplyProbeIntervalBounds(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ok   bool
		want time.Duration
	}{
		{"exactly min", "1m", true, time.Minute},
		{"just inside min", "1m1s", true, time.Minute + time.Second},
		{"just outside min", "59s", false, 0},
		{"far below min", "1s", false, 0},
		{"exactly max", "365d", true, 365 * 24 * time.Hour},
		{"exactly max in hours", "8760h", true, 365 * 24 * time.Hour},
		{"just inside max", "364d", true, 364 * 24 * time.Hour},
		{"just outside max", "8760h1s", false, 0},
		{"far above max", "366d", false, 0},
		{"mid range", "30m", true, 30 * time.Minute},
		{"day unit", "7d", true, 7 * 24 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			before := f.snap()
			beforeMeta := f.metaSnap(t, ctx)

			err := f.m.Apply(ctx, Patch{ProbeInterval: ptr(tc.in)})
			if tc.ok {
				if err != nil {
					t.Fatalf("Apply(%q) = %v, want nil", tc.in, err)
				}
				if got := f.pr.Interval(); got != tc.want {
					t.Fatalf("probe interval = %v, want %v", got, tc.want)
				}
				if v, _ := f.st.GetMeta(ctx, KeyProbeInterval); v != tc.want.String() {
					t.Fatalf("persisted %s = %q, want %q", KeyProbeInterval, v, tc.want.String())
				}
				return
			}
			assertValidation(t, err)
			assertUnchanged(t, before, f.snap())
			assertMetaUnchanged(t, beforeMeta, f.metaSnap(t, ctx))
		})
	}
}

func TestApplyLogCleanupIntervalBounds(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ok   bool
		want time.Duration
	}{
		{"exactly min", "1m", true, time.Minute},
		{"just inside min", "1m1s", true, time.Minute + time.Second},
		{"just outside min", "59s", false, 0},
		{"exactly max", "24h", true, 24 * time.Hour},
		{"exactly max as day", "1d", true, 24 * time.Hour},
		{"just inside max", "23h59m", true, 23*time.Hour + 59*time.Minute},
		{"just outside max", "24h1s", false, 0},
		{"far above max", "7d", false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			before := f.snap()
			beforeMeta := f.metaSnap(t, ctx)

			err := f.m.Apply(ctx, Patch{LogCleanupInterval: ptr(tc.in)})
			if tc.ok {
				if err != nil {
					t.Fatalf("Apply(%q) = %v, want nil", tc.in, err)
				}
				if got := f.lc.Interval(); got != tc.want {
					t.Fatalf("log cleanup interval = %v, want %v", got, tc.want)
				}
				if v, _ := f.st.GetMeta(ctx, KeyLogCleanupInterval); v != tc.want.String() {
					t.Fatalf("persisted %s = %q, want %q", KeyLogCleanupInterval, v, tc.want.String())
				}
				return
			}
			assertValidation(t, err)
			assertUnchanged(t, before, f.snap())
			assertMetaUnchanged(t, beforeMeta, f.metaSnap(t, ctx))
		})
	}
}

func TestApplyLogKeepBounds(t *testing.T) {
	cases := []struct {
		name  string
		patch Patch
		ok    bool
	}{
		{"request exactly min", Patch{LogKeepRequest: ptr(LogKeepRequestMin)}, true},
		{"request just inside min", Patch{LogKeepRequest: ptr(LogKeepRequestMin + 1)}, true},
		{"request just outside min", Patch{LogKeepRequest: ptr(LogKeepRequestMin - 1)}, false},
		{"request zero", Patch{LogKeepRequest: ptr(0)}, false},
		{"request negative", Patch{LogKeepRequest: ptr(-1)}, false},
		{"request exactly max", Patch{LogKeepRequest: ptr(LogKeepRequestMax)}, true},
		{"request just inside max", Patch{LogKeepRequest: ptr(LogKeepRequestMax - 1)}, true},
		{"request just outside max", Patch{LogKeepRequest: ptr(LogKeepRequestMax + 1)}, false},

		{"schedule exactly min", Patch{LogKeepSchedule: ptr(LogKeepScheduleMin)}, true},
		{"schedule just inside min", Patch{LogKeepSchedule: ptr(LogKeepScheduleMin + 1)}, true},
		{"schedule just outside min", Patch{LogKeepSchedule: ptr(LogKeepScheduleMin - 1)}, false},
		{"schedule exactly max", Patch{LogKeepSchedule: ptr(LogKeepScheduleMax)}, true},
		{"schedule just inside max", Patch{LogKeepSchedule: ptr(LogKeepScheduleMax - 1)}, true},
		{"schedule just outside max", Patch{LogKeepSchedule: ptr(LogKeepScheduleMax + 1)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			// Seed live keep values from env defaults so "unchanged" is meaningful.
			f.lc.SetKeep(f.cfg.LogKeepRequest, f.cfg.LogKeepSchedule)
			before := f.snap()
			beforeMeta := f.metaSnap(t, ctx)

			err := f.m.Apply(ctx, tc.patch)
			if tc.ok {
				if err != nil {
					t.Fatalf("Apply(%+v) = %v, want nil", tc.patch, err)
				}
				if tc.patch.LogKeepRequest != nil && f.lc.KeepRequest() != *tc.patch.LogKeepRequest {
					t.Fatalf("keep_request = %d, want %d", f.lc.KeepRequest(), *tc.patch.LogKeepRequest)
				}
				if tc.patch.LogKeepSchedule != nil && f.lc.KeepSchedule() != *tc.patch.LogKeepSchedule {
					t.Fatalf("keep_schedule = %d, want %d", f.lc.KeepSchedule(), *tc.patch.LogKeepSchedule)
				}
				// Both keep keys are persisted together.
				if v, _ := f.st.GetMeta(ctx, KeyLogKeepRequest); v == "" {
					t.Fatalf("%s not persisted", KeyLogKeepRequest)
				}
				if v, _ := f.st.GetMeta(ctx, KeyLogKeepSchedule); v == "" {
					t.Fatalf("%s not persisted", KeyLogKeepSchedule)
				}
				return
			}
			assertValidation(t, err)
			assertUnchanged(t, before, f.snap())
			assertMetaUnchanged(t, beforeMeta, f.metaSnap(t, ctx))
		})
	}
}

// TestApplyAtomicity pins the comment's promise: a patch carrying one bad field
// must not apply or persist any of its good fields.
func TestApplyAtomicity(t *testing.T) {
	cases := []struct {
		name  string
		patch Patch
	}{
		{
			name: "bad probe interval with good bools",
			patch: Patch{
				ProbeEnabled:     ptr(false),
				ProbeSmart:       ptr(true),
				ProbeAutoDisable: ptr(false),
				ProbeInterval:    ptr("1s"),
			},
		},
		{
			name: "bad log keep request with good everything else",
			patch: Patch{
				ProbeEnabled:       ptr(false),
				ProbeInterval:      ptr("45m"),
				LogCleanupEnabled:  ptr(true),
				LogCleanupInterval: ptr("10m"),
				LogKeepRequest:     ptr(LogKeepRequestMin - 1),
			},
		},
		{
			name: "bad log keep schedule last field",
			patch: Patch{
				ProbeSmart:         ptr(true),
				LogCleanupInterval: ptr("5m"),
				LogKeepRequest:     ptr(500),
				LogKeepSchedule:    ptr(LogKeepScheduleMax + 1),
			},
		},
		{
			name: "bad log cleanup interval",
			patch: Patch{
				ProbeEnabled:       ptr(false),
				LogCleanupInterval: ptr("48h"),
				LogKeepRequest:     ptr(777),
			},
		},
		{
			name: "garbage duration",
			patch: Patch{
				ProbeAutoDisable: ptr(false),
				ProbeInterval:    ptr("not-a-duration"),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			f.m.Restore(ctx) // start from env defaults
			before := f.snap()
			beforeMeta := f.metaSnap(t, ctx)

			err := f.m.Apply(ctx, tc.patch)
			assertValidation(t, err)
			assertUnchanged(t, before, f.snap())
			assertMetaUnchanged(t, beforeMeta, f.metaSnap(t, ctx))
		})
	}
}

func TestApplyValidPatchAppliesAndPersists(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.m.Restore(ctx)

	p := Patch{
		ProbeEnabled:       ptr(false),
		ProbeAutoDisable:   ptr(false),
		ProbeSmart:         ptr(true),
		ProbeInterval:      ptr("45m"),
		LogCleanupEnabled:  ptr(true),
		LogCleanupInterval: ptr("15m"),
		LogKeepRequest:     ptr(2000),
		LogKeepSchedule:    ptr(6000),
	}
	if err := f.m.Apply(ctx, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := f.snap()
	want := snapshot{
		probeEnabled: false, probeSmart: true, probeIval: 45 * time.Minute,
		autoDisable: false, lcEnabled: true, lcIval: 15 * time.Minute,
		keepReq: 2000, keepSched: 6000,
	}
	if got != want {
		t.Fatalf("live state = %+v, want %+v", got, want)
	}
	wantMeta := map[string]string{
		KeyProbeEnabled:       "false",
		KeyProbeAutoDisable:   "false",
		KeyProbeSmart:         "true",
		KeyProbeInterval:      (45 * time.Minute).String(),
		KeyLogCleanupEnabled:  "true",
		KeyLogCleanupInterval: (15 * time.Minute).String(),
		KeyLogKeepRequest:     "2000",
		KeyLogKeepSchedule:    "6000",
	}
	for k, want := range wantMeta {
		if v, _ := f.st.GetMeta(ctx, k); v != want {
			t.Fatalf("meta[%s] = %q, want %q", k, v, want)
		}
	}
}

// TestApplyPersistedValuesRoundTrip proves Apply writes values that Restore
// accepts — the two halves of the contract must agree on format and bounds.
func TestApplyPersistedValuesRoundTrip(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p := Patch{
		ProbeEnabled:       ptr(false),
		ProbeAutoDisable:   ptr(false),
		ProbeSmart:         ptr(true),
		ProbeInterval:      ptr("7d"),
		LogCleanupEnabled:  ptr(true),
		LogCleanupInterval: ptr("90m"),
		LogKeepRequest:     ptr(9999),
		LogKeepSchedule:    ptr(29997),
	}
	if err := f.m.Apply(ctx, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	applied := f.snap()

	// Fresh workers, same store: restore must reproduce the applied state even
	// though the env defaults say something different.
	f2 := &fixture{st: f.st, cfg: baseCfg()}
	f2.pool = keypool.New(f.st, keypool.Config{})
	f2.pr = &probe.Worker{Store: f.st, Pool: f2.pool}
	f2.lc = &logclean.Worker{Store: f.st}
	f2.m = &Manager{Store: f.st, Probe: f2.pr, Pool: f2.pool, LogClean: f2.lc, Cfg: f2.cfg}
	f2.m.Restore(ctx)

	if got := f2.snap(); got != applied {
		t.Fatalf("restored %+v, want applied %+v", got, applied)
	}
}

// ---------------------------------------------------------------------------
// Duration parsing
// ---------------------------------------------------------------------------

func TestParseDurationFlexible(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"30m", 30 * time.Minute, true},
		{"1h", time.Hour, true},
		{"7d", 7 * 24 * time.Hour, true},
		{"365d", 365 * 24 * time.Hour, true},
		{"1d12h", 36 * time.Hour, true},
		{"", 0, false},
		{"garbage", 0, false},
		{"30", 0, false},
		{"30 m", 0, false},
		{"-5m", 0, false}, // negative is below min
		{"d", 0, false},
		{"5x", 0, false},
		{"1e3", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseDuration(tc.in, ProbeIntervalMin, ProbeIntervalMax)
			if tc.ok {
				if err != nil {
					t.Fatalf("parseDuration(%q) = %v", tc.in, err)
				}
				if got != tc.want {
					t.Fatalf("parseDuration(%q) = %v, want %v", tc.in, got, tc.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("parseDuration(%q) = %v, want error", tc.in, got)
			}
		})
	}
}

func TestApplyGarbageDurationIsValidationError(t *testing.T) {
	for _, in := range []string{"", "garbage", "30", "5x", "1 hour"} {
		t.Run(in, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			assertValidation(t, f.m.Apply(ctx, Patch{ProbeInterval: ptr(in)}))
			assertValidation(t, f.m.Apply(ctx, Patch{LogCleanupInterval: ptr(in)}))
		})
	}
}

// TestApplyConcurrentPatchesStayConsistent races two Applies with different
// fields through one Manager. The keep values are read-modify-write over live
// worker state, so without the Manager mutex one PUT's field can be lost and
// DB can diverge from live state until the next restart.
func TestApplyConcurrentPatchesStayConsistent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.m.Restore(ctx)

	for i := 0; i < 200; i++ {
		req := LogKeepRequestMin + 1 + i
		sched := LogKeepScheduleMin + 1 + i
		var wg sync.WaitGroup
		var errReq, errSched error
		wg.Add(2)
		go func() {
			defer wg.Done()
			errReq = f.m.Apply(ctx, Patch{LogKeepRequest: ptr(req)})
		}()
		go func() {
			defer wg.Done()
			errSched = f.m.Apply(ctx, Patch{LogKeepSchedule: ptr(sched)})
		}()
		wg.Wait()
		if errReq != nil || errSched != nil {
			t.Fatalf("iteration %d: Apply errs = %v, %v", i, errReq, errSched)
		}
		if got := f.lc.KeepRequest(); got != req {
			t.Fatalf("iteration %d: live keep_request = %d, want %d (lost update)", i, got, req)
		}
		if got := f.lc.KeepSchedule(); got != sched {
			t.Fatalf("iteration %d: live keep_schedule = %d, want %d (lost update)", i, got, sched)
		}
		if v, _ := f.st.GetMeta(ctx, KeyLogKeepRequest); v != strconv.Itoa(req) {
			t.Fatalf("iteration %d: DB keep_request = %q, live = %d", i, v, req)
		}
		if v, _ := f.st.GetMeta(ctx, KeyLogKeepSchedule); v != strconv.Itoa(sched) {
			t.Fatalf("iteration %d: DB keep_schedule = %q, live = %d", i, v, sched)
		}
	}
}

// TestApplyReportsPersistFailure pins that a failed write is reported instead of
// returning 200 for a setting that silently reverts on the next restart. Apply
// persists in one transaction before touching the workers, so a persist failure
// must also leave live state untouched.
func TestApplyReportsPersistFailure(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.m.Restore(ctx)
	before := f.snap()
	_ = f.st.Close() // every meta write from here on fails

	err := f.m.Apply(ctx, Patch{ProbeInterval: ptr("45m")})
	if err == nil {
		t.Fatal("Apply = nil despite the settings not being persisted")
	}
	var ve *ValidationError
	if errors.As(err, &ve) {
		t.Fatalf("persist failure must not masquerade as a validation error: %v", err)
	}
	if got := f.snap(); got != before {
		t.Fatalf("live workers mutated despite persist failure:\n before %+v\n after  %+v", before, got)
	}
}

// ---------------------------------------------------------------------------
// Restore
// ---------------------------------------------------------------------------

func TestRestoreEnvDefaultsWithNoMeta(t *testing.T) {
	f := newFixture(t)
	f.m.Restore(context.Background())

	want := snapshot{
		probeEnabled: true, probeSmart: false, probeIval: 30 * time.Minute,
		autoDisable: true, lcEnabled: false, lcIval: 2 * time.Hour,
		keepReq: 1234, keepSched: 4321,
	}
	if got := f.snap(); got != want {
		t.Fatalf("restored %+v, want env defaults %+v", got, want)
	}
	if f.lc.LastRunAt() != nil {
		t.Fatalf("LastRunAt should be nil with no stored meta")
	}
}

func TestRestoreStoredMetaOverridesEnvDefaults(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	meta := map[string]string{
		KeyProbeEnabled:       "false",
		KeyProbeSmart:         "true",
		KeyProbeInterval:      "45m",
		KeyProbeAutoDisable:   "false",
		KeyLogCleanupEnabled:  "true",
		KeyLogCleanupInterval: "10m",
		KeyLogKeepRequest:     "777",
		KeyLogKeepSchedule:    "8888",
	}
	for k, v := range meta {
		if err := f.st.SetMeta(ctx, k, v); err != nil {
			t.Fatalf("SetMeta(%s): %v", k, err)
		}
	}
	f.m.Restore(ctx)

	want := snapshot{
		probeEnabled: false, probeSmart: true, probeIval: 45 * time.Minute,
		autoDisable: false, lcEnabled: true, lcIval: 10 * time.Minute,
		keepReq: 777, keepSched: 8888,
	}
	if got := f.snap(); got != want {
		t.Fatalf("restored %+v, want stored overrides %+v", got, want)
	}
}

// TestRestoreOutOfBoundsMetaIgnored is the important half of precedence: a bad
// stored value must fall back to the env default, never be applied or clamped.
func TestRestoreOutOfBoundsMetaIgnored(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{"probe interval below min", KeyProbeInterval, "1s"},
		{"probe interval above max", KeyProbeInterval, "366d"},
		{"probe interval garbage", KeyProbeInterval, "not-a-duration"},
		{"probe interval zero", KeyProbeInterval, "0s"},
		{"log interval below min", KeyLogCleanupInterval, "30s"},
		{"log interval above max", KeyLogCleanupInterval, "48h"},
		{"log interval garbage", KeyLogCleanupInterval, "soon"},
		{"keep request below min", KeyLogKeepRequest, "99"},
		{"keep request above max", KeyLogKeepRequest, "1000001"},
		{"keep request garbage", KeyLogKeepRequest, "many"},
		{"keep request negative", KeyLogKeepRequest, "-5"},
		{"keep schedule below min", KeyLogKeepSchedule, "99"},
		{"keep schedule above max", KeyLogKeepSchedule, "3000001"},
		{"keep schedule garbage", KeyLogKeepSchedule, "lots"},
	}
	envDefaults := snapshot{
		probeEnabled: true, probeSmart: false, probeIval: 30 * time.Minute,
		autoDisable: true, lcEnabled: false, lcIval: 2 * time.Hour,
		keepReq: 1234, keepSched: 4321,
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			if err := f.st.SetMeta(ctx, tc.key, tc.val); err != nil {
				t.Fatalf("SetMeta: %v", err)
			}
			f.m.Restore(ctx)
			if got := f.snap(); got != envDefaults {
				t.Fatalf("meta %s=%q leaked: got %+v, want env defaults %+v",
					tc.key, tc.val, got, envDefaults)
			}
		})
	}
}

func TestRestoreSeedsLogCleanLastRunAt(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	want := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := f.st.SetMeta(ctx, KeyLogCleanupLastAt, want.Format(time.RFC3339)); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	f.m.Restore(ctx)

	got := f.lc.LastRunAt()
	if got == nil {
		t.Fatal("LastRunAt = nil, want seeded value")
	}
	if !got.Equal(want) {
		t.Fatalf("LastRunAt = %v, want %v", got, want)
	}
}

func TestRestoreBadLastRunAtIgnored(t *testing.T) {
	for _, v := range []string{"yesterday", "2026-03-04", "", "1712000000"} {
		f := newFixture(t)
		ctx := context.Background()
		if v != "" {
			if err := f.st.SetMeta(ctx, KeyLogCleanupLastAt, v); err != nil {
				t.Fatalf("SetMeta: %v", err)
			}
		}
		f.m.Restore(ctx)
		if got := f.lc.LastRunAt(); got != nil {
			t.Fatalf("last_at=%q: LastRunAt = %v, want nil", v, got)
		}
	}
}

func TestBoolMetaSemantics(t *testing.T) {
	cases := []struct {
		stored  string // "" means the key is absent
		want    bool
		present bool
	}{
		{"", false, false},
		{"true", true, true},
		{"1", true, true},
		{"false", false, true},
		{"0", false, true},
		{"TRUE", false, true},  // only exact "true"/"1" are truthy
		{"True", false, true},  //
		{"yes", false, true},   //
		{" true", false, true}, // not trimmed
		{"2", false, true},
	}
	for _, tc := range cases {
		name := tc.stored
		if name == "" {
			name = "absent"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			if tc.stored != "" {
				if err := f.st.SetMeta(ctx, KeyProbeEnabled, tc.stored); err != nil {
					t.Fatalf("SetMeta: %v", err)
				}
			}
			got, ok := f.m.boolMeta(ctx, KeyProbeEnabled)
			if ok != tc.present || got != tc.want {
				t.Fatalf("boolMeta(%q) = (%v, %v), want (%v, %v)", tc.stored, got, ok, tc.want, tc.present)
			}
		})
	}
}

// TestRestoreAbsentBoolMetaKeepsEnvDefault checks the "present" flag is what
// guards the env default, for both polarities of the default.
func TestRestoreAbsentBoolMetaKeepsEnvDefault(t *testing.T) {
	for _, def := range []bool{true, false} {
		f := newFixture(t)
		f.cfg.ProbeEnabled = def
		f.cfg.ProbeSmart = def
		f.cfg.ProbeAutoDisable = def
		f.cfg.LogCleanupEnabled = def
		f.m.Restore(context.Background())

		if f.pr.Enabled() != def || f.pr.Smart() != def ||
			f.pool.AutoDisable() != def || f.lc.Enabled() != def {
			t.Fatalf("default=%v: got probe=%v smart=%v autodisable=%v logclean=%v",
				def, f.pr.Enabled(), f.pr.Smart(), f.pool.AutoDisable(), f.lc.Enabled())
		}
	}
}

// TestRestoreStoredFalseOverridesTrueDefault guards against a "zero value means
// absent" regression in boolMeta.
func TestRestoreStoredFalseOverridesTrueDefault(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.cfg.ProbeEnabled = true
	f.cfg.ProbeSmart = true
	f.cfg.ProbeAutoDisable = true
	f.cfg.LogCleanupEnabled = true
	for _, k := range []string{KeyProbeEnabled, KeyProbeSmart, KeyProbeAutoDisable, KeyLogCleanupEnabled} {
		if err := f.st.SetMeta(ctx, k, "false"); err != nil {
			t.Fatalf("SetMeta(%s): %v", k, err)
		}
	}
	f.m.Restore(ctx)
	if f.pr.Enabled() || f.pr.Smart() || f.pool.AutoDisable() || f.lc.Enabled() {
		t.Fatalf("stored false did not override true default: probe=%v smart=%v autodisable=%v logclean=%v",
			f.pr.Enabled(), f.pr.Smart(), f.pool.AutoDisable(), f.lc.Enabled())
	}
}

// ---------------------------------------------------------------------------
// Nil safety
// ---------------------------------------------------------------------------

func TestNilWorkersDoNotPanic(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	// Stored settings present too, so the override branches also run with nils.
	for k, v := range map[string]string{
		KeyProbeEnabled:       "true",
		KeyProbeSmart:         "true",
		KeyProbeInterval:      "45m",
		KeyProbeAutoDisable:   "true",
		KeyLogCleanupEnabled:  "true",
		KeyLogCleanupInterval: "10m",
		KeyLogKeepRequest:     "777",
		KeyLogKeepSchedule:    "8888",
		KeyLogCleanupLastAt:   time.Now().UTC().Format(time.RFC3339),
	} {
		if err := st.SetMeta(ctx, k, v); err != nil {
			t.Fatalf("SetMeta(%s): %v", k, err)
		}
	}

	pool := keypool.New(st, keypool.Config{})
	pr := &probe.Worker{Store: st, Pool: pool}
	lc := &logclean.Worker{Store: st}

	full := Patch{
		ProbeEnabled:       ptr(true),
		ProbeAutoDisable:   ptr(true),
		ProbeSmart:         ptr(true),
		ProbeInterval:      ptr("45m"),
		LogCleanupEnabled:  ptr(true),
		LogCleanupInterval: ptr("10m"),
		LogKeepRequest:     ptr(500),
		LogKeepSchedule:    ptr(1500),
	}

	mgrs := map[string]*Manager{
		"all nil workers": {Store: st, Cfg: baseCfg()},
		"nil probe":       {Store: st, Cfg: baseCfg(), Pool: pool, LogClean: lc},
		"nil pool":        {Store: st, Cfg: baseCfg(), Probe: pr, LogClean: lc},
		"nil logclean":    {Store: st, Cfg: baseCfg(), Probe: pr, Pool: pool},
		"only probe":      {Store: st, Cfg: baseCfg(), Probe: pr},
		"only logclean":   {Store: st, Cfg: baseCfg(), LogClean: lc},
	}
	for name, m := range mgrs {
		t.Run(name, func(t *testing.T) {
			m.Restore(ctx)
			if err := m.Apply(ctx, full); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			// A rejected patch must still be a ValidationError with nil workers.
			assertValidation(t, m.Apply(ctx, Patch{ProbeInterval: ptr("1s")}))
		})
	}
}

func TestNilManagerAndStore(t *testing.T) {
	var nilMgr *Manager
	nilMgr.Restore(context.Background()) // must not panic
	if err := nilMgr.Apply(context.Background(), Patch{}); err == nil {
		t.Fatal("nil Manager.Apply = nil, want validation error")
	} else {
		assertValidation(t, err)
	}

	noStore := &Manager{Cfg: baseCfg()}
	noStore.Restore(context.Background()) // must not panic
	assertValidation(t, noStore.Apply(context.Background(), Patch{ProbeEnabled: ptr(true)}))
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func assertValidation(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("got nil error, want *ValidationError")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v (%T) is not a *ValidationError", err, err)
	}
	if ve.Error() == "" {
		t.Fatal("ValidationError has empty message")
	}
}

func assertUnchanged(t *testing.T, before, after snapshot) {
	t.Helper()
	if before != after {
		t.Fatalf("live worker state changed on rejected patch:\n before %+v\n after  %+v", before, after)
	}
}

func assertMetaUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	for k, b := range before {
		if a := after[k]; a != b {
			t.Fatalf("meta %s changed on rejected patch: %q -> %q", k, b, a)
		}
	}
}
