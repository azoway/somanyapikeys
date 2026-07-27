package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type candCacheEntry struct {
	at    time.Time
	keys  []APIKey
	limit int
}

const candidateCacheTTL = 2 * time.Second

func (s *Store) ImportKeys(ctx context.Context, opts ImportOpts) (*ImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	epID := opts.EndpointID
	if epID <= 0 {
		var id int64
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM endpoints WHERE base_url = ? LIMIT 1`, DefaultNVIDIABase).Scan(&id); err != nil {
			return nil, fmt.Errorf("default endpoint: %w", err)
		}
		epID = id
	} else {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints WHERE id = ?`, epID).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, fmt.Errorf("endpoint %d not found", epID)
		}
	}
	prio := opts.Priority
	if prio < 0 {
		prio = 0
	}
	if prio > 1000 {
		prio = 1000
	}
	// Priority 0 is a legitimate value; the admin layer substitutes its own
	// default (100) when the form field is empty, so nothing to do here.

	res := &ImportResult{EndpointID: epID, Priority: prio}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO api_keys (key_value, key_hash, key_prefix, label, endpoint_id, priority, enabled, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, 1, 'unknown', ?, ?)
ON CONFLICT(key_value) DO NOTHING`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stmt.Close() }()

	seen := make(map[string]struct{})
	ts := fmtTime(nowUTC())
	for _, raw := range opts.Keys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		k = strings.TrimPrefix(k, "Bearer ")
		k = strings.TrimSpace(k)
		if len(k) < 8 {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, "key too short: "+KeyPrefix(k))
			}
			continue
		}
		if _, ok := seen[k]; ok {
			res.Skipped++
			continue
		}
		seen[k] = struct{}{}
		stored, err := s.sealKey(k)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, "encrypt: "+err.Error())
			}
			continue
		}
		hash := HashKey(k)
		// Dedup via key_hash (works with encrypted key_value)
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys WHERE key_hash = ?`, hash).Scan(&exists); err == nil && exists > 0 {
			res.Skipped++
			continue
		}
		r, err := stmt.ExecContext(ctx, stored, hash, KeyPrefix(k), opts.Label, epID, prio, ts, ts)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		n, _ := r.RowsAffected()
		if n == 0 {
			res.Skipped++
		} else {
			res.Inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateCandidateCache()
	return res, nil
}

func (s *Store) ListKeys(ctx context.Context, f KeyFilter) ([]APIKey, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	where := []string{"1=1"}
	args := []any{}
	if f.Status != "" && f.Status != "all" {
		where = append(where, "k.status = ?")
		args = append(args, f.Status)
	}
	if f.Enabled != nil {
		where = append(where, "k.enabled = ?")
		if *f.Enabled {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	if f.EndpointID != nil {
		where = append(where, "k.endpoint_id = ?")
		args = append(args, *f.EndpointID)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, "(k.key_prefix LIKE ? OR k.label LIKE ? OR k.last_error LIKE ? OR e.base_url LIKE ? OR e.name LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like, like)
	}
	w := strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	q := fmt.Sprintf(`
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE %s
ORDER BY k.priority DESC, k.id DESC LIMIT ? OFFSET ?`, w)
	args2 := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, q, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	var out []APIKey
	for rows.Next() {
		k, err := s.scanKey(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, k.Public())
	}
	return out, total, rows.Err()
}

func (s *Store) GetKey(ctx context.Context, id int64) (*APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.id = ?`, id)
	k, err := s.scanKey(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (s *Store) ExportKeys(ctx context.Context, onlyEnabled bool) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := `SELECT key_value FROM api_keys`
	if onlyEnabled {
		q += ` WHERE enabled = 1`
	}
	q += ` ORDER BY priority DESC, id ASC`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		plain, err := s.openKey(k)
		if err != nil {
			return nil, err
		}
		keys = append(keys, plain)
	}
	return keys, rows.Err()
}

func (s *Store) SetEnabled(ctx context.Context, ids []int64, enabled bool) (int64, error) {
	return s.batchUpdateEnabled(ctx, ids, enabled)
}

func (s *Store) SetEnabledByFilter(ctx context.Context, status string, enabled bool) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := fmtTime(nowUTC())
	en := 0
	if enabled {
		en = 1
	}
	var res sql.Result
	var err error
	if status != "" && status != "all" {
		res, err = s.db.ExecContext(ctx, `UPDATE api_keys SET enabled = ?, updated_at = ? WHERE status = ?`, en, ts, status)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE api_keys SET enabled = ?, updated_at = ?`, en, ts)
	}
	if err != nil {
		return 0, err
	}
	s.invalidateCandidateCache()
	return res.RowsAffected()
}

func (s *Store) batchUpdateEnabled(ctx context.Context, ids []int64, enabled bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := fmtTime(nowUTC())
	en := 0
	if enabled {
		en = 1
	}
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+3)
	args = append(args, en, ts)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	q := fmt.Sprintf(`UPDATE api_keys SET enabled = ?, updated_at = ? WHERE id IN (%s)`, strings.Join(placeholders, ","))
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	s.invalidateCandidateCache()
	return res.RowsAffected()
}

func (s *Store) DeleteKeys(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	res, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM api_keys WHERE id IN (%s)`, strings.Join(placeholders, ",")), args...)
	if err != nil {
		return 0, err
	}
	s.invalidateCandidateCache()
	return res.RowsAffected()
}

func (s *Store) DeleteByStatus(ctx context.Context, status string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_keys WHERE status = ?`, status)
	if err != nil {
		return 0, err
	}
	s.invalidateCandidateCache()
	return res.RowsAffected()
}

func (s *Store) UpdateKey(ctx context.Context, id int64, label *string, enabled *bool, priority *int, endpointID *int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sets := []string{"updated_at = ?"}
	args := []any{fmtTime(nowUTC())}
	if label != nil {
		sets = append(sets, "label = ?")
		args = append(args, *label)
	}
	if enabled != nil {
		en := 0
		if *enabled {
			en = 1
		}
		sets = append(sets, "enabled = ?")
		args = append(args, en)
	}
	if priority != nil {
		p := *priority
		if p < 0 {
			p = 0
		}
		if p > 1000 {
			p = 1000
		}
		sets = append(sets, "priority = ?")
		args = append(args, p)
	}
	if endpointID != nil {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints WHERE id = ?`, *endpointID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("endpoint not found")
		}
		sets = append(sets, "endpoint_id = ?")
		args = append(args, *endpointID)
	}
	args = append(args, id)
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE api_keys SET %s WHERE id = ?`, strings.Join(sets, ", ")), args...)
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) UpdateLabel(ctx context.Context, id int64, label string) error {
	return s.UpdateKey(ctx, id, &label, nil, nil, nil)
}

// invalidateCandidateCache drops cached key picks (call after pool-affecting writes).
// Bumps candCacheGen so an in-flight uncached fill cannot reinstall a stale snapshot.
func (s *Store) invalidateCandidateCache() {
	s.candCacheMu.Lock()
	s.candCache = nil
	s.candCacheGen++
	s.candCacheMu.Unlock()
}

// PickCandidates returns enabled keys not in cooldown, ordered by priority then health.
// If clientModel is non-empty, keys on endpoints that advertise the model (or a map target)
// are preferred; others remain eligible as fallback.
func (s *Store) PickCandidates(ctx context.Context, limit int) ([]APIKey, error) {
	return s.PickCandidatesForModel(ctx, limit, "")
}

// PickCandidatesForModel prefers endpoints that can serve clientModel (via discovery or maps).
// Results are cached briefly to reduce SQLite load under concurrent /v1 traffic.
func (s *Store) PickCandidatesForModel(ctx context.Context, limit int, clientModel string) ([]APIKey, error) {
	if limit <= 0 {
		limit = 20
	}
	clientModel = strings.TrimSpace(clientModel)
	cacheKey := fmt.Sprintf("%d|%s", limit, clientModel)

	s.candCacheMu.Lock()
	if s.candCache != nil {
		if e, ok := s.candCache[cacheKey]; ok && time.Since(e.at) < candidateCacheTTL && e.limit == limit {
			// Return a shallow copy so callers cannot mutate the cache slice header sharing.
			out := make([]APIKey, len(e.keys))
			copy(out, e.keys)
			s.candCacheMu.Unlock()
			return out, nil
		}
	}
	gen := s.candCacheGen
	s.candCacheMu.Unlock()

	keys, err := s.pickCandidatesForModelUncached(ctx, limit, clientModel)
	if err != nil {
		return nil, err
	}
	s.candCacheMu.Lock()
	// If the pool changed while we queried, drop this snapshot — do not poison the cache.
	if gen == s.candCacheGen {
		if s.candCache == nil {
			s.candCache = make(map[string]candCacheEntry, 8)
		}
		// Store copy; APIKey values include decrypted secrets in process memory (same as hot path).
		stored := make([]APIKey, len(keys))
		copy(stored, keys)
		s.candCache[cacheKey] = candCacheEntry{at: time.Now(), keys: stored, limit: limit}
		// Bound map size
		if len(s.candCache) > 64 {
			s.candCache = map[string]candCacheEntry{cacheKey: s.candCache[cacheKey]}
		}
	}
	s.candCacheMu.Unlock()
	return keys, nil
}

func (s *Store) pickCandidatesForModelUncached(ctx context.Context, limit int, clientModel string) ([]APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := fmtTime(nowUTC())

	// Prefer endpoints that have the model when we have discovery data.
	orderExtra := ""
	args := []any{now}
	if clientModel != "" {
		// Match: discovered model_id == client OR any map for this client (exact or "*"
		// wildcard) on that endpoint / global with discovered target.
		orderExtra = `,
  CASE WHEN EXISTS (
    SELECT 1 FROM discovered_models dm WHERE dm.endpoint_id = k.endpoint_id AND dm.model_id = ?
  ) THEN 0
  WHEN EXISTS (
    SELECT 1 FROM model_maps mm
    WHERE mm.enabled = 1 AND (mm.client_model = ? OR mm.client_model = '*')
      AND (mm.endpoint_id = 0 OR mm.endpoint_id = k.endpoint_id)
      AND (
        EXISTS (SELECT 1 FROM discovered_models dm2 WHERE dm2.endpoint_id = k.endpoint_id AND dm2.model_id = mm.target_model)
        OR NOT EXISTS (SELECT 1 FROM discovered_models dm3 WHERE dm3.endpoint_id = k.endpoint_id)
      )
  ) THEN 0
  WHEN NOT EXISTS (SELECT 1 FROM discovered_models dm4 WHERE dm4.endpoint_id = k.endpoint_id) THEN 1
  ELSE 2 END`
		args = append(args, clientModel, clientModel)
	}
	args = append(args, limit)

	q := `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1
  AND (e.enabled IS NULL OR e.enabled = 1)
  AND (k.cooldown_until IS NULL OR k.cooldown_until < ?)
  AND k.status NOT IN ('invalid', 'exhausted')
ORDER BY
  k.priority DESC` + orderExtra + `,
  CASE k.status WHEN 'valid' THEN 0 WHEN 'unknown' THEN 1 WHEN 'rate_limited' THEN 2 WHEN 'error' THEN 3 ELSE 4 END,
  -- Laplace (add-one) smoothing: unsampled keys score 0.5; a single lucky
  -- success cannot outrank a proven key forever.
  CAST(k.success_count + 1 AS REAL) / CAST(k.success_count + k.fail_count + 2 AS REAL) DESC,
  k.fail_count ASC,
  k.success_count DESC,
  k.id ASC
LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []APIKey
	for rows.Next() {
		k, err := s.scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) ListEnabledForProbe(ctx context.Context) ([]APIKey, error) {
	return s.ListEnabledForProbeSmart(ctx, false, 0)
}

// ListEnabledForProbeSmart returns enabled keys for a scheduled probe run.
// When smart is true, skips keys that are currently valid and were probed within validSkip
// (except status unknown/error/rate_limited/invalid/exhausted which always recheck).
func (s *Store) ListEnabledForProbeSmart(ctx context.Context, smart bool, validSkip time.Duration) ([]APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1
ORDER BY
  CASE k.status
    WHEN 'invalid' THEN 0
    WHEN 'exhausted' THEN 1
    WHEN 'error' THEN 2
    WHEN 'rate_limited' THEN 3
    WHEN 'unknown' THEN 4
    ELSE 5
  END,
  k.last_probed_at IS NOT NULL, k.last_probed_at ASC, k.id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []APIKey
	cutoff := time.Time{}
	if smart && validSkip > 0 {
		cutoff = nowUTC().Add(-validSkip)
	}
	for rows.Next() {
		k, err := s.scanKey(rows)
		if err != nil {
			return nil, err
		}
		if smart && validSkip > 0 && k.Status == StatusValid && k.LastProbedAt != nil && k.LastProbedAt.After(cutoff) {
			continue
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) ListByIDs(ctx context.Context, ids []int64) ([]APIKey, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	q := fmt.Sprintf(`
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.id IN (%s)`, strings.Join(placeholders, ","))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []APIKey
	for rows.Next() {
		k, err := s.scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

type KeyOutcome struct {
	Status        string
	LastError     string
	CooldownUntil *time.Time
	Success       bool
	Disable       bool
	Probed        bool
	// SkipFailCount leaves success_count/fail_count unchanged. Used for
	// shared capacity saturation so quality-aware ordering is not poisoned
	// by worker-pool limits that are not per-key faults.
	SkipFailCount bool
}

func (s *Store) ApplyOutcome(ctx context.Context, id int64, o KeyOutcome) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Read prior eligibility fields so a plain success (already valid, no
	// cooldown to clear) can skip candidate-cache invalidation below.
	var prevStatus string
	var prevCooldown sql.NullString
	prevKnown := s.db.QueryRowContext(ctx, `SELECT status, cooldown_until FROM api_keys WHERE id = ?`, id).
		Scan(&prevStatus, &prevCooldown) == nil

	ts := fmtTime(nowUTC())
	var cooldown any
	if o.CooldownUntil != nil {
		cooldown = fmtTime(*o.CooldownUntil)
	}
	var lastUsed any
	if !o.Probed {
		lastUsed = ts
	}
	var lastProbed any
	if o.Probed {
		lastProbed = ts
	}

	sets := []string{"updated_at = ?", "status = ?", "last_error = ?"}
	args := []any{ts, o.Status, o.LastError}
	if cooldown != nil {
		sets = append(sets, "cooldown_until = ?")
		args = append(args, cooldown)
	} else if o.Success {
		sets = append(sets, "cooldown_until = NULL")
	}
	if lastUsed != nil {
		sets = append(sets, "last_used_at = ?")
		args = append(args, lastUsed)
	}
	if lastProbed != nil {
		sets = append(sets, "last_probed_at = ?")
		args = append(args, lastProbed)
	}
	if o.Success {
		sets = append(sets, "success_count = success_count + 1")
	} else if !o.SkipFailCount {
		sets = append(sets, "fail_count = fail_count + 1")
	}
	if o.Disable {
		sets = append(sets, "enabled = 0")
	}
	args = append(args, id)
	q := fmt.Sprintf(`UPDATE api_keys SET %s WHERE id = ?`, strings.Join(sets, ", "))
	_, err := s.db.ExecContext(ctx, q, args...)
	if err == nil {
		// Only cooldown / status / disable changes alter eligibility for the next
		// pick. A success that keeps status 'valid', sets no cooldown, and clears
		// no existing cooldown leaves the candidate set unchanged.
		unchanged := prevKnown && o.Success && !o.Disable &&
			o.CooldownUntil == nil &&
			o.Status == StatusValid && prevStatus == StatusValid &&
			(!prevCooldown.Valid || prevCooldown.String == "")
		if !unchanged {
			s.invalidateCandidateCache()
		}
	}
	return err
}

// PickKeyForEndpoint returns one enabled key bound to the endpoint (prefers valid/healthy).
func (s *Store) PickKeyForEndpoint(ctx context.Context, endpointID int64) (*APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := fmtTime(nowUTC())
	row := s.db.QueryRowContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1 AND k.endpoint_id = ?
  AND (e.enabled IS NULL OR e.enabled = 1)
  AND (k.cooldown_until IS NULL OR k.cooldown_until < ?)
  AND k.status NOT IN ('invalid', 'exhausted')
ORDER BY
  CASE k.status WHEN 'valid' THEN 0 WHEN 'unknown' THEN 1 WHEN 'rate_limited' THEN 2 WHEN 'error' THEN 3 ELSE 4 END,
  k.priority DESC, k.id ASC
LIMIT 1`, endpointID, now)
	k, err := s.scanKey(row)
	if err == sql.ErrNoRows {
		// fallback: any enabled key on endpoint even if cooled/invalid-ish
		row2 := s.db.QueryRowContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, COALESCE(k.max_inflight,0), k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1 AND k.endpoint_id = ?
ORDER BY k.priority DESC, k.id ASC LIMIT 1`, endpointID)
		k2, err2 := s.scanKey(row2)
		if err2 == sql.ErrNoRows {
			return nil, nil
		}
		if err2 != nil {
			return nil, err2
		}
		return &k2, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// SetKeyMaxInflight sets the per-key concurrent upstream attempt cap (0 = unlimited).
func (s *Store) SetKeyMaxInflight(ctx context.Context, id int64, n int) error {
	if n < 0 {
		return fmt.Errorf("max_inflight must be >= 0")
	}
	if n > 10_000 {
		n = 10_000
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE api_keys SET max_inflight = ?, updated_at = ? WHERE id = ?`, n, fmtTime(nowUTC()), id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("not found")
	}
	s.invalidateCandidateCache()
	return nil
}
