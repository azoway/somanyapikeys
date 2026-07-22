package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// AccessKey is a client credential for calling the gateway /v1 API.
// Distinct from APIKey (upstream provider keys in the pool).
type AccessKey struct {
	ID         int64      `json:"id"`
	Key        string     `json:"key,omitempty"` // full secret only on create
	KeyPrefix  string     `json:"key_prefix"`
	Label      string     `json:"label"`
	Enabled    bool       `json:"enabled"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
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
func (s *Store) EnsureAccessKeysSchema() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS access_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  key_value TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL DEFAULT '',
  key_prefix TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_used_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_access_keys_hash ON access_keys(key_hash);
CREATE INDEX IF NOT EXISTS idx_access_keys_enabled ON access_keys(enabled);
`)
	return err
}

// CreateAccessKey inserts a client key. If plain is empty, generates one.
// Returns the record with full Key populated once.
func (s *Store) CreateAccessKey(ctx context.Context, label, plain string) (*AccessKey, error) {
	label = strings.TrimSpace(label)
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
	stored, err := SealKey(plain)
	if err != nil {
		return nil, err
	}
	hash := HashKey(plain)
	prefix := KeyPrefix(plain)
	ts := fmtTime(nowUTC())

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
INSERT INTO access_keys (key_value, key_hash, key_prefix, label, enabled, created_at)
VALUES (?, ?, ?, ?, 1, ?)`, stored, hash, prefix, label, ts)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &AccessKey{
		ID:        id,
		Key:       plain,
		KeyPrefix: prefix,
		Label:     label,
		Enabled:   true,
		CreatedAt: nowUTC(),
	}, nil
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
SELECT id, key_prefix, label, enabled, last_used_at, created_at
FROM access_keys WHERE `+w+` ORDER BY id DESC LIMIT ? OFFSET ?`, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AccessKey
	for rows.Next() {
		var k AccessKey
		var en int
		var lastUsed, created sql.NullString
		if err := rows.Scan(&k.ID, &k.KeyPrefix, &k.Label, &en, &lastUsed, &created); err != nil {
			return nil, 0, err
		}
		k.Enabled = en == 1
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
	return nil
}

// ValidateAccessKey checks Bearer token against enabled client keys.
// On success optionally touches last_used_at.
func (s *Store) ValidateAccessKey(ctx context.Context, plain string) (bool, error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return false, nil
	}
	hash := HashKey(plain)
	s.mu.RLock()
	var id int64
	var enabled int
	var stored string
	err := s.db.QueryRowContext(ctx, `
SELECT id, enabled, key_value FROM access_keys WHERE key_hash = ? LIMIT 1`, hash).Scan(&id, &enabled, &stored)
	s.mu.RUnlock()
	if err == sql.ErrNoRows {
		// Fallback: scan open (legacy rows without hash) — rare
		return s.validateAccessKeySlow(ctx, plain)
	}
	if err != nil {
		return false, err
	}
	if enabled != 1 {
		return false, nil
	}
	opened, err := OpenKey(stored)
	if err != nil {
		return false, err
	}
	if !secureEqual(opened, plain) {
		return false, nil
	}
	// touch last used (best effort, separate lock)
	go func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.mu.Lock()
		_, _ = s.db.ExecContext(ctx2, `UPDATE access_keys SET last_used_at = ? WHERE id = ?`, fmtTime(nowUTC()), id)
		s.mu.Unlock()
	}()
	return true, nil
}

func (s *Store) validateAccessKeySlow(ctx context.Context, plain string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT id, enabled, key_value FROM access_keys WHERE enabled = 1`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var en int
		var stored string
		if err := rows.Scan(&id, &en, &stored); err != nil {
			return false, err
		}
		opened, err := OpenKey(stored)
		if err != nil {
			continue
		}
		if secureEqual(opened, plain) {
			return true, nil
		}
	}
	return false, rows.Err()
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
	MetaAdminToken     = "admin_token"
	MetaBootstrapDone  = "bootstrap_done"
	MetaCredentialsNote = "credentials_file"
)
