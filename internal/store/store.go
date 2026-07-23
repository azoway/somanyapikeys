package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
	mu sync.RWMutex

	// Short-lived cache for PickCandidatesForModel (hot path on every /v1 request).
	// Invalidated on key/endpoint/model-map/discovery mutations.
	candCacheMu sync.Mutex
	candCache   map[string]candCacheEntry
}

type candCacheEntry struct {
	at    time.Time
	keys  []APIKey
	limit int
}

const candidateCacheTTL = 2 * time.Second

func Open(path string) (*Store, error) {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	// Data dir: owner-only (best-effort; ignore on unsupported FS).
	_ = os.Chmod(dir, 0o700)

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// DB + WAL sidecars + credentials: 0600 so local multi-user hosts cannot read secrets.
	RestrictDataFiles(path)
	return s, nil
}

// RestrictDataFiles chmods SQLite files, credentials, and encryption secret under the DB directory to 0600.
// Safe to call repeatedly (e.g. after bootstrap writes credentials.txt).
func RestrictDataFiles(dbPath string) {
	restrictFileMode(dbPath, 0o600)
	restrictFileMode(dbPath+"-wal", 0o600)
	restrictFileMode(dbPath+"-shm", 0o600)
	dir := filepath.Dir(dbPath)
	if dir == "" {
		dir = "."
	}
	restrictFileMode(filepath.Join(dir, "credentials.txt"), 0o600)
	restrictFileMode(filepath.Join(dir, KeyEncryptionSecretFile), 0o600)
}

func restrictFileMode(path string, mode os.FileMode) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return
	}
	_ = os.Chmod(path, mode)
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS endpoints (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  base_url TEXT NOT NULL UNIQUE,
  is_system INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  key_value TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL DEFAULT '',
  key_prefix TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  endpoint_id INTEGER NOT NULL DEFAULT 1,
  priority INTEGER NOT NULL DEFAULT 100,
  enabled INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'unknown',
  success_count INTEGER NOT NULL DEFAULT 0,
  fail_count INTEGER NOT NULL DEFAULT 0,
  last_used_at TEXT,
  last_probed_at TEXT,
  last_error TEXT NOT NULL DEFAULT '',
  cooldown_until TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS request_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  request_id TEXT NOT NULL,
  method TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  mapped_model TEXT NOT NULL DEFAULT '',
  stream INTEGER NOT NULL DEFAULT 0,
  status_code INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  key_id INTEGER,
  key_prefix TEXT NOT NULL DEFAULT '',
  endpoint_id INTEGER,
  endpoint_url TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  success INTEGER NOT NULL DEFAULT 0,
  error_message TEXT NOT NULL DEFAULT '',
  client_ip TEXT NOT NULL DEFAULT '',
  prompt_tokens INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  total_tokens INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS schedule_logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  request_id TEXT NOT NULL,
  attempt INTEGER NOT NULL DEFAULT 1,
  key_id INTEGER NOT NULL,
  key_prefix TEXT NOT NULL DEFAULT '',
  endpoint_id INTEGER NOT NULL DEFAULT 0,
  endpoint_url TEXT NOT NULL DEFAULT '',
  priority INTEGER NOT NULL DEFAULT 0,
  action TEXT NOT NULL DEFAULT '',
  status_code INTEGER NOT NULL DEFAULT 0,
  classify TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  latency_ms INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS discovered_models (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  endpoint_id INTEGER NOT NULL,
  model_id TEXT NOT NULL,
  owned_by TEXT NOT NULL DEFAULT '',
  object TEXT NOT NULL DEFAULT 'model',
  raw_json TEXT NOT NULL DEFAULT '',
  discovered_at TEXT NOT NULL,
  UNIQUE(endpoint_id, model_id)
);

CREATE TABLE IF NOT EXISTS model_maps (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  client_model TEXT NOT NULL,
  target_model TEXT NOT NULL,
  endpoint_id INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  note TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(client_model, endpoint_id)
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	// Upgrade columns before creating indexes that reference them.
	if err := s.ensureColumns(); err != nil {
		return err
	}
	indexes := `
CREATE INDEX IF NOT EXISTS idx_keys_enabled_status ON api_keys(enabled, status);
CREATE INDEX IF NOT EXISTS idx_keys_cooldown ON api_keys(cooldown_until);
CREATE INDEX IF NOT EXISTS idx_keys_priority ON api_keys(priority DESC);
CREATE INDEX IF NOT EXISTS idx_keys_endpoint ON api_keys(endpoint_id);
CREATE INDEX IF NOT EXISTS idx_req_logs_created ON request_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_req_logs_rid ON request_logs(request_id);
CREATE INDEX IF NOT EXISTS idx_sched_logs_created ON schedule_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sched_logs_rid ON schedule_logs(request_id);
CREATE INDEX IF NOT EXISTS idx_discovered_models_ep ON discovered_models(endpoint_id);
CREATE INDEX IF NOT EXISTS idx_model_maps_client ON model_maps(client_model);
`
	if _, err := s.db.Exec(indexes); err != nil {
		return err
	}
	if err := s.EnsureAccessKeysSchema(); err != nil {
		return err
	}
	return s.seedDefaultEndpoint()
}

func (s *Store) ensureColumns() error {
	// Upgrade older DBs that lack endpoint_id / priority / key_hash
	cols, err := s.tableColumns("api_keys")
	if err != nil {
		return err
	}
	if !cols["endpoint_id"] {
		if _, err := s.db.Exec(`ALTER TABLE api_keys ADD COLUMN endpoint_id INTEGER NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}
	if !cols["priority"] {
		if _, err := s.db.Exec(`ALTER TABLE api_keys ADD COLUMN priority INTEGER NOT NULL DEFAULT 100`); err != nil {
			return err
		}
	}
	if !cols["key_hash"] {
		if _, err := s.db.Exec(`ALTER TABLE api_keys ADD COLUMN key_hash TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	// Backfill hashes for plaintext rows (encrypted rows without hash need re-import).
	rows, err := s.db.Query(`SELECT id, key_value FROM api_keys WHERE key_hash = '' OR key_hash IS NULL`)
	if err == nil {
		type pair struct {
			id  int64
			val string
		}
		var todo []pair
		for rows.Next() {
			var p pair
			if rows.Scan(&p.id, &p.val) == nil {
				todo = append(todo, p)
			}
		}
		rows.Close()
		for _, p := range todo {
			plain, err := OpenKey(p.val)
			if err != nil {
				continue
			}
			_, _ = s.db.Exec(`UPDATE api_keys SET key_hash = ? WHERE id = ?`, HashKey(plain), p.id)
		}
	}
	_, _ = s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_keys_hash ON api_keys(key_hash) WHERE key_hash != ''`)
	logCols, err := s.tableColumns("request_logs")
	if err != nil {
		return err
	}
	if !logCols["mapped_model"] {
		if _, err := s.db.Exec(`ALTER TABLE request_logs ADD COLUMN mapped_model TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	// Token usage columns (OpenAI-compatible usage from upstream responses).
	for _, col := range []string{"prompt_tokens", "completion_tokens", "total_tokens"} {
		if !logCols[col] {
			if _, err := s.db.Exec(fmt.Sprintf(`ALTER TABLE request_logs ADD COLUMN %s INTEGER NOT NULL DEFAULT 0`, col)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) tableColumns(table string) (map[string]bool, error) {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

func (s *Store) seedDefaultEndpoint() error {
	ts := fmtTime(nowUTC())
	_, err := s.db.Exec(`
INSERT INTO endpoints (name, base_url, is_system, enabled, created_at, updated_at)
VALUES (?, ?, 1, 1, ?, ?)
ON CONFLICT(base_url) DO NOTHING`,
		"NVIDIA Integrate", DefaultNVIDIABase, ts, ts)
	return err
}

func nowUTC() time.Time { return time.Now().UTC() }

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTimePtr(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s.String)
	if err != nil {
		t2, err2 := time.Parse(time.RFC3339, s.String)
		if err2 != nil {
			return nil
		}
		return &t2
	}
	return &t
}

func KeyPrefix(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 10 {
		return key
	}
	return key[:6] + "…" + key[len(key)-4:]
}

// NormalizeBaseURL trims and ensures OpenAI-style /v1 base (no trailing slash).
func NormalizeBaseURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	u = strings.TrimRight(u, "/")
	if u == "" {
		return "", fmt.Errorf("empty base url")
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("base url must start with http:// or https://")
	}
	return u, nil
}

// AllowPrivateEndpoints controls SSRF checks for custom endpoints (default false).
var AllowPrivateEndpoints bool

/* ── Endpoints ── */

func (s *Store) ListEndpoints(ctx context.Context) ([]Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints ORDER BY is_system DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Endpoint
	for rows.Next() {
		e, err := scanEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetEndpoint(ctx context.Context, id int64) (*Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints WHERE id = ?`, id)
	e, err := scanEndpoint(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) CreateEndpoint(ctx context.Context, name, baseURL string) (*Endpoint, error) {
	base, err := ValidateEndpointURL(baseURL, AllowPrivateEndpoints)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = base
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := fmtTime(nowUTC())
	res, err := s.db.ExecContext(ctx, `
INSERT INTO endpoints (name, base_url, is_system, enabled, created_at, updated_at)
VALUES (?, ?, 0, 1, ?, ?)`, name, base, ts, ts)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, fmt.Errorf("endpoint already exists: %s", base)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.invalidateCandidateCache()
	return s.getEndpointUnlocked(ctx, id)
}

func (s *Store) getEndpointUnlocked(ctx context.Context, id int64) (*Endpoint, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, base_url, is_system, enabled, created_at, updated_at
FROM endpoints WHERE id = ?`, id)
	e, err := scanEndpoint(row)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) UpdateEndpoint(ctx context.Context, id int64, name *string, enabled *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ep, err := s.getEndpointUnlocked(ctx, id)
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("endpoint not found")
	}
	n := ep.Name
	en := ep.Enabled
	if name != nil {
		n = strings.TrimSpace(*name)
	}
	if enabled != nil {
		en = *enabled
	}
	enInt := 0
	if en {
		enInt = 1
	}
	_, err = s.db.ExecContext(ctx, `UPDATE endpoints SET name = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		n, enInt, fmtTime(nowUTC()), id)
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DeleteEndpoint(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ep, err := s.getEndpointUnlocked(ctx, id)
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("endpoint not found")
	}
	if ep.IsSystem {
		return fmt.Errorf("cannot delete system endpoint")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys WHERE endpoint_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("endpoint still has %d keys; reassign or delete them first", n)
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM endpoints WHERE id = ?`, id)
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DefaultEndpointID(ctx context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM endpoints WHERE base_url = ? LIMIT 1`, DefaultNVIDIABase).Scan(&id)
	if err == sql.ErrNoRows {
		err = s.db.QueryRowContext(ctx, `SELECT id FROM endpoints ORDER BY is_system DESC, id ASC LIMIT 1`).Scan(&id)
	}
	return id, err
}

/* ── Keys ── */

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
	if prio == 0 && opts.Priority == 0 {
		// allow 0; default if completely unset from caller using -1 sentinel? use 100 default when not specified
	}
	// Admin sets explicit priority; default 100 when zero from empty form is handled by admin layer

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
	defer stmt.Close()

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
		stored, err := SealKey(k)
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
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE %s
ORDER BY k.priority DESC, k.id DESC LIMIT ? OFFSET ?`, w)
	args2 := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, q, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []APIKey
	for rows.Next() {
		k, err := scanKey(rows)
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
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.id = ?`, id)
	k, err := scanKey(row)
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
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		plain, err := OpenKey(k)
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
func (s *Store) invalidateCandidateCache() {
	s.candCacheMu.Lock()
	s.candCache = nil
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
	s.candCacheMu.Unlock()

	keys, err := s.pickCandidatesForModelUncached(ctx, limit, clientModel)
	if err != nil {
		return nil, err
	}
	s.candCacheMu.Lock()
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
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1
  AND (e.enabled IS NULL OR e.enabled = 1)
  AND (k.cooldown_until IS NULL OR k.cooldown_until < ?)
  AND k.status NOT IN ('invalid', 'exhausted')
ORDER BY
  k.priority DESC` + orderExtra + `,
  CASE k.status WHEN 'valid' THEN 0 WHEN 'unknown' THEN 1 WHEN 'rate_limited' THEN 2 WHEN 'error' THEN 3 ELSE 4 END,
  k.success_count DESC,
  k.fail_count ASC,
  k.id ASC
LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		k, err := scanKey(rows)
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
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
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
	defer rows.Close()
	var out []APIKey
	cutoff := time.Time{}
	if smart && validSkip > 0 {
		cutoff = nowUTC().Add(-validSkip)
	}
	for rows.Next() {
		k, err := scanKey(rows)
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
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.id IN (%s)`, strings.Join(placeholders, ","))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		k, err := scanKey(rows)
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
}

func (s *Store) ApplyOutcome(ctx context.Context, id int64, o KeyOutcome) error {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	} else {
		sets = append(sets, "fail_count = fail_count + 1")
	}
	if o.Disable {
		sets = append(sets, "enabled = 0")
	}
	args = append(args, id)
	q := fmt.Sprintf(`UPDATE api_keys SET %s WHERE id = ?`, strings.Join(sets, ", "))
	_, err := s.db.ExecContext(ctx, q, args...)
	if err == nil {
		// Cooldown / status / disable changes eligibility for the next pick.
		s.invalidateCandidateCache()
	}
	return err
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
			rows.Close()
			return nil, err
		}
		st.ByStatus[status] = n
	}
	rows.Close()
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(success_count),0), COALESCE(SUM(fail_count),0) FROM api_keys`).
		Scan(&st.SuccessTotal, &st.FailTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints`).Scan(&st.Endpoints)
	_ = s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0)
FROM request_logs`).Scan(&st.PromptTokens, &st.CompletionTokens, &st.TotalTokens)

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

	if mrows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(NULLIF(TRIM(model),''), '(none)') AS m,
       COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0), COUNT(*)
FROM request_logs
WHERE total_tokens > 0 OR prompt_tokens > 0 OR completion_tokens > 0
GROUP BY m
ORDER BY 4 DESC
LIMIT 8`); err == nil {
		for mrows.Next() {
			var tm TokenByModel
			if err := mrows.Scan(&tm.Model, &tm.PromptTokens, &tm.CompletionTokens, &tm.TotalTokens, &tm.Requests); err != nil {
				break
			}
			st.TopModels = append(st.TopModels, tm)
		}
		mrows.Close()
	}

	var lastProbe sql.NullString
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'last_probe_at'`).Scan(&lastProbe)
	st.LastProbeAt = parseTimePtr(lastProbe)
	return st, nil
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO meta(key, value) VALUES(?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) MarkProbeFinished(ctx context.Context) error {
	return s.SetMeta(ctx, "last_probe_at", fmtTime(nowUTC()))
}

/* ── Logs ── */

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
  prompt_tokens, completion_tokens, total_tokens, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.RequestID, l.Method, l.Path, l.Model, l.MappedModel, stream, l.StatusCode, l.LatencyMs,
		l.KeyID, l.KeyPrefix, l.EndpointID, l.EndpointURL, l.Attempts, success, l.ErrorMessage, l.ClientIP,
		l.PromptTokens, l.CompletionTokens, l.TotalTokens, ts)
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
       prompt_tokens, completion_tokens, total_tokens, created_at
FROM request_logs WHERE `+w+` ORDER BY id DESC LIMIT ? OFFSET ?`, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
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
	defer rows.Close()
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

/* ── Discovered models ── */

// ReplaceDiscoveredModels replaces the cached model list for one endpoint.
func (s *Store) ReplaceDiscoveredModels(ctx context.Context, endpointID int64, models []DiscoveredModel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM discovered_models WHERE endpoint_id = ?`, endpointID); err != nil {
		return err
	}
	ts := fmtTime(nowUTC())
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO discovered_models (endpoint_id, model_id, owned_by, object, raw_json, discovered_at)
VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, m := range models {
		mid := strings.TrimSpace(m.ModelID)
		if mid == "" {
			continue
		}
		obj := m.Object
		if obj == "" {
			obj = "model"
		}
		if _, err := stmt.ExecContext(ctx, endpointID, mid, m.OwnedBy, obj, "", ts); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.invalidateCandidateCache()
	return nil
}

func (s *Store) ListDiscoveredModels(ctx context.Context, endpointID int64) ([]DiscoveredModel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := `
SELECT d.id, d.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       d.model_id, d.owned_by, d.object, d.discovered_at
FROM discovered_models d
LEFT JOIN endpoints e ON e.id = d.endpoint_id`
	args := []any{}
	if endpointID > 0 {
		q += ` WHERE d.endpoint_id = ?`
		args = append(args, endpointID)
	}
	q += ` ORDER BY d.endpoint_id ASC, d.model_id ASC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DiscoveredModel
	for rows.Next() {
		var m DiscoveredModel
		var discovered sql.NullString
		if err := rows.Scan(&m.ID, &m.EndpointID, &m.EndpointName, &m.EndpointURL,
			&m.ModelID, &m.OwnedBy, &m.Object, &discovered); err != nil {
			return nil, err
		}
		if t := parseTimePtr(discovered); t != nil {
			m.DiscoveredAt = *t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CountDiscoveredModels(ctx context.Context, endpointID int64) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var n int64
	var err error
	if endpointID > 0 {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discovered_models WHERE endpoint_id = ?`, endpointID).Scan(&n)
	} else {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM discovered_models`).Scan(&n)
	}
	return n, err
}

// PickKeyForEndpoint returns one enabled key bound to the endpoint (prefers valid/healthy).
func (s *Store) PickKeyForEndpoint(ctx context.Context, endpointID int64) (*APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := fmtTime(nowUTC())
	row := s.db.QueryRowContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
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
	k, err := scanKey(row)
	if err == sql.ErrNoRows {
		// fallback: any enabled key on endpoint even if cooled/invalid-ish
		row2 := s.db.QueryRowContext(ctx, `
SELECT k.id, k.key_value, k.key_prefix, k.label, k.endpoint_id, COALESCE(e.name,''), COALESCE(e.base_url,''),
       k.priority, k.enabled, k.status, k.success_count, k.fail_count,
       k.last_used_at, k.last_probed_at, k.last_error, k.cooldown_until, k.created_at, k.updated_at
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
WHERE k.enabled = 1 AND k.endpoint_id = ?
ORDER BY k.priority DESC, k.id ASC LIMIT 1`, endpointID)
		k2, err2 := scanKey(row2)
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

/* ── Model maps ── */

func (s *Store) ListModelMaps(ctx context.Context) ([]ModelMap, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
ORDER BY m.client_model ASC, m.endpoint_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelMap
	for rows.Next() {
		m, err := scanModelMap(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetModelMap(ctx context.Context, id int64) (*ModelMap, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	row := s.db.QueryRowContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
WHERE m.id = ?`, id)
	m, err := scanModelMap(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ResolveModelMap returns target model for client model + endpoint.
// Priority (first hit wins):
//  1. exact match, endpoint-scoped
//  2. exact match, global (endpoint_id=0)
//  3. client_model="*" wildcard, endpoint-scoped
//  4. client_model="*" wildcard, global
//
// Empty string if no map. "*" is a catch-all fallback, not a partial pattern.
func (s *Store) ResolveModelMap(ctx context.Context, clientModel string, endpointID int64) (string, error) {
	clientModel = strings.TrimSpace(clientModel)
	if clientModel == "" {
		return "", nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	lookup := func(cm string, epID int64) (string, error) {
		var target string
		err := s.db.QueryRowContext(ctx, `
SELECT target_model FROM model_maps
WHERE enabled = 1 AND client_model = ? AND endpoint_id = ?
LIMIT 1`, cm, epID).Scan(&target)
		if err == sql.ErrNoRows {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return target, nil
	}

	// 1) exact + endpoint-scoped
	if endpointID > 0 {
		if t, err := lookup(clientModel, endpointID); err != nil {
			return "", err
		} else if t != "" {
			return t, nil
		}
	}
	// 2) exact + global
	if t, err := lookup(clientModel, 0); err != nil {
		return "", err
	} else if t != "" {
		return t, nil
	}
	// 3–4) "*" wildcard fallback (skip if client already asked for literal "*")
	if clientModel != "*" {
		if endpointID > 0 {
			if t, err := lookup("*", endpointID); err != nil {
				return "", err
			} else if t != "" {
				return t, nil
			}
		}
		if t, err := lookup("*", 0); err != nil {
			return "", err
		} else if t != "" {
			return t, nil
		}
	}
	return "", nil
}

func (s *Store) CreateModelMap(ctx context.Context, clientModel, targetModel string, endpointID int64, note string) (*ModelMap, error) {
	clientModel = strings.TrimSpace(clientModel)
	targetModel = strings.TrimSpace(targetModel)
	note = strings.TrimSpace(note)
	if clientModel == "" || targetModel == "" {
		return nil, fmt.Errorf("client_model and target_model required")
	}
	if endpointID < 0 {
		endpointID = 0
	}
	if endpointID > 0 {
		ep, err := s.GetEndpoint(ctx, endpointID)
		if err != nil {
			return nil, err
		}
		if ep == nil {
			return nil, fmt.Errorf("endpoint not found")
		}
	}
	ts := fmtTime(nowUTC())
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO model_maps (client_model, target_model, endpoint_id, enabled, note, created_at, updated_at)
VALUES (?, ?, ?, 1, ?, ?, ?)`, clientModel, targetModel, endpointID, note, ts, ts)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("mapping already exists for this client_model and endpoint")
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	s.invalidateCandidateCache()
	return s.getModelMapUnlocked(ctx, id)
}

// ModelMapImportItem is one row for batch map import.
type ModelMapImportItem struct {
	ClientModel string `json:"client_model"`
	TargetModel string `json:"target_model"`
	EndpointID  int64  `json:"endpoint_id"`
	Note        string `json:"note"`
}

// ModelMapImportResult summarizes batch upsert.
type ModelMapImportResult struct {
	Inserted int      `json:"inserted"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Invalid  int      `json:"invalid"`
	Errors   []string `json:"errors,omitempty"`
}

// ImportModelMaps upserts mappings (ON CONFLICT client_model+endpoint_id).
func (s *Store) ImportModelMaps(ctx context.Context, items []ModelMapImportItem) (*ModelMapImportResult, error) {
	res := &ModelMapImportResult{}
	if len(items) == 0 {
		return res, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ts := fmtTime(nowUTC())
	for _, it := range items {
		cm := strings.TrimSpace(it.ClientModel)
		tm := strings.TrimSpace(it.TargetModel)
		note := strings.TrimSpace(it.Note)
		ep := it.EndpointID
		if ep < 0 {
			ep = 0
		}
		if cm == "" || tm == "" {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, "client_model and target_model required")
			}
			continue
		}
		if ep > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints WHERE id = ?`, ep).Scan(&n); err != nil {
				return nil, err
			}
			if n == 0 {
				res.Invalid++
				if len(res.Errors) < 20 {
					res.Errors = append(res.Errors, fmt.Sprintf("endpoint %d not found for %s", ep, cm))
				}
				continue
			}
		}
		// try update existing
		r, err := tx.ExecContext(ctx, `
UPDATE model_maps SET target_model = ?, note = ?, enabled = 1, updated_at = ?
WHERE client_model = ? AND endpoint_id = ?`, tm, note, ts, cm, ep)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		n, _ := r.RowsAffected()
		if n > 0 {
			res.Updated++
			continue
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO model_maps (client_model, target_model, endpoint_id, enabled, note, created_at, updated_at)
VALUES (?, ?, ?, 1, ?, ?, ?)`, cm, tm, ep, note, ts, ts)
		if err != nil {
			res.Invalid++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
			continue
		}
		res.Inserted++
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateCandidateCache()
	return res, nil
}

// GatewayModel is a client-facing model entry for GET /v1/models aggregation.
type GatewayModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	OwnedBy string `json:"owned_by"`
	// Source is "map" or "discovered"
	Source string `json:"source,omitempty"`
}

// ListGatewayModels returns unique client-facing model ids from maps + discovered models.
func (s *Store) ListGatewayModels(ctx context.Context) ([]GatewayModel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]GatewayModel{}

	// Enabled maps: expose client_model as the public id
	rows, err := s.db.QueryContext(ctx, `
SELECT client_model FROM model_maps WHERE enabled = 1 ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		id = strings.TrimSpace(id)
		// "*" is a catch-all rewrite rule, not a listable public model id.
		if id == "" || id == "*" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = GatewayModel{ID: id, Object: "model", OwnedBy: "gateway", Source: "map"}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Discovered models from enabled endpoints
	rows, err = s.db.QueryContext(ctx, `
SELECT DISTINCT dm.model_id, COALESCE(dm.owned_by,'')
FROM discovered_models dm
JOIN endpoints e ON e.id = dm.endpoint_id
WHERE e.enabled = 1
ORDER BY dm.model_id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, owned string
		if err := rows.Scan(&id, &owned); err != nil {
			rows.Close()
			return nil, err
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			if owned == "" {
				owned = "upstream"
			}
			seen[id] = GatewayModel{ID: id, Object: "model", OwnedBy: owned, Source: "discovered"}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]GatewayModel, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	// stable-ish: sort by id
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].ID < out[i].ID {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}

func (s *Store) getModelMapUnlocked(ctx context.Context, id int64) (*ModelMap, error) {
	// caller may hold write lock; use direct query without re-locking
	row := s.db.QueryRowContext(ctx, `
SELECT m.id, m.client_model, m.target_model, m.endpoint_id, COALESCE(e.name,''),
       m.enabled, m.note, m.created_at, m.updated_at
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
WHERE m.id = ?`, id)
	m, err := scanModelMap(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) UpdateModelMap(ctx context.Context, id int64, target *string, endpointID *int64, enabled *bool, note *string) error {
	cur, err := s.GetModelMap(ctx, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return fmt.Errorf("not found")
	}
	tgt := cur.TargetModel
	ep := cur.EndpointID
	en := cur.Enabled
	nt := cur.Note
	if target != nil {
		tgt = strings.TrimSpace(*target)
		if tgt == "" {
			return fmt.Errorf("target_model empty")
		}
	}
	if endpointID != nil {
		ep = *endpointID
		if ep < 0 {
			ep = 0
		}
		if ep > 0 {
			e, err := s.GetEndpoint(ctx, ep)
			if err != nil {
				return err
			}
			if e == nil {
				return fmt.Errorf("endpoint not found")
			}
		}
	}
	if enabled != nil {
		en = *enabled
	}
	if note != nil {
		nt = strings.TrimSpace(*note)
	}
	enI := 0
	if en {
		enI = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(ctx, `
UPDATE model_maps SET target_model = ?, endpoint_id = ?, enabled = ?, note = ?, updated_at = ?
WHERE id = ?`, tgt, ep, enI, nt, fmtTime(nowUTC()), id)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return fmt.Errorf("mapping conflict for this client_model and endpoint")
	}
	if err == nil {
		s.invalidateCandidateCache()
	}
	return err
}

func (s *Store) DeleteModelMap(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM model_maps WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	s.invalidateCandidateCache()
	return nil
}

func scanModelMap(row scannable) (ModelMap, error) {
	var m ModelMap
	var en int
	var created, updated sql.NullString
	err := row.Scan(&m.ID, &m.ClientModel, &m.TargetModel, &m.EndpointID, &m.EndpointName,
		&en, &m.Note, &created, &updated)
	if err != nil {
		return m, err
	}
	m.Enabled = en == 1
	if t := parseTimePtr(created); t != nil {
		m.CreatedAt = *t
	}
	if t := parseTimePtr(updated); t != nil {
		m.UpdatedAt = *t
	}
	return m, nil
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
// Uses max-id cutoff + batched deletes to avoid long single-statement locks on large tables.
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

	s.mu.Lock()
	defer s.mu.Unlock()

	res := &TrimLogsResult{RequestKept: keepReq, ScheduleKept: keepSched}

	var nReq int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs`).Scan(&nReq); err != nil {
		return nil, err
	}
	if nReq > int64(keepReq) {
		var minKeepID int64
		// id of the oldest row among the newest keepReq rows
		err := s.db.QueryRowContext(ctx, `
SELECT id FROM request_logs ORDER BY id DESC LIMIT 1 OFFSET ?`, keepReq-1).Scan(&minKeepID)
		if err == nil {
			const batch = 2000
			for {
				r, err := s.db.ExecContext(ctx, `
DELETE FROM request_logs WHERE id < ? AND id IN (
  SELECT id FROM request_logs WHERE id < ? ORDER BY id ASC LIMIT ?
)`, minKeepID, minKeepID, batch)
				if err != nil {
					return nil, fmt.Errorf("trim request_logs: %w", err)
				}
				n, _ := r.RowsAffected()
				res.RequestDeleted += n
				if n < batch {
					break
				}
			}
		}
	}

	var nSched int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedule_logs`).Scan(&nSched); err != nil {
		return nil, err
	}
	if nSched > int64(keepSched) {
		var minKeepID int64
		err := s.db.QueryRowContext(ctx, `
SELECT id FROM schedule_logs ORDER BY id DESC LIMIT 1 OFFSET ?`, keepSched-1).Scan(&minKeepID)
		if err == nil {
			const batch = 5000
			for {
				r, err := s.db.ExecContext(ctx, `
DELETE FROM schedule_logs WHERE id < ? AND id IN (
  SELECT id FROM schedule_logs WHERE id < ? ORDER BY id ASC LIMIT ?
)`, minKeepID, minKeepID, batch)
				if err != nil {
					return nil, fmt.Errorf("trim schedule_logs: %w", err)
				}
				n, _ := r.RowsAffected()
				res.ScheduleDeleted += n
				if n < batch {
					break
				}
			}
		}
	}

	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs`).Scan(&res.RequestTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedule_logs`).Scan(&res.ScheduleTotal)
	return res, nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanEndpoint(row scannable) (Endpoint, error) {
	var e Endpoint
	var sys, en int
	var created, updated sql.NullString
	err := row.Scan(&e.ID, &e.Name, &e.BaseURL, &sys, &en, &created, &updated)
	if err != nil {
		return e, err
	}
	e.IsSystem = sys == 1
	e.Enabled = en == 1
	if t := parseTimePtr(created); t != nil {
		e.CreatedAt = *t
	}
	if t := parseTimePtr(updated); t != nil {
		e.UpdatedAt = *t
	}
	return e, nil
}

func scanKey(row scannable) (APIKey, error) {
	var k APIKey
	var enabled int
	var lastUsed, lastProbed, cooldown, created, updated sql.NullString
	err := row.Scan(
		&k.ID, &k.Key, &k.KeyPrefix, &k.Label, &k.EndpointID, &k.EndpointName, &k.EndpointURL,
		&k.Priority, &enabled, &k.Status,
		&k.SuccessCount, &k.FailCount, &lastUsed, &lastProbed, &k.LastError, &cooldown,
		&created, &updated,
	)
	if err != nil {
		return k, err
	}
	if plain, err := OpenKey(k.Key); err != nil {
		return k, err
	} else {
		k.Key = plain
	}
	k.Enabled = enabled == 1
	k.LastUsedAt = parseTimePtr(lastUsed)
	k.LastProbedAt = parseTimePtr(lastProbed)
	k.CooldownUntil = parseTimePtr(cooldown)
	if t := parseTimePtr(created); t != nil {
		k.CreatedAt = *t
	}
	if t := parseTimePtr(updated); t != nil {
		k.UpdatedAt = *t
	}
	return k, nil
}

func scanRequestLog(row scannable) (RequestLog, error) {
	var l RequestLog
	var stream, success int
	var keyID, epID sql.NullInt64
	var created sql.NullString
	err := row.Scan(
		&l.ID, &l.RequestID, &l.Method, &l.Path, &l.Model, &l.MappedModel, &stream, &l.StatusCode, &l.LatencyMs,
		&keyID, &l.KeyPrefix, &epID, &l.EndpointURL, &l.Attempts, &success, &l.ErrorMessage, &l.ClientIP,
		&l.PromptTokens, &l.CompletionTokens, &l.TotalTokens, &created,
	)
	if err != nil {
		return l, err
	}
	l.Stream = stream == 1
	l.Success = success == 1
	if keyID.Valid {
		v := keyID.Int64
		l.KeyID = &v
	}
	if epID.Valid {
		v := epID.Int64
		l.EndpointID = &v
	}
	if t := parseTimePtr(created); t != nil {
		l.CreatedAt = *t
	}
	return l, nil
}

func scanScheduleLog(row scannable) (ScheduleLog, error) {
	var l ScheduleLog
	var created sql.NullString
	err := row.Scan(
		&l.ID, &l.RequestID, &l.Attempt, &l.KeyID, &l.KeyPrefix, &l.EndpointID, &l.EndpointURL, &l.Priority,
		&l.Action, &l.StatusCode, &l.Classify, &l.Message, &l.LatencyMs, &created,
	)
	if err != nil {
		return l, err
	}
	if t := parseTimePtr(created); t != nil {
		l.CreatedAt = *t
	}
	return l, nil
}
