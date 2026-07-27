package keypool

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		body   string
		status string
		retry  bool
	}{
		{"ok", 200, `{"id":"1"}`, store.StatusValid, false},
		{"unauth", 401, `{"error":"invalid api key"}`, store.StatusInvalid, true},
		{"forbid", 403, `forbidden`, store.StatusInvalid, true},
		{"quota_on_401", 401, `insufficient quota`, store.StatusExhausted, true},
		{"rate", 429, `rate limit exceeded`, store.StatusRateLimited, true},
		{"quota_429", 429, `quota exceeded`, store.StatusExhausted, true},
		{"payment", 402, `payment required`, store.StatusExhausted, true},
		{"server", 503, `unavailable`, store.StatusError, true},
		{"nvidia_capacity", 503, `ResourceExhausted: Worker local total request limit reached (48/48)`, store.StatusRateLimited, true},
		{"capacity_429", 429, `worker local total request limit reached`, store.StatusRateLimited, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cr := Classify(tc.code, tc.body)
			if cr.Status != tc.status {
				t.Fatalf("status want %s got %s", tc.status, cr.Status)
			}
			if cr.Retryable != tc.retry {
				t.Fatalf("retry want %v got %v", tc.retry, cr.Retryable)
			}
		})
	}
}

func TestClassifyCapacityFlag(t *testing.T) {
	cr := Classify(503, `{"error":{"message":"ResourceExhausted: Worker local total request limit reached (48/48)","type":"Service Unavailable","code":503}}`)
	if !cr.Capacity {
		t.Fatal("expected Capacity=true for NVIDIA worker limit")
	}
	if cr.Status != store.StatusRateLimited {
		t.Fatalf("status want rate_limited got %s", cr.Status)
	}
	// Generic 503 must not be capacity.
	cr2 := Classify(503, `service unavailable`)
	if cr2.Capacity {
		t.Fatal("generic 503 should not set Capacity")
	}
}

func TestRecordFailureCapacitySkipsFailCount(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cap.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	res, err := st.ImportKeys(ctx, store.ImportOpts{
		Keys: []string{"sk-cap-skip-fail-aaaaaaa"}, EndpointID: eps[0].ID, Priority: 100,
	})
	if err != nil || res.Inserted != 1 {
		t.Fatalf("import: %+v %v", res, err)
	}
	keys, _, _ := st.ListKeys(ctx, store.KeyFilter{Limit: 10})
	id := keys[0].ID
	p := New(st, Config{})
	cr := Classify(503, "worker local total request limit reached")
	if !cr.Capacity {
		t.Fatal("expected capacity classify")
	}
	if err := p.RecordFailure(ctx, id, cr); err != nil {
		t.Fatal(err)
	}
	if err := p.RecordFailure(ctx, id, cr); err != nil {
		t.Fatal(err)
	}
	keys, _, _ = st.ListKeys(ctx, store.KeyFilter{Limit: 10})
	var got store.APIKey
	for _, k := range keys {
		if k.ID == id {
			got = k
		}
	}
	if got.FailCount != 0 {
		t.Fatalf("capacity failures must not bump fail_count, got %d", got.FailCount)
	}
	// Capacity must not demote status either — rate_limited ranks below valid
	// and would poison quality-aware ordering across the pool.
	if got.Status != store.StatusValid {
		t.Fatalf("status=%q want valid (capacity must not demote ranking status)", got.Status)
	}
}

func TestNextCandidatesPreservesStatusBands(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "rr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	// Two same-priority keys: one proven valid, one rate_limited.
	res, err := st.ImportKeys(ctx, store.ImportOpts{
		Keys:       []string{"sk-rr-valid-aaaaaaaaaaaa", "sk-rr-rl-bbbbbbbbbbbb"},
		EndpointID: eps[0].ID, Priority: 50,
	})
	if err != nil || res.Inserted != 2 {
		t.Fatalf("import: %+v %v", res, err)
	}
	keys, _, _ := st.ListKeys(ctx, store.KeyFilter{Limit: 10})
	if len(keys) < 2 {
		t.Fatal("need 2 keys")
	}
	// Make first key a strong valid winner, second rate_limited (still eligible).
	if err := st.ApplyOutcome(ctx, keys[0].ID, store.KeyOutcome{
		Status: store.StatusValid, Success: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ApplyOutcome(ctx, keys[0].ID, store.KeyOutcome{
		Status: store.StatusValid, Success: true,
	}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(-time.Minute) // expired cooldown — still eligible
	if err := st.ApplyOutcome(ctx, keys[1].ID, store.KeyOutcome{
		Status: store.StatusRateLimited, LastError: "429", CooldownUntil: &until,
	}); err != nil {
		t.Fatal(err)
	}
	validID, rlID := keys[0].ID, keys[1].ID

	p := New(st, Config{})
	// Many picks: valid key must always come before rate_limited when both eligible.
	for i := 0; i < 20; i++ {
		cands, err := p.NextCandidates(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		vi, ri := -1, -1
		for j, k := range cands {
			if k.ID == validID {
				vi = j
			}
			if k.ID == rlID {
				ri = j
			}
		}
		if vi < 0 || ri < 0 {
			t.Fatalf("pick %d missing keys: cands=%+v", i, cands)
		}
		if vi > ri {
			t.Fatalf("pick %d: valid key at %d after rate_limited at %d — RR must not cross status bands", i, vi, ri)
		}
	}
}
