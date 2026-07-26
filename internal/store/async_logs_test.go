package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAsyncLogWriterInsertAfterClose(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	w := NewAsyncLogWriter(st, true, nil)
	if err := w.InsertRequestLog(ctx, RequestLog{RequestID: "before-close", Method: "POST", Path: "/v1/chat/completions"}); err != nil {
		t.Fatal(err)
	}
	w.Close()

	// Post-Close inserts must land in the store synchronously, not vanish
	// into channels with no consumer.
	if err := w.InsertRequestLog(ctx, RequestLog{RequestID: "after-close", Method: "POST", Path: "/v1/chat/completions"}); err != nil {
		t.Fatal(err)
	}
	if err := w.InsertScheduleLog(ctx, ScheduleLog{RequestID: "after-close", Attempt: 1, KeyID: 1, Action: "selected"}); err != nil {
		t.Fatal(err)
	}

	req, sched, err := st.LogCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if req != 2 || sched != 1 {
		t.Fatalf("counts req=%d sched=%d want 2/1", req, sched)
	}
	logs, _, err := st.ListRequestLogs(ctx, LogFilter{RequestID: "after-close", Limit: 5})
	if err != nil || len(logs) != 1 {
		t.Fatalf("after-close row missing: n=%d err=%v", len(logs), err)
	}

	// Close is idempotent.
	w.Close()
}
