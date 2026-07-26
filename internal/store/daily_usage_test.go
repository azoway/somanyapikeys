package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openUsageStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func usageDay(offset int) time.Time {
	return time.Now().UTC().AddDate(0, 0, offset)
}

func TestInsertRequestLogBumpsDailyUsage(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	now := usageDay(0)
	epID := int64(1)
	akID := int64(7)

	// Two successes and one failure for the same bucket; one success for a
	// second model; one row without a model.
	logs := []RequestLog{
		{RequestID: "a", Model: "m1", EndpointID: &epID, AccessKeyID: &akID, Success: true, PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CreatedAt: now},
		{RequestID: "b", Model: "m1", EndpointID: &epID, AccessKeyID: &akID, Success: true, PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30, CreatedAt: now},
		{RequestID: "c", Model: "m1", EndpointID: &epID, AccessKeyID: &akID, Success: false, CreatedAt: now},
		{RequestID: "d", Model: "m2", Success: true, TotalTokens: 7, CreatedAt: now},
		{RequestID: "e", Model: "  ", Success: false, CreatedAt: now},
	}
	for _, l := range logs {
		if err := st.InsertRequestLog(ctx, l); err != nil {
			t.Fatalf("InsertRequestLog: %v", err)
		}
	}

	rows, err := st.ListDailyUsage(ctx, DailyUsageFilter{Days: 2})
	if err != nil {
		t.Fatalf("ListDailyUsage: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("buckets = %d, want 3: %+v", len(rows), rows)
	}
	byModel := map[string]DailyUsage{}
	for _, r := range rows {
		byModel[r.Model] = r
		if r.Day != now.Format("2006-01-02") {
			t.Fatalf("day = %q, want %q", r.Day, now.Format("2006-01-02"))
		}
	}
	m1 := byModel["m1"]
	if m1.Requests != 3 || m1.Successes != 2 || m1.Failures != 1 {
		t.Fatalf("m1 counts = %d/%d/%d, want 3/2/1", m1.Requests, m1.Successes, m1.Failures)
	}
	if m1.PromptTokens != 30 || m1.CompletionTokens != 15 || m1.TotalTokens != 45 {
		t.Fatalf("m1 tokens = %d/%d/%d, want 30/15/45", m1.PromptTokens, m1.CompletionTokens, m1.TotalTokens)
	}
	if m1.EndpointID != epID || m1.AccessKeyID != akID {
		t.Fatalf("m1 attribution = ep %d ak %d, want %d/%d", m1.EndpointID, m1.AccessKeyID, epID, akID)
	}
	m2 := byModel["m2"]
	if m2.Requests != 1 || m2.Successes != 1 || m2.TotalTokens != 7 {
		t.Fatalf("m2 = %+v", m2)
	}
	if m2.EndpointID != 0 || m2.AccessKeyID != 0 {
		t.Fatalf("nil attribution should map to 0, got ep %d ak %d", m2.EndpointID, m2.AccessKeyID)
	}
	none := byModel["(none)"]
	if none.Requests != 1 || none.Failures != 1 {
		t.Fatalf("(none) = %+v", none)
	}
}

func TestDailyUsageSurvivesTrimLogs(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		if err := st.InsertRequestLog(ctx, RequestLog{
			RequestID: "r", Model: "m", Success: true, TotalTokens: 1, CreatedAt: usageDay(0),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.TrimLogs(ctx, TrimLogsOpts{KeepRequest: 100, KeepSchedule: 300}); err != nil {
		t.Fatal(err)
	}
	// Trim below the row count too — deleting log rows must not change the rollup.
	if _, err := st.TrimLogs(ctx, TrimLogsOpts{KeepRequest: 5, KeepSchedule: 10}); err != nil {
		t.Fatal(err)
	}
	series, err := st.DailyUsageSeries(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || series[0].Requests != 20 || series[0].TotalTokens != 20 {
		t.Fatalf("series after trim = %+v, want 20 requests / 20 tokens", series)
	}
}

func TestListDailyUsageFilters(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	ep1, ep2 := int64(1), int64(2)
	ak1 := int64(11)
	seed := []RequestLog{
		{RequestID: "a", Model: "m1", EndpointID: &ep1, AccessKeyID: &ak1, Success: true, TotalTokens: 5, CreatedAt: usageDay(0)},
		{RequestID: "b", Model: "m2", EndpointID: &ep2, Success: true, TotalTokens: 3, CreatedAt: usageDay(0)},
		{RequestID: "c", Model: "m1", EndpointID: &ep2, Success: false, CreatedAt: usageDay(-1)},
	}
	for _, l := range seed {
		if err := st.InsertRequestLog(ctx, l); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := st.ListDailyUsage(ctx, DailyUsageFilter{Days: 7, Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("model filter rows = %d, want 2", len(rows))
	}
	// newest day first
	if rows[0].Day < rows[1].Day {
		t.Fatalf("order not newest-first: %q then %q", rows[0].Day, rows[1].Day)
	}

	rows, err = st.ListDailyUsage(ctx, DailyUsageFilter{Days: 7, EndpointID: &ep2})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("endpoint filter rows = %d, want 2", len(rows))
	}

	rows, err = st.ListDailyUsage(ctx, DailyUsageFilter{Days: 7, AccessKeyID: &ak1})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].TotalTokens != 5 {
		t.Fatalf("access-key filter rows = %+v", rows)
	}

	// Days=1 excludes yesterday's bucket.
	rows, err = st.ListDailyUsage(ctx, DailyUsageFilter{Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Day != usageDay(0).Format("2006-01-02") {
			t.Fatalf("days=1 leaked older day %q", r.Day)
		}
	}
}

func TestDailyUsageSeriesZeroFills(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	// Usage today and 3 days ago; the days between must appear as zeros.
	for _, off := range []int{0, -3} {
		if err := st.InsertRequestLog(ctx, RequestLog{
			RequestID: "r", Model: "m", Success: true, TotalTokens: 10, CreatedAt: usageDay(off),
		}); err != nil {
			t.Fatal(err)
		}
	}
	series, err := st.DailyUsageSeries(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 5 {
		t.Fatalf("len = %d, want 5", len(series))
	}
	for i, s := range series {
		want := usageDay(i - 4).Format("2006-01-02")
		if s.Day != want {
			t.Fatalf("series[%d].Day = %q, want %q", i, s.Day, want)
		}
	}
	// Index 4 = today, index 1 = 3 days ago.
	if series[4].Requests != 1 || series[1].Requests != 1 {
		t.Fatalf("data days wrong: %+v", series)
	}
	for _, i := range []int{0, 2, 3} {
		if series[i].Requests != 0 || series[i].TotalTokens != 0 {
			t.Fatalf("series[%d] not zero-filled: %+v", i, series[i])
		}
	}
}

func TestDailyUsageSeriesClampsDays(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	series, err := st.DailyUsageSeries(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 30 {
		t.Fatalf("days=0 len = %d, want default 30", len(series))
	}
	series, err = st.DailyUsageSeries(ctx, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 366 {
		t.Fatalf("days=10000 len = %d, want cap 366", len(series))
	}
}

func TestSeedDailyUsageFromLogs(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	ep := int64(1)
	for i := 0; i < 3; i++ {
		if err := st.InsertRequestLog(ctx, RequestLog{
			RequestID: "r", Model: "m", EndpointID: &ep, Success: i != 0, TotalTokens: 4, CreatedAt: usageDay(0),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate a pre-rollup DB: logs exist but the rollup table is empty.
	if _, err := st.db.ExecContext(ctx, `DELETE FROM daily_usage`); err != nil {
		t.Fatal(err)
	}
	if err := st.seedDailyUsageFromLogs(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	series, err := st.DailyUsageSeries(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if series[0].Requests != 3 || series[0].Successes != 2 || series[0].Failures != 1 || series[0].TotalTokens != 12 {
		t.Fatalf("seeded series = %+v", series[0])
	}

	// Non-empty table: seeding again must be a no-op (no double counting).
	if err := st.seedDailyUsageFromLogs(ctx); err != nil {
		t.Fatalf("re-seed: %v", err)
	}
	series, err = st.DailyUsageSeries(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if series[0].Requests != 3 || series[0].TotalTokens != 12 {
		t.Fatalf("re-seed double-counted: %+v", series[0])
	}
}

func TestPurgeDailyUsageOlderThan(t *testing.T) {
	st := openUsageStore(t)
	ctx := context.Background()
	for _, off := range []int{0, -100, -500} {
		if err := st.InsertRequestLog(ctx, RequestLog{
			RequestID: "r", Model: "m", Success: true, CreatedAt: usageDay(off),
		}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := st.PurgeDailyUsageOlderThan(ctx, 400)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("purged = %d, want 1 (the 500-day-old bucket)", n)
	}
	rows, err := st.ListDailyUsage(ctx, DailyUsageFilter{Days: 366})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("remaining = %d, want 2", len(rows))
	}
	// keepDays <= 0 disables the purge.
	n, err = st.PurgeDailyUsageOlderThan(ctx, 0)
	if err != nil || n != 0 {
		t.Fatalf("disabled purge = (%d, %v), want (0, nil)", n, err)
	}
}
