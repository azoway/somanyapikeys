package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

	// crypto is this store's at-rest encryption state. Plain Open wires it to the
	// process-wide default (configured by the deprecated package-level
	// SetKeyEncryptionSecret); OpenWithOptions gives the store a private state.
	crypto *cryptoState

	// allowPrivate overrides the deprecated package-level AllowPrivateEndpoints
	// when non-nil (set via OpenWithOptions or SetAllowPrivateEndpoints).
	allowPrivate atomic.Pointer[bool]

	// accessKeyHashGap counts enabled access_keys rows with an empty key_hash.
	// When zero, AuthenticateAccessKey skips the decrypt-scan slow path.
	accessKeyHashGap atomic.Int64
}

// OpenOptions configures a Store without touching package-level globals.
type OpenOptions struct {
	// KeyEncryptionSecret enables at-rest encryption for this store only
	// (empty = plaintext). Applied before migrate so hash backfills can decrypt.
	KeyEncryptionSecret string
	// AllowPrivateEndpoints permits private/loopback endpoint URLs and
	// outbound dials (SSRF gate).
	AllowPrivateEndpoints bool
}

func Open(path string) (*Store, error) {
	return open(path, nil)
}

// OpenWithOptions opens a store with per-instance crypto and SSRF policy,
// replacing the deprecated AllowPrivateEndpoints / SetKeyEncryptionSecret globals.
func OpenWithOptions(path string, opts OpenOptions) (*Store, error) {
	return open(path, &opts)
}

func open(path string, opts *OpenOptions) (*Store, error) {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	// Data dir: owner-only (best-effort; ignore on unsupported FS).
	_ = os.Chmod(dir, 0o700)

	// WAL + synchronous(NORMAL) is the documented safe pairing; the default FULL
	// would fsync every autocommit on the hot path.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, crypto: defaultCrypto}
	if opts != nil {
		cs := &cryptoState{}
		if err := cs.configure(opts.KeyEncryptionSecret); err != nil {
			_ = db.Close()
			return nil, err
		}
		s.crypto = cs
		v := opts.AllowPrivateEndpoints
		s.allowPrivate.Store(&v)
	}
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
	if err := s.seedTokenTotals(); err != nil {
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
			plain, err := s.openKey(p.val)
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
//
// Deprecated: process-wide fallback kept so existing callers compile. Prefer
// OpenWithOptions or (*Store).SetAllowPrivateEndpoints.
var AllowPrivateEndpoints bool

// SetAllowPrivateEndpoints sets this store's SSRF policy, overriding the
// deprecated package-level AllowPrivateEndpoints.
func (s *Store) SetAllowPrivateEndpoints(v bool) {
	s.allowPrivate.Store(&v)
}

func (s *Store) allowPrivateEndpoints() bool {
	if p := s.allowPrivate.Load(); p != nil {
		return *p
	}
	return AllowPrivateEndpoints
}

/* ── Meta ── */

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

/* ── Scan helpers ── */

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

// scanKey decrypts key_value via this store's crypto state.
func (s *Store) scanKey(row scannable) (APIKey, error) {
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
	if plain, err := s.openKey(k.Key); err != nil {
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
