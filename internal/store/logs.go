package store

import (
	"context"
	"fmt"
	"strings"
)

func (s *Store) InsertRequestLog(ctx context.Context, l RequestLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := 0
	if l.Stream {
		stream = 1
	}
	success := 0
	if l.Success {
		success = 1
	}
	ts := fmtTime(l.CreatedAt)
	if l.CreatedAt.IsZero() {
		ts = fmtTime(nowUTC())
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO request_logs (
  request_id, method, path, model, mapped_model, stream, status_code, latency_ms,
  key_id, key_prefix, endpoint_id, endpoint_url, attempts, success, error_message, client_ip,
  prompt_tokens, completion_tokens, total_tokens, access_key_id, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.RequestID, l.Method, l.Path, l.Model, l.MappedModel, stream, l.StatusCode, l.LatencyMs,
		l.KeyID, l.KeyPrefix, l.EndpointID, l.EndpointURL, l.Attempts, success, l.ErrorMessage, l.ClientIP,
		l.PromptTokens, l.CompletionTokens, l.TotalTokens, l.AccessKeyID, ts)
	if err == nil {
		// Maintain lifetime token counters in meta so Stats never scans
		// request_logs for the lifetime sums (see stats.go).
		s.addTokenTotalsLocked(ctx, l.PromptTokens, l.CompletionTokens, l.TotalTokens)
		// Per-access-key usage accumulates here, in the log pipeline (the async
		// writer's goroutine), keeping the proxy hot path untouched. The quota
		// gate in the auth middleware therefore reads a slightly stale
		// tokens_used — that lag is accepted by design.
		if l.AccessKeyID != nil && l.TotalTokens > 0 {
			_, _ = s.db.ExecContext(ctx,
				`UPDATE access_keys SET tokens_used = tokens_used + ? WHERE id = ?`,
				l.TotalTokens, *l.AccessKeyID)
		}
		// Day rollup so the dashboard series survives log trim.
		s.bumpDailyUsageLocked(ctx, l)
	}
	return err
}

func (s *Store) InsertScheduleLog(ctx context.Context, l ScheduleLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := fmtTime(l.CreatedAt)
	if l.CreatedAt.IsZero() {
		ts = fmtTime(nowUTC())
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO schedule_logs (
  request_id, attempt, key_id, key_prefix, endpoint_id, endpoint_url, priority,
  action, status_code, classify, message, latency_ms, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.RequestID, l.Attempt, l.KeyID, l.KeyPrefix, l.EndpointID, l.EndpointURL, l.Priority,
		l.Action, l.StatusCode, l.Classify, l.Message, l.LatencyMs, ts)
	return err
}

func (s *Store) ListRequestLogs(ctx context.Context, f LogFilter) ([]RequestLog, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	where := []string{"1=1"}
	args := []any{}
	if f.RequestID != "" {
		where = append(where, "request_id = ?")
		args = append(args, f.RequestID)
	}
	if f.KeyID != nil {
		where = append(where, "key_id = ?")
		args = append(args, *f.KeyID)
	}
	if f.AccessKeyID != nil {
		where = append(where, "access_key_id = ?")
		args = append(args, *f.AccessKeyID)
	}
	if f.Success != nil {
		where = append(where, "success = ?")
		if *f.Success {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	args2 := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT id, request_id, method, path, model, mapped_model, stream, status_code, latency_ms,
       key_id, key_prefix, endpoint_id, endpoint_url, attempts, success, error_message, client_ip,
       prompt_tokens, completion_tokens, total_tokens, access_key_id, created_at
FROM request_logs WHERE `+w+` ORDER BY id DESC LIMIT ? OFFSET ?`, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	var out []RequestLog
	for rows.Next() {
		l, err := scanRequestLog(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func (s *Store) ListScheduleLogs(ctx context.Context, f LogFilter) ([]ScheduleLog, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	where := []string{"1=1"}
	args := []any{}
	if f.RequestID != "" {
		where = append(where, "request_id = ?")
		args = append(args, f.RequestID)
	}
	if f.KeyID != nil {
		where = append(where, "key_id = ?")
		args = append(args, *f.KeyID)
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedule_logs WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	args2 := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT id, request_id, attempt, key_id, key_prefix, endpoint_id, endpoint_url, priority,
       action, status_code, classify, message, latency_ms, created_at
FROM schedule_logs WHERE `+w+` ORDER BY id DESC LIMIT ? OFFSET ?`, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	var out []ScheduleLog
	for rows.Next() {
		l, err := scanScheduleLog(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}

// TrimLogsOpts controls how many newest rows to retain.
type TrimLogsOpts struct {
	KeepRequest  int // newest request_logs to keep; <=0 uses 5000
	KeepSchedule int // newest schedule_logs to keep; <=0 uses KeepRequest*3
}

// TrimLogsResult is the outcome of a retention pass.
type TrimLogsResult struct {
	RequestDeleted  int64 `json:"request_deleted"`
	ScheduleDeleted int64 `json:"schedule_deleted"`
	RequestKept     int   `json:"request_kept"`
	ScheduleKept    int   `json:"schedule_kept"`
	RequestTotal    int64 `json:"request_total"`
	ScheduleTotal   int64 `json:"schedule_total"`
}

// LogCounts returns current row counts for both log tables.
func (s *Store) LogCounts(ctx context.Context) (req int64, sched int64, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs`).Scan(&req); err != nil {
		return 0, 0, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedule_logs`).Scan(&sched); err != nil {
		return 0, 0, err
	}
	return req, sched, nil
}

// TrimLogs keeps the newest N request/schedule rows and deletes the rest.
// Uses max-id cutoff + batched deletes, acquiring s.mu per batch so hot-path
// writes interleave between batches instead of stalling for the whole trim.
func (s *Store) TrimLogs(ctx context.Context, opts TrimLogsOpts) (*TrimLogsResult, error) {
	keepReq := opts.KeepRequest
	if keepReq <= 0 {
		keepReq = 5000
	}
	if keepReq > 1_000_000 {
		keepReq = 1_000_000
	}
	keepSched := opts.KeepSchedule
	if keepSched <= 0 {
		keepSched = keepReq * 3
	}
	if keepSched > 3_000_000 {
		keepSched = 3_000_000
	}

	res := &TrimLogsResult{RequestKept: keepReq, ScheduleKept: keepSched}

	// daily_usage is maintained on insert (and seeded once from retained logs
	// at migrate). Do NOT re-aggregate here — that would double-count.

	deleted, err := s.trimTable(ctx, "request_logs", keepReq, 2000)
	if err != nil {
		return nil, fmt.Errorf("trim request_logs: %w", err)
	}
	res.RequestDeleted = deleted

	deleted, err = s.trimTable(ctx, "schedule_logs", keepSched, 5000)
	if err != nil {
		return nil, fmt.Errorf("trim schedule_logs: %w", err)
	}
	res.ScheduleDeleted = deleted

	s.mu.RLock()
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs`).Scan(&res.RequestTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedule_logs`).Scan(&res.ScheduleTotal)
	s.mu.RUnlock()
	return res, nil
}

// trimTable deletes rows below the keep-cutoff id in batches, locking per batch.
// table is one of the fixed log table names (never user input).
func (s *Store) trimTable(ctx context.Context, table string, keep, batch int) (int64, error) {
	s.mu.RLock()
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&total)
	if err != nil {
		s.mu.RUnlock()
		return 0, err
	}
	if total <= int64(keep) {
		s.mu.RUnlock()
		return 0, nil
	}
	// id of the oldest row among the newest keep rows
	var minKeepID int64
	err = s.db.QueryRowContext(ctx,
		`SELECT id FROM `+table+` ORDER BY id DESC LIMIT 1 OFFSET ?`, keep-1).Scan(&minKeepID)
	s.mu.RUnlock()
	if err != nil {
		return 0, nil
	}

	var deleted int64
	for {
		s.mu.Lock()
		r, err := s.db.ExecContext(ctx, `
DELETE FROM `+table+` WHERE id < ? AND id IN (
  SELECT id FROM `+table+` WHERE id < ? ORDER BY id ASC LIMIT ?
)`, minKeepID, minKeepID, batch)
		s.mu.Unlock()
		if err != nil {
			return deleted, err
		}
		n, _ := r.RowsAffected()
		deleted += n
		if n < int64(batch) {
			return deleted, nil
		}
	}
}
