package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"
)

// Lifetime token counters live in meta so Stats never scans request_logs for
// them (logs get trimmed; counters survive). Seeded once at migrate, then
// maintained incrementally by InsertRequestLog.
const (
	metaTokenTotalsSeeded     = "token_totals_seeded"
	metaTokensPromptTotal     = "tokens_prompt_total"
	metaTokensCompletionTotal = "tokens_completion_total"
	metaTokensTotalTotal      = "tokens_total_total"
)

// seedTokenTotals runs at migrate: one full request_logs scan the first time,
// then a no-op flag check on every later Open.
func (s *Store) seedTokenTotals(ctx context.Context) error {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaTokenTotalsSeeded).Scan(&v)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	var p, c, t int64
	if err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0)
FROM request_logs`).Scan(&p, &c, &t); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO meta(key, value) VALUES (?, ?), (?, ?), (?, ?), (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		metaTokensPromptTotal, p,
		metaTokensCompletionTotal, c,
		metaTokensTotalTotal, t,
		metaTokenTotalsSeeded, fmtTime(nowUTC()))
	return err
}

// addTokenTotalsLocked increments the lifetime counters. Caller must hold s.mu
// (SetMeta would re-take it; single-connection discipline).
func (s *Store) addTokenTotalsLocked(ctx context.Context, prompt, completion, total int64) {
	if prompt == 0 && completion == 0 && total == 0 {
		return
	}
	_, _ = s.db.ExecContext(ctx, `
INSERT INTO meta(key, value) VALUES (?, ?), (?, ?), (?, ?)
ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + CAST(excluded.value AS INTEGER) AS TEXT)`,
		metaTokensPromptTotal, prompt,
		metaTokensCompletionTotal, completion,
		metaTokensTotalTotal, total)
}

// metaInt64Locked reads an integer meta value. Caller must hold s.mu
// (GetMeta would re-take it).
func (s *Store) metaInt64Locked(ctx context.Context, key string) int64 {
	var v string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v); err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n
}

func (s *Store) Stats(ctx context.Context) (*Stats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st := &Stats{ByStatus: map[string]int64{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&st.Total); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys WHERE enabled = 1`).Scan(&st.Enabled); err != nil {
		return nil, err
	}
	st.Disabled = st.Total - st.Enabled
	nowStr := fmtTime(nowUTC())
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1
  AND (e.enabled IS NULL OR e.enabled = 1)
  AND (k.cooldown_until IS NULL OR k.cooldown_until < ?)
  AND k.status NOT IN ('invalid', 'exhausted')`, nowStr).Scan(&st.Available); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM api_keys
WHERE enabled = 1 AND cooldown_until IS NOT NULL AND cooldown_until >= ?`, nowStr).Scan(&st.InCooldown); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM api_keys GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			_ = rows.Close()
			return nil, err
		}
		st.ByStatus[status] = n
	}
	_ = rows.Close()
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(success_count),0), COALESCE(SUM(fail_count),0) FROM api_keys`).
		Scan(&st.SuccessTotal, &st.FailTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints`).Scan(&st.Endpoints)

	// Lifetime sums come from the incrementally maintained meta counters
	// (no request_logs scan on the dashboard poll path).
	st.PromptTokens = s.metaInt64Locked(ctx, metaTokensPromptTotal)
	st.CompletionTokens = s.metaInt64Locked(ctx, metaTokensCompletionTotal)
	st.TotalTokens = s.metaInt64Locked(ctx, metaTokensTotalTotal)

	clock := nowUTC()
	since24 := fmtTime(clock.Add(-24 * time.Hour))
	since7d := fmtTime(clock.Add(-7 * 24 * time.Hour))
	_ = s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0)
FROM request_logs WHERE created_at >= ?`, since24).
		Scan(&st.PromptTokens24h, &st.CompletionTokens24h, &st.TotalTokens24h)
	_ = s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0)
FROM request_logs WHERE created_at >= ?`, since7d).
		Scan(&st.PromptTokens7d, &st.CompletionTokens7d, &st.TotalTokens7d)

	// Top models bounded to the 7d window the dashboard shows (was an
	// unbounded GROUP BY over all retained rows).
	if mrows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(NULLIF(TRIM(model),''), '(none)') AS m,
       COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0), COUNT(*)
FROM request_logs
WHERE created_at >= ?
  AND (total_tokens > 0 OR prompt_tokens > 0 OR completion_tokens > 0)
GROUP BY m
ORDER BY 4 DESC
LIMIT 8`, since7d); err == nil {
		for mrows.Next() {
			var tm TokenByModel
			if err := mrows.Scan(&tm.Model, &tm.PromptTokens, &tm.CompletionTokens, &tm.TotalTokens, &tm.Requests); err != nil {
				break
			}
			st.TopModels = append(st.TopModels, tm)
		}
		_ = mrows.Close()
	}

	var lastProbe sql.NullString
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'last_probe_at'`).Scan(&lastProbe)
	st.LastProbeAt = parseTimePtr(lastProbe)
	return st, nil
}
