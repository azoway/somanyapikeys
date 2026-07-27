package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// importOne inserts a single key and returns its id (looked up by prefix).
func importOne(t *testing.T, st *Store, secret string, epID int64, prio int) int64 {
	t.Helper()
	ctx := context.Background()
	res, err := st.ImportKeys(ctx, ImportOpts{Keys: []string{secret}, EndpointID: epID, Priority: prio})
	if err != nil || res.Inserted != 1 {
		t.Fatalf("import %s: res=%+v err=%v", secret, res, err)
	}
	keys, _, err := st.ListKeys(ctx, KeyFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	want := KeyPrefix(secret)
	for _, k := range keys {
		if k.KeyPrefix == want {
			return k.ID
		}
	}
	t.Fatalf("imported key %s not found", secret)
	return 0
}

func TestPickCandidatesSuccessRateOrder(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "sr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	epID := eps[0].ID

	// Same priority + same status: order must follow Laplace-smoothed success rate
	// (s+1)/(s+f+2): good 91/102≈0.89, fresh 1/2=0.5, bad 11/102≈0.11.
	good := importOne(t, st, "sk-rate-good-aaaaaaaa", epID, 100) // 90/10
	bad := importOne(t, st, "sk-rate-bad-bbbbbbbb", epID, 100)   // 10/90
	fresh := importOne(t, st, "sk-rate-new-cccccccc", epID, 100) // 0/0 → 0.5

	for id, counts := range map[int64][2]int{good: {90, 10}, bad: {10, 90}} {
		if _, err := st.db.ExecContext(ctx,
			`UPDATE api_keys SET success_count = ?, fail_count = ? WHERE id = ?`,
			counts[0], counts[1], id); err != nil {
			t.Fatal(err)
		}
	}
	st.invalidateCandidateCache()

	cands, err := st.PickCandidates(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 3 {
		t.Fatalf("candidates=%d want 3", len(cands))
	}
	// Zero-sample key scores 0.5: between good and bad.
	if got := []int64{cands[0].ID, cands[1].ID, cands[2].ID}; got[0] != good || got[1] != fresh || got[2] != bad {
		t.Fatalf("order=%v want [%d %d %d] (good, fresh@0.5, bad)", got, good, fresh, bad)
	}

	// A single lucky success must not outrank a proven key (raw ratio would put lucky first).
	lucky := importOne(t, st, "sk-rate-lucky-eeeeeeee", epID, 100)
	if _, err := st.db.ExecContext(ctx,
		`UPDATE api_keys SET success_count = 1, fail_count = 0 WHERE id = ?`, lucky); err != nil {
		t.Fatal(err)
	}
	st.invalidateCandidateCache()
	cands, err = st.PickCandidates(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if cands[0].ID != good {
		t.Fatalf("first=%d want proven good %d (Laplace), got order starting with lucky/raw", cands[0].ID, good)
	}

	// Priority still dominates success rate.
	top := importOne(t, st, "sk-rate-top-dddddddd", epID, 200)
	if _, err := st.db.ExecContext(ctx,
		`UPDATE api_keys SET success_count = 0, fail_count = 99 WHERE id = ?`, top); err != nil {
		t.Fatal(err)
	}
	st.invalidateCandidateCache()
	cands, err = st.PickCandidates(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if cands[0].ID != top {
		t.Fatalf("priority 200 key must lead despite 0%% success, got id=%d", cands[0].ID)
	}
}

func TestSetKeyMaxInflight(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "mi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	id := importOne(t, st, "sk-maxinflight-aaaaaaaa", eps[0].ID, 100)

	k, err := st.GetKey(ctx, id)
	if err != nil || k == nil || k.MaxInflight != 0 {
		t.Fatalf("default max_inflight: key=%+v err=%v want 0", k, err)
	}

	if err := st.SetKeyMaxInflight(ctx, id, -1); err == nil {
		t.Fatal("negative max_inflight must be rejected")
	}
	if err := st.SetKeyMaxInflight(ctx, 999999, 1); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing key: err=%v want not found", err)
	}

	if err := st.SetKeyMaxInflight(ctx, id, 3); err != nil {
		t.Fatal(err)
	}
	k, err = st.GetKey(ctx, id)
	if err != nil || k == nil || k.MaxInflight != 3 {
		t.Fatalf("persisted max_inflight: key=%+v err=%v want 3", k, err)
	}
	// ListKeys carries it too (feeds the admin UI).
	keys, _, err := st.ListKeys(ctx, KeyFilter{Limit: 10})
	if err != nil || len(keys) != 1 || keys[0].MaxInflight != 3 {
		t.Fatalf("list max_inflight: keys=%+v err=%v", keys, err)
	}

	// Clamp at the upper bound.
	if err := st.SetKeyMaxInflight(ctx, id, 20000); err != nil {
		t.Fatal(err)
	}
	k, _ = st.GetKey(ctx, id)
	if k.MaxInflight != 10000 {
		t.Fatalf("clamp: max_inflight=%d want 10000", k.MaxInflight)
	}

	// Candidate cache must be invalidated so the scheduler sees the new cap.
	if _, err := st.PickCandidates(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKeyMaxInflight(ctx, id, 7); err != nil {
		t.Fatal(err)
	}
	cands, err := st.PickCandidates(ctx, 5)
	if err != nil || len(cands) != 1 || cands[0].MaxInflight != 7 {
		t.Fatalf("cands=%+v err=%v want max_inflight 7", cands, err)
	}
}

func TestPickCandidatesModelAffinityFallback(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "aff.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	epA := eps[0].ID
	epBObj, err := st.CreateEndpoint(ctx, "fallback", "https://1.1.1.1/v1")
	if err != nil {
		t.Fatal(err)
	}
	epB := epBObj.ID

	// Endpoint A advertises m1; endpoint B has no discovery data (still eligible).
	if err := st.ReplaceDiscoveredModels(ctx, epA, []DiscoveredModel{{ModelID: "m1"}}); err != nil {
		t.Fatal(err)
	}
	kA := importOne(t, st, "sk-affinity-aaaaaaaa", epA, 100)
	kB := importOne(t, st, "sk-affinity-bbbbbbbb", epB, 100)

	// Affinity: matching endpoint first, but the other endpoint stays in the chain.
	cands, err := st.PickCandidatesForModel(ctx, 10, "m1")
	if err != nil || len(cands) != 2 {
		t.Fatalf("cands=%d err=%v want 2", len(cands), err)
	}
	if cands[0].ID != kA || cands[1].ID != kB {
		t.Fatalf("order=[%d %d] want [%d %d]", cands[0].ID, cands[1].ID, kA, kB)
	}

	// Primary pool exhausted (key in cooldown) → fallback endpoint serves alone.
	until := time.Now().UTC().Add(time.Hour)
	if err := st.ApplyOutcome(ctx, kA, KeyOutcome{
		Status: StatusRateLimited, LastError: "429", CooldownUntil: &until,
	}); err != nil {
		t.Fatal(err)
	}
	cands, err = st.PickCandidatesForModel(ctx, 10, "m1")
	if err != nil || len(cands) != 1 || cands[0].ID != kB {
		t.Fatalf("fallback cands=%+v err=%v want only key %d", cands, err, kB)
	}
}
