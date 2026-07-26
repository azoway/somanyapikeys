package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestModelMapResolve(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	eps, _ := st.ListEndpoints(ctx)
	epID := eps[0].ID

	if _, err := st.CreateModelMap(ctx, "gpt-4o", "meta/llama-3.1-8b-instruct", 0, "global"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateModelMap(ctx, "gpt-4o", "google/gemma", epID, "scoped"); err != nil {
		t.Fatal(err)
	}

	// endpoint-scoped wins
	got, err := st.ResolveModelMap(ctx, "gpt-4o", epID)
	if err != nil || got != "google/gemma" {
		t.Fatalf("scoped got=%q err=%v", got, err)
	}
	// other endpoint falls back to global
	got, err = st.ResolveModelMap(ctx, "gpt-4o", epID+99)
	if err != nil || got != "meta/llama-3.1-8b-instruct" {
		t.Fatalf("global fallback got=%q err=%v", got, err)
	}
	// unmapped (no wildcard yet)
	got, err = st.ResolveModelMap(ctx, "unknown", epID)
	if err != nil || got != "" {
		t.Fatalf("unmapped got=%q", got)
	}

	// global "*" fallback
	if _, err := st.CreateModelMap(ctx, "*", "fallback/global", 0, "wildcard global"); err != nil {
		t.Fatal(err)
	}
	got, err = st.ResolveModelMap(ctx, "unknown", epID)
	if err != nil || got != "fallback/global" {
		t.Fatalf("global * got=%q err=%v", got, err)
	}
	// exact still beats "*"
	got, err = st.ResolveModelMap(ctx, "gpt-4o", epID)
	if err != nil || got != "google/gemma" {
		t.Fatalf("exact beats * got=%q err=%v", got, err)
	}
	// endpoint-scoped "*" beats global "*"
	if _, err := st.CreateModelMap(ctx, "*", "fallback/scoped", epID, "wildcard scoped"); err != nil {
		t.Fatal(err)
	}
	got, err = st.ResolveModelMap(ctx, "other-model", epID)
	if err != nil || got != "fallback/scoped" {
		t.Fatalf("scoped * got=%q err=%v", got, err)
	}
	// other endpoint still uses global "*"
	got, err = st.ResolveModelMap(ctx, "other-model", epID+99)
	if err != nil || got != "fallback/global" {
		t.Fatalf("other ep * got=%q err=%v", got, err)
	}
	// "*" must not appear in /v1/models list
	gw, err := st.ListGatewayModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range gw {
		if m.ID == "*" {
			t.Fatalf("wildcard must not be listed as public model")
		}
	}

	models := []DiscoveredModel{{ModelID: "a"}, {ModelID: "b"}, {ModelID: ""}}
	if err := st.ReplaceDiscoveredModels(ctx, epID, models); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListDiscoveredModels(ctx, epID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("discovered=%d", len(list))
	}
}

func TestTrimLogs(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	now := time.Now().UTC()
	for i := 0; i < 20; i++ {
		rid := fmt.Sprintf("r-%d", i)
		if err := st.InsertRequestLog(ctx, RequestLog{
			RequestID:  rid,
			Method:     "POST",
			Path:       "/v1/chat/completions",
			StatusCode: 200,
			Success:    true,
			CreatedAt:  now,
		}); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 2; j++ {
			if err := st.InsertScheduleLog(ctx, ScheduleLog{
				RequestID: rid,
				Attempt:   j + 1,
				KeyID:     1,
				KeyPrefix: "nvapi-xx",
				Action:    "selected",
				CreatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}

	reqN, schedN, err := st.LogCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reqN != 20 || schedN != 40 {
		t.Fatalf("counts req=%d sched=%d", reqN, schedN)
	}

	res, err := st.TrimLogs(ctx, TrimLogsOpts{KeepRequest: 5, KeepSchedule: 10})
	if err != nil {
		t.Fatal(err)
	}
	if res.RequestDeleted != 15 || res.ScheduleDeleted != 30 {
		t.Fatalf("deleted req=%d sched=%d", res.RequestDeleted, res.ScheduleDeleted)
	}
	if res.RequestTotal != 5 || res.ScheduleTotal != 10 {
		t.Fatalf("totals req=%d sched=%d", res.RequestTotal, res.ScheduleTotal)
	}

	// Second pass should delete nothing.
	res2, err := st.TrimLogs(ctx, TrimLogsOpts{KeepRequest: 5, KeepSchedule: 10})
	if err != nil {
		t.Fatal(err)
	}
	if res2.RequestDeleted != 0 || res2.ScheduleDeleted != 0 {
		t.Fatalf("expected no-op, got %+v", res2)
	}
}

func TestImportListPick(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	eps, err := st.ListEndpoints(ctx)
	if err != nil || len(eps) == 0 {
		t.Fatalf("seed endpoint: %v len=%d", err, len(eps))
	}
	defID := eps[0].ID

	res, err := st.ImportKeys(ctx, ImportOpts{
		Keys: []string{
			"nvapi-key-aaaaaaaa",
			"nvapi-key-aaaaaaaa",
			"short",
			"nvapi-key-bbbbbbbb",
			"",
		},
		Label:      "batch1",
		EndpointID: defID,
		Priority:   50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 2 {
		t.Fatalf("inserted=%d want 2", res.Inserted)
	}
	if res.Skipped < 1 {
		t.Fatalf("expected skip")
	}

	keys, total, err := st.ListKeys(ctx, KeyFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(keys) != 2 {
		t.Fatalf("total=%d len=%d", total, len(keys))
	}
	if keys[0].Key != "" {
		t.Fatal("list must not expose full key")
	}
	if keys[0].Priority != 50 && keys[1].Priority != 50 {
		t.Fatalf("priority not set")
	}
	if keys[0].EndpointID != defID {
		t.Fatalf("endpoint_id=%d want %d", keys[0].EndpointID, defID)
	}

	// higher priority first
	_, _ = st.ImportKeys(ctx, ImportOpts{
		Keys:       []string{"nvapi-key-cccccccc"},
		EndpointID: defID,
		Priority:   200,
	})
	cands, err := st.PickCandidates(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) < 2 {
		t.Fatalf("cands=%d", len(cands))
	}
	if cands[0].Priority < cands[1].Priority {
		t.Fatalf("expected priority desc, got %d then %d", cands[0].Priority, cands[1].Priority)
	}

	until := time.Now().UTC().Add(time.Hour)
	if err := st.ApplyOutcome(ctx, cands[0].ID, KeyOutcome{
		Status:        StatusInvalid,
		LastError:     "bad",
		CooldownUntil: &until,
		Success:       false,
		Disable:       true,
	}); err != nil {
		t.Fatal(err)
	}

	stt, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stt.Total != 3 {
		t.Fatalf("stats total=%d", stt.Total)
	}

	// logs
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "abc", Method: "POST", Path: "/v1/chat/completions",
		StatusCode: 200, Success: true, Attempts: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertScheduleLog(ctx, ScheduleLog{
		RequestID: "abc", Attempt: 1, KeyID: 1, Action: "success", Priority: 100,
	}); err != nil {
		t.Fatal(err)
	}
	rlogs, n, err := st.ListRequestLogs(ctx, LogFilter{Limit: 10})
	if err != nil || n != 1 || len(rlogs) != 1 {
		t.Fatalf("req logs n=%d err=%v", n, err)
	}
	slogs, sn, err := st.ListScheduleLogs(ctx, LogFilter{RequestID: "abc"})
	if err != nil || sn != 1 || len(slogs) != 1 {
		t.Fatalf("sched logs n=%d err=%v", sn, err)
	}

	// custom endpoint (public IP literal: no DNS dependency now that
	// unresolvable hosts fail closed)
	ep, err := st.CreateEndpoint(ctx, "Custom", "https://8.8.8.8/v1")
	if err != nil {
		t.Fatal(err)
	}
	if ep.IsSystem {
		t.Fatal("custom should not be system")
	}
	if err := st.DeleteEndpoint(ctx, defID); err == nil {
		t.Fatal("should not delete system endpoint")
	}
}

func TestPickCandidatesCache(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	epID := eps[0].ID
	if _, err := st.ImportKeys(ctx, ImportOpts{
		Keys:       []string{"nvapi-cache-test-key-aaaaaaaaaaaaaaaa"},
		EndpointID: epID,
		Priority:   10,
	}); err != nil {
		t.Fatal(err)
	}
	a, err := st.PickCandidatesForModel(ctx, 10, "m1")
	if err != nil || len(a) == 0 {
		t.Fatalf("first pick %v %d", err, len(a))
	}
	// disable key — without invalidation cache would still return it
	ids := []int64{a[0].ID}
	if _, err := st.SetEnabled(ctx, ids, false); err != nil {
		t.Fatal(err)
	}
	b, err := st.PickCandidatesForModel(ctx, 10, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 0 {
		t.Fatalf("cache must invalidate after disable, got %d", len(b))
	}
}
