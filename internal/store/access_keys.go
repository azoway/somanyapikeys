package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrAccessKeyRejected means the Bearer secret matches a known access_keys row
// that is disabled or expired. Auth middleware must fail closed and must not
// fall through to legacy GATEWAY_TOKEN for the same secret.
var ErrAccessKeyRejected = errors.New("access key rejected")

// AccessKey is a client credential for calling the gateway /v1 API.
// Distinct from APIKey (upstream provider keys in the pool).
type AccessKey struct {
	ID              int64      `json:"id"`
	Key             string     `json:"key,omitempty"` // full secret only on create/reveal
	KeyPrefix       string     `json:"key_prefix"`
	Label           string     `json:"label"`
	Enabled         bool       `json:"enabled"`
	RateLimitPerMin int        `json:"rate_limit_per_min"` // 0 = unlimited (still subject to gateway IP limit)
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	TokenQuota      int64      `json:"token_quota"`    // lifetime total_tokens budget; 0 = unlimited
	TokensUsed      int64      `json:"tokens_used"`    // accumulated total_tokens (async log pipeline)
	AllowedModels   string     `json:"allowed_models"` // comma-separated exact model ids; empty = all
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// AccessKeyAuth is the result of a successful client-key validation (hot path).
type AccessKeyAuth struct {
	ID              int64
	RateLimitPerMin int
	TokenQuota      int64
	TokensUsed      int64
	AllowedModels   []string
}

// QuotaExceeded reports lifetime token-budget exhaustion (0 quota = unlimited).
// TokensUsed is bumped in the async log pipeline, so this reads a slightly
// stale counter — acceptable lag by design.
func (a *AccessKeyAuth) QuotaExceeded() bool {
	return a != nil && a.TokenQuota > 0 && a.TokensUsed >= a.TokenQuota
}

// ModelAllowed matches the CLIENT-requested model against this key's
// allowlist. An empty allowlist admits every model; a non-empty allowlist
// rejects requests whose model is absent — including an empty model (fail
// closed for bodies the gateway cannot parse a model out of).
func (a *AccessKeyAuth) ModelAllowed(model string) bool {
	if a == nil || len(a.AllowedModels) == 0 {
		return true
	}
	for _, m := range a.AllowedModels {
		if m == model {
			return true
		}
	}
	return false
}

// NormalizeAllowedModels trims, drops empties, and dedupes a comma-separated
// model allowlist while preserving order.
func NormalizeAllowedModels(raw string) string {
	seen := map[string]bool{}
	var out []string
	for _, m := range strings.Split(raw, ",") {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return strings.Join(out, ",")
}

func splitAllowedModels(raw string) []string {
	norm := NormalizeAllowedModels(raw)
	if norm == "" {
		return nil
	}
	return strings.Split(norm, ",")
}

// AccessKeyFilter for list.
type AccessKeyFilter struct {
	Enabled *bool
	Offset  int
	Limit   int
}

func randomToken(prefix string, nbytes int) (string, error) {
	if nbytes < 16 {
		nbytes = 24
	}
	b := make([]byte, nbytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// GenerateAccessKeySecret returns a new opaque client API key.
func GenerateAccessKeySecret() (string, error) {
	return randomToken("sk-gw-", 24)
}

// GenerateAdminToken returns a new admin login token.
func GenerateAdminToken() (string, error) {
	return randomToken("sk-admin-", 24)
}

// EnsureAccessKeysSchema creates the client access_keys table.
func (s *Store) EnsureAccessKeysSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS access_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  key_value TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL DEFAULT '',
  key_prefix TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  rate_limit_per_min INTEGER NOT NULL DEFAULT 0,
  expires_at TEXT,
  token_quota INTEGER NOT NULL DEFAULT 0,
  tokens_used INTEGER NOT NULL DEFAULT 0,
  allowed_models TEXT NOT NULL DEFAULT '',
  last_used_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_access_keys_hash ON access_keys(key_hash);
CREATE INDEX IF NOT EXISTS idx_access_keys_enabled ON access_keys(enabled);
CREATE TABLE IF NOT EXISTS admin_audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  action TEXT NOT NULL,
  target_type TEXT NOT NULL DEFAULT '',
  target_id INTEGER NOT NULL DEFAULT 0,
  detail TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_admin_audit_created ON admin_audit(created_at DESC);
`)
	if err != nil {
		return err
	}
	// Migration for existing DBs created before rate_limit_per_min.
	cols, err := s.tableColumns(ctx, "access_keys")
	if err != nil {
		return err
	}
	if !cols["rate_limit_per_min"] {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE access_keys ADD COLUMN rate_limit_per_min INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	// Migration for expiry / quota / allowlist (multi-tenant access keys).
	for col, ddl := range map[string]string{
		"expires_at":     `ALTER TABLE access_keys ADD COLUMN expires_at TEXT`,
		"token_quota":    `ALTER TABLE access_keys ADD COLUMN token_quota INTEGER NOT NULL DEFAULT 0`,
		"tokens_used":    `ALTER TABLE access_keys ADD COLUMN tokens_used INTEGER NOT NULL DEFAULT 0`,
		"allowed_models": `ALTER TABLE access_keys ADD COLUMN allowed_models TEXT NOT NULL DEFAULT ''`,
	} {
		if !cols[col] {
			if _, err := s.db.ExecContext(ctx, ddl); err != nil {
				return err
			}
		}
	}
	// Backfill key_hash for legacy rows so lookups take the indexed fast path.
	// Single connection: collect first, then update — never query with a cursor open.
	rows, err := s.db.QueryContext(ctx, `SELECT id, key_value FROM access_keys WHERE key_hash = '' OR key_hash IS NULL`)
	if err != nil {
		return err
	}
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
	_ = rows.Close()
	for _, p := range todo {
		plain, err := s.openKey(p.val)
		if err != nil {
			// Encrypted row without a usable secret: leave for the slow path.
			continue
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE access_keys SET key_hash = ? WHERE id = ?`, HashKey(plain), p.id); err != nil {
			return err
		}
	}
	return s.refreshAccessKeyHashGap(context.Background())
}

// refreshAccessKeyHashGap recounts rows lacking key_hash (gates the
// decrypt-scan slow path). Includes disabled rows so a hashless revoked
// secret still takes the slow path and fails closed. Caller must hold s.mu
// or be in single-user setup (migrate/bootstrap).
func (s *Store) refreshAccessKeyHashGap(ctx context.Context) error {
	var n int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM access_keys WHERE key_hash = '' OR key_hash IS NULL`).Scan(&n); err != nil {
		return err
	}
	s.accessKeyHashGap.Store(n)
	return nil
}

// CreateAccessKeyOpts holds optional tenancy fields applied atomically on insert.
type CreateAccessKeyOpts struct {
	Label         string
	Plain         string // empty = auto-generate
	ExpiresAt     *time.Time
	TokenQuota    int64
	AllowedModels string
}

// CreateAccessKey inserts a client key. If plain is empty, generates one.
// Returns the record with full Key populated once.
func (s *Store) CreateAccessKey(ctx context.Context, label, plain string) (*AccessKey, error) {
	return s.CreateAccessKeyWithOpts(ctx, CreateAccessKeyOpts{Label: label, Plain: plain})
}

// CreateAccessKeyWithOpts inserts a client key and optional expiry / quota /
// allowlist in a single statement so a partial create cannot go live.
func (s *Store) CreateAccessKeyWithOpts(ctx context.Context, opts CreateAccessKeyOpts) (*AccessKey, error) {
	label := strings.TrimSpace(opts.Label)
	plain := opts.Plain
	var err error
	if strings.TrimSpace(plain) == "" {
		plain, err = GenerateAccessKeySecret()
		if err != nil {
			return nil, err
		}
	}
	plain = strings.TrimSpace(plain)
	plain = strings.TrimPrefix(plain, "Bearer ")
	plain = strings.TrimSpace(plain)
	if len(plain) < 12 {
		return nil, fmt.Errorf("access key too short")
	}
	if opts.TokenQuota < 0 {
		return nil, fmt.Errorf("token_quota must be >= 0")
	}
	allowed := NormalizeAllowedModels(opts.AllowedModels)
	stored, err := s.sealKey(plain)
	if err != nil {
		return nil, err
	}
	hash := HashKey(plain)
	prefix := KeyPrefix(plain)
	ts := fmtTime(nowUTC())
	var expires any
	if opts.ExpiresAt != nil {
		expires = fmtTime(*opts.ExpiresAt)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_keys WHERE key_hash = ?`, hash).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, fmt.Errorf("access key already exists")
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO access_keys (
  key_value, key_hash, key_prefix, label, enabled, rate_limit_per_min,
  expires_at, token_quota, allowed_models, created_at
) VALUES (?, ?, ?, ?, 1, 0, ?, ?, ?, ?)`,
		stored, hash, prefix, label, expires, opts.TokenQuota, allowed, ts)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	_ = s.refreshAccessKeyHashGap(ctx)
	ak := &AccessKey{
		ID:              id,
		Key:             plain,
		KeyPrefix:       prefix,
		Label:           label,
		Enabled:         true,
		RateLimitPerMin: 0,
		TokenQuota:      opts.TokenQuota,
		AllowedModels:   allowed,
		CreatedAt:       nowUTC(),
	}
	if opts.ExpiresAt != nil {
		t := opts.ExpiresAt.UTC()
		ak.ExpiresAt = &t
	}
	return ak, nil
}

// GetAccessKey returns one client key by id.
// When reveal is true, Key is the decrypted full secret (admin view/copy).
func (s *Store) GetAccessKey(ctx context.Context, id int64, reveal bool) (*AccessKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var k AccessKey
	var en int
	var expires, lastUsed, created sql.NullString
	var stored string
	err := s.db.QueryRowContext(ctx, `
SELECT id, key_value, key_prefix, label, enabled, COALESCE(rate_limit_per_min,0),
       expires_at, COALESCE(token_quota,0), COALESCE(tokens_used,0), COALESCE(allowed_models,''),
       last_used_at, created_at
FROM access_keys WHERE id = ?`, id).Scan(
		&k.ID, &stored, &k.KeyPrefix, &k.Label, &en, &k.RateLimitPerMin,
		&expires, &k.TokenQuota, &k.TokensUsed, &k.AllowedModels, &lastUsed, &created)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("not found")
	}
	if err != nil {
		return nil, err
	}
	k.Enabled = en == 1
	k.ExpiresAt = parseTimePtr(expires)
	k.LastUsedAt = parseTimePtr(lastUsed)
	if t := parseTimePtr(created); t != nil {
		k.CreatedAt = *t
	}
	if reveal {
		plain, err := s.openKey(stored)
		if err != nil {
			return nil, fmt.Errorf("decrypt access key: %w", err)
		}
		k.Key = plain
	}
	return &k, nil
}

// ListAccessKeys returns client keys without full secrets.
func (s *Store) ListAccessKeys(ctx context.Context, f AccessKeyFilter) ([]AccessKey, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	where := []string{"1=1"}
	args := []any{}
	if f.Enabled != nil {
		where = append(where, "enabled = ?")
		if *f.Enabled {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_keys WHERE `+w, args...).Scan(&total); err != nil {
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
SELECT id, key_prefix, label, enabled, COALESCE(rate_limit_per_min,0),
       expires_at, COALESCE(token_quota,0), COALESCE(tokens_used,0), COALESCE(allowed_models,''),
       last_used_at, created_at
FROM access_keys WHERE `+w+` ORDER BY id DESC LIMIT ? OFFSET ?`, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	var out []AccessKey
	for rows.Next() {
		var k AccessKey
		var en int
		var expires, lastUsed, created sql.NullString
		if err := rows.Scan(&k.ID, &k.KeyPrefix, &k.Label, &en, &k.RateLimitPerMin,
			&expires, &k.TokenQuota, &k.TokensUsed, &k.AllowedModels, &lastUsed, &created); err != nil {
			return nil, 0, err
		}
		k.Enabled = en == 1
		k.ExpiresAt = parseTimePtr(expires)
		k.LastUsedAt = parseTimePtr(lastUsed)
		if t := parseTimePtr(created); t != nil {
			k.CreatedAt = *t
		}
		out = append(out, k)
	}
	return out, total, rows.Err()
}

// CountAccessKeys returns total client keys.
func (s *Store) CountAccessKeys(ctx context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_keys`).Scan(&n)
	return n, err
}

// SetAccessKeyEnabled toggles a client key.
func (s *Store) SetAccessKeyEnabled(ctx context.Context, id int64, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	en := 0
	if enabled {
		en = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET enabled = ? WHERE id = ?`, en, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	// Gap recount is cheap; keep it so any concurrent hash heal stays consistent.
	_ = s.refreshAccessKeyHashGap(ctx)
	return nil
}

// UpdateAccessKeyLabel updates label.
func (s *Store) UpdateAccessKeyLabel(ctx context.Context, id int64, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET label = ? WHERE id = ?`, strings.TrimSpace(label), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// SetAccessKeyRateLimit sets per-key RPM (0 = unlimited).
func (s *Store) SetAccessKeyRateLimit(ctx context.Context, id int64, rpm int) error {
	if rpm < 0 {
		rpm = 0
	}
	if rpm > 1_000_000 {
		return fmt.Errorf("rate_limit_per_min too large")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET rate_limit_per_min = ? WHERE id = ?`, rpm, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// SetAccessKeyExpiresAt sets (or clears, when at is nil) the key's expiry.
func (s *Store) SetAccessKeyExpiresAt(ctx context.Context, id int64, at *time.Time) error {
	var v any
	if at != nil {
		v = fmtTime(*at)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET expires_at = ? WHERE id = ?`, v, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// SetAccessKeyTokenQuota sets the lifetime total_tokens budget (0 = unlimited).
func (s *Store) SetAccessKeyTokenQuota(ctx context.Context, id int64, quota int64) error {
	if quota < 0 {
		return fmt.Errorf("token_quota must be >= 0")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET token_quota = ? WHERE id = ?`, quota, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// SetAccessKeyAllowedModels stores a normalized comma-separated model
// allowlist (empty = all models allowed).
func (s *Store) SetAccessKeyAllowedModels(ctx context.Context, id int64, models string) error {
	norm := NormalizeAllowedModels(models)
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET allowed_models = ? WHERE id = ?`, norm, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ResetAccessKeyTokensUsed zeroes the accumulated usage counter (explicit
// admin reset — the only supported mutation besides the pipeline bump).
func (s *Store) ResetAccessKeyTokensUsed(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE access_keys SET tokens_used = 0 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// InsertAdminAudit records a sensitive admin action (e.g. access-key reveal).
func (s *Store) InsertAdminAudit(ctx context.Context, action, targetType string, targetID int64, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO admin_audit (action, target_type, target_id, detail, created_at)
VALUES (?, ?, ?, ?, ?)`, action, targetType, targetID, detail, fmtTime(nowUTC()))
	return err
}

// DeleteAccessKey removes a client key.
func (s *Store) DeleteAccessKey(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM access_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	_ = s.refreshAccessKeyHashGap(ctx)
	return nil
}

// lastUsedTouchMin is the minimum interval between last_used_at writes for one access key.
const lastUsedTouchMin = 30 * time.Second

var (
	lastUsedTouchMu sync.Mutex
	lastUsedTouchAt = map[int64]time.Time{}
)

// ValidateAccessKey checks Bearer token against enabled client keys.
// On success optionally touches last_used_at (throttled).
// Disabled/expired known secrets return (false, ErrAccessKeyRejected).
func (s *Store) ValidateAccessKey(ctx context.Context, plain string) (bool, error) {
	auth, err := s.AuthenticateAccessKey(ctx, plain)
	return auth != nil, err
}

// AuthenticateAccessKey validates the client key and returns id + limits for
// hot-path use. A wrong/unknown secret returns (nil, nil). A secret that
// matches a disabled or expired row returns (nil, ErrAccessKeyRejected) so
// callers must not fall through to legacy GATEWAY_TOKEN. Quota exhaustion is
// NOT an auth failure — the fields are surfaced so the /v1 middleware can
// answer 429 instead of 401.
func (s *Store) AuthenticateAccessKey(ctx context.Context, plain string) (*AccessKeyAuth, error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return nil, nil
	}
	hash := HashKey(plain)
	s.mu.RLock()
	var id int64
	var enabled int
	var rpm int
	var stored string
	var expires sql.NullString
	var quota, used int64
	var allowed string
	err := s.db.QueryRowContext(ctx, `
SELECT id, enabled, COALESCE(rate_limit_per_min,0), key_value,
       expires_at, COALESCE(token_quota,0), COALESCE(tokens_used,0), COALESCE(allowed_models,'')
FROM access_keys WHERE key_hash = ? LIMIT 1`,
		hash).Scan(&id, &enabled, &rpm, &stored, &expires, &quota, &used, &allowed)
	s.mu.RUnlock()
	if err == sql.ErrNoRows {
		return s.authenticateAccessKeySlow(ctx, plain)
	}
	if err != nil {
		return nil, err
	}
	opened, err := s.openKey(stored)
	if err != nil {
		return nil, err
	}
	if !secureEqual(opened, plain) {
		// Hash collision or corrupt seal: treat as unknown (allow legacy fallback).
		return nil, nil
	}
	if enabled != 1 || accessKeyExpired(expires) {
		return nil, ErrAccessKeyRejected
	}
	s.touchAccessKeyLastUsed(id)
	return &AccessKeyAuth{
		ID: id, RateLimitPerMin: rpm,
		TokenQuota: quota, TokensUsed: used,
		AllowedModels: splitAllowedModels(allowed),
	}, nil
}

// accessKeyExpired treats a set, non-future expires_at as expired.
func accessKeyExpired(expires sql.NullString) bool {
	t := parseTimePtr(expires)
	return t != nil && !t.After(nowUTC())
}

func (s *Store) touchAccessKeyLastUsed(id int64) {
	now := time.Now()
	lastUsedTouchMu.Lock()
	prev, ok := lastUsedTouchAt[id]
	if ok && now.Sub(prev) < lastUsedTouchMin {
		lastUsedTouchMu.Unlock()
		return
	}
	lastUsedTouchAt[id] = now
	// Cap map size for long-running processes.
	if len(lastUsedTouchAt) > 10_000 {
		lastUsedTouchAt = map[int64]time.Time{id: now}
	}
	lastUsedTouchMu.Unlock()

	go func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.mu.Lock()
		_, _ = s.db.ExecContext(ctx2, `UPDATE access_keys SET last_used_at = ? WHERE id = ?`, fmtTime(nowUTC()), id)
		s.mu.Unlock()
	}()
}

func (s *Store) authenticateAccessKeySlow(ctx context.Context, plain string) (*AccessKeyAuth, error) {
	// Skip the decrypt-scan entirely when every row already carries a hash:
	// unknown tokens then cost one indexed miss, not a full-table scan.
	// (Must include disabled rows so a hashless disabled secret still rejects
	// rather than falling through to legacy GATEWAY_TOKEN.)
	if s.accessKeyHashGap.Load() == 0 {
		return nil, nil
	}
	s.mu.RLock()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, enabled, COALESCE(rate_limit_per_min,0), key_value,
       expires_at, COALESCE(token_quota,0), COALESCE(tokens_used,0), COALESCE(allowed_models,'')
FROM access_keys WHERE key_hash = '' OR key_hash IS NULL`)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	var match *AccessKeyAuth
	for rows.Next() {
		var id int64
		var enabled int
		var rpm int
		var stored string
		var expires sql.NullString
		var quota, used int64
		var allowed string
		if err := rows.Scan(&id, &enabled, &rpm, &stored, &expires, &quota, &used, &allowed); err != nil {
			_ = rows.Close()
			s.mu.RUnlock()
			return nil, err
		}
		opened, err := s.openKey(stored)
		if err != nil {
			continue
		}
		if !secureEqual(opened, plain) {
			continue
		}
		// Secret matches a known row: never treat as unknown for legacy fallback.
		if enabled != 1 || accessKeyExpired(expires) {
			_ = rows.Close()
			s.mu.RUnlock()
			return nil, ErrAccessKeyRejected
		}
		match = &AccessKeyAuth{
			ID: id, RateLimitPerMin: rpm,
			TokenQuota: quota, TokensUsed: used,
			AllowedModels: splitAllowedModels(allowed),
		}
		break
	}
	err = rows.Err()
	_ = rows.Close()
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if match != nil {
		s.healAccessKeyHash(ctx, match.ID, plain)
		s.touchAccessKeyLastUsed(match.ID)
	}
	return match, nil
}

// healAccessKeyHash writes the computed hash back to a legacy row so future
// lookups take the indexed fast path.
func (s *Store) healAccessKeyHash(ctx context.Context, id int64, plain string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.ExecContext(ctx, `UPDATE access_keys SET key_hash = ? WHERE id = ?`, HashKey(plain), id); err != nil {
		return
	}
	_ = s.refreshAccessKeyHashGap(ctx)
}

func secureEqual(a, b string) bool {
	// constant-time via sha256 to avoid import cycle with auth
	if len(a) != len(b) {
		// still hash both for timing-ish parity
		_ = sha256.Sum256([]byte(a))
		_ = sha256.Sum256([]byte(b))
		return false
	}
	sa := sha256.Sum256([]byte(a))
	sb := sha256.Sum256([]byte(b))
	var v byte
	for i := 0; i < len(sa); i++ {
		v |= sa[i] ^ sb[i]
	}
	return v == 0
}

// Meta helpers for bootstrap admin token storage.
const (
	MetaAdminToken      = "admin_token"
	MetaBootstrapDone   = "bootstrap_done"
	MetaCredentialsNote = "credentials_file"
)
