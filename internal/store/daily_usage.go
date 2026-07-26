package store

import (
	"context"
	"log/slog"
	"strings"
)

// ensureDailyUsageSchema creates the rollup table behind the dashboard
// time-series. Buckets are maintained at insert time (see InsertRequestLog),
// so the series survives request_logs trimming.
func (s *Store) ensureDailyUsageSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS daily_usage (
  day TEXT NOT NULL,
  model TEXT NOT NULL DEFAULT '',
  endpoint_id INTEGER NOT NULL DEFAULT 0,
  access_key_id INTEGER NOT NULL DEFAULT 0,
  requests INTEGER NOT NULL DEFAULT 0,
  successes INTEGER NOT NULL DEFAULT 0,
  failures INTEGER NOT NULL DEFAULT 0,
  prompt_tokens INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  total_tokens INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, model, endpoint_id, access_key_id)
);
CREATE INDEX IF NOT EXISTS idx_daily_usage_day ON daily_usage(day DESC);
`)
	return err
}

// bumpDailyUsageLocked merges one request into its UTC day bucket. Caller must
// hold s.mu.
func (s *Store) bumpDailyUsageLocked(ctx context.Context, l RequestLog) {
	ts := l.CreatedAt
	if ts.IsZero() {
		ts = nowUTC()
	}
	day := ts.UTC().Format("2006-01-02")
	model := strings.TrimSpace(l.Model)
	if model == "" {
		model = "(none)"
	}
	var epID, akID int64
	if l.EndpointID != nil {
		epID = *l.EndpointID
	}
	if l.AccessKeyID != nil {
		akID = *l.AccessKeyID
	}
	var ok, fail int64
	if l.Success {
		ok = 1
	} else {
		fail = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO daily_usage(
  day, model, endpoint_id, access_key_id,
  requests, successes, failures, prompt_tokens, completion_tokens, total_tokens
) VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, ?)
ON CONFLICT(day, model, endpoint_id, access_key_id) DO UPDATE SET
  requests = requests + 1,
  successes = successes + excluded.successes,
  failures = failures + excluded.failures,
  prompt_tokens = prompt_tokens + excluded.prompt_tokens,
  completion_tokens = completion_tokens + excluded.completion_tokens,
  total_tokens = total_tokens + excluded.total_tokens`,
		day, model, epID, akID,
		ok, fail, l.PromptTokens, l.CompletionTokens, l.TotalTokens)
	if err != nil {
		// A lost bucket increment is tolerable (the log row itself committed),
		// but must not be invisible. Store has no logger field; slog.Default()
		// matches how bootstrap falls back when no logger is supplied.
		slog.Default().Warn("daily_usage rollup update failed", "day", day, "err", err)
	}
}

// ListDailyUsage returns raw buckets for the lookback window (newest day first).
func (s *Store) ListDailyUsage(ctx context.Context, f DailyUsageFilter) ([]DailyUsage, error) {
	days := f.Days
	if days <= 0 {
		days = 30
	}
	if days > 366 {
		days = 366
	}
	since := nowUTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")

	where := []string{"day >= ?"}
	args := []any{since}
	if m := strings.TrimSpace(f.Model); m != "" {
		where = append(where, "model = ?")
		args = append(args, m)
	}
	if f.EndpointID != nil {
		where = append(where, "endpoint_id = ?")
		args = append(args, *f.EndpointID)
	}
	if f.AccessKeyID != nil {
		where = append(where, "access_key_id = ?")
		args = append(args, *f.AccessKeyID)
	}
	q := `
SELECT day, model, endpoint_id, access_key_id,
       requests, successes, failures, prompt_tokens, completion_tokens, total_tokens
FROM daily_usage WHERE ` + strings.Join(where, " AND ") + `
ORDER BY day DESC, total_tokens DESC
LIMIT 5000`

	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []DailyUsage
	for rows.Next() {
		var d DailyUsage
		if err := rows.Scan(
			&d.Day, &d.Model, &d.EndpointID, &d.AccessKeyID,
			&d.Requests, &d.Successes, &d.Failures,
			&d.PromptTokens, &d.CompletionTokens, &d.TotalTokens,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DailyUsageSeries rolls buckets up to one row per UTC day (oldest → newest),
// zero-filling missing days so charts get a continuous axis.
func (s *Store) DailyUsageSeries(ctx context.Context, days int) ([]DailyUsageSeries, error) {
	if days <= 0 {
		days = 30
	}
	if days > 366 {
		days = 366
	}
	end := nowUTC()
	start := end.AddDate(0, 0, -(days - 1))
	since := start.Format("2006-01-02")

	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT day,
       COALESCE(SUM(requests),0), COALESCE(SUM(successes),0), COALESCE(SUM(failures),0),
       COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0)
FROM daily_usage
WHERE day >= ?
GROUP BY day`, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	byDay := map[string]DailyUsageSeries{}
	for rows.Next() {
		var d DailyUsageSeries
		if err := rows.Scan(&d.Day, &d.Requests, &d.Successes, &d.Failures,
			&d.PromptTokens, &d.CompletionTokens, &d.TotalTokens); err != nil {
			return nil, err
		}
		byDay[d.Day] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]DailyUsageSeries, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		if d, ok := byDay[day]; ok {
			out = append(out, d)
			continue
		}
		out = append(out, DailyUsageSeries{Day: day})
	}
	return out, nil
}

// seedDailyUsageFromLogs fills the rollup from retained request_logs once so
// upgrades immediately have a chartable series. Only seeds when the table is
// empty: after that, insert-time bumps own the counts and re-aggregating any
// retained rows would double-count them.
func (s *Store) seedDailyUsageFromLogs(ctx context.Context) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM daily_usage`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	// created_at is RFC3339 in UTC (fmtTime), so the first 10 chars are the UTC day.
	_, err := s.db.ExecContext(ctx, `
INSERT INTO daily_usage(
  day, model, endpoint_id, access_key_id,
  requests, successes, failures, prompt_tokens, completion_tokens, total_tokens
)
SELECT
  substr(created_at, 1, 10),
  COALESCE(NULLIF(TRIM(model), ''), '(none)'),
  COALESCE(endpoint_id, 0),
  COALESCE(access_key_id, 0),
  COUNT(*),
  SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END),
  SUM(CASE WHEN success = 1 THEN 0 ELSE 1 END),
  COALESCE(SUM(prompt_tokens), 0),
  COALESCE(SUM(completion_tokens), 0),
  COALESCE(SUM(total_tokens), 0)
FROM request_logs
GROUP BY 1, 2, 3, 4`)
	return err
}

// PurgeDailyUsageOlderThan drops buckets older than keepDays. <=0 disables.
func (s *Store) PurgeDailyUsageOlderThan(ctx context.Context, keepDays int) (int64, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	if keepDays > 3660 {
		keepDays = 3660
	}
	cutoff := nowUTC().AddDate(0, 0, -keepDays).Format("2006-01-02")
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM daily_usage WHERE day < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
