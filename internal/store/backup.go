package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
)

// BackupVersion is the config-bundle format version. Import rejects any other
// value instead of guessing at unknown shapes.
const BackupVersion = 1

// BackupManifest describes a config bundle. RequiredFiles reminds the operator
// that a copy of the SQLite file alone is not a complete backup: enc:v2 records
// need the at-rest secret and KDF salt beside the DB. The JSON bundle itself
// carries decrypted secrets, so it restores without them.
type BackupManifest struct {
	Version       int       `json:"version"`
	ExportedAt    time.Time `json:"exported_at"`
	RequiredFiles []string  `json:"required_files,omitempty"`
	Note          string    `json:"note,omitempty"`
}

// BackupEndpoint is one upstream endpoint; base_url is the natural key.
type BackupEndpoint struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Enabled bool   `json:"enabled"`
}

// BackupAPIKey is one upstream pool key (plaintext; the key itself is the
// natural key). Runtime state (status, counters, cooldowns) is not exported.
type BackupAPIKey struct {
	Key             string `json:"key"`
	Label           string `json:"label,omitempty"`
	EndpointBaseURL string `json:"endpoint_base_url"`
	Priority        int    `json:"priority"`
	Enabled         bool   `json:"enabled"`
	MaxInflight     int    `json:"max_inflight,omitempty"`
}

// BackupModelMap is one rewrite rule; (client_model, endpoint_base_url) is the
// natural key. Empty EndpointBaseURL means the global scope (endpoint_id 0).
type BackupModelMap struct {
	ClientModel     string `json:"client_model"`
	TargetModel     string `json:"target_model"`
	EndpointBaseURL string `json:"endpoint_base_url,omitempty"`
	Enabled         bool   `json:"enabled"`
	Note            string `json:"note,omitempty"`
}

// BackupAccessKey is one client access key (plaintext secret as natural key).
// tokens_used and last_used_at are runtime state and stay out of the bundle.
type BackupAccessKey struct {
	Key             string     `json:"key"`
	Label           string     `json:"label,omitempty"`
	Enabled         bool       `json:"enabled"`
	RateLimitPerMin int        `json:"rate_limit_per_min,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	TokenQuota      int64      `json:"token_quota,omitempty"`
	AllowedModels   string     `json:"allowed_models,omitempty"`
}

// BackupExport is the full config bundle. Settings is the persisted runtimecfg
// snapshot, filled by the admin layer (store cannot import runtimecfg).
type BackupExport struct {
	Manifest   BackupManifest    `json:"manifest"`
	Endpoints  []BackupEndpoint  `json:"endpoints"`
	APIKeys    []BackupAPIKey    `json:"api_keys"`
	ModelMaps  []BackupModelMap  `json:"model_maps"`
	AccessKeys []BackupAccessKey `json:"access_keys"`
	Settings   map[string]string `json:"settings,omitempty"`
}

// BackupCounts is the per-entity merge outcome of an import.
type BackupCounts struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Invalid int `json:"invalid,omitempty"`
}

// BackupVersionError marks a bundle whose version this build cannot read
// (maps to HTTP 400 rather than a generic 500).
type BackupVersionError struct{ Got int }

func (e *BackupVersionError) Error() string {
	return fmt.Sprintf("unsupported backup version %d (this build reads version %d)", e.Got, BackupVersion)
}

// BackupImportResult summarizes an ImportBackup run (settings are applied and
// reported by the admin layer).
type BackupImportResult struct {
	Endpoints  BackupCounts `json:"endpoints"`
	APIKeys    BackupCounts `json:"api_keys"`
	ModelMaps  BackupCounts `json:"model_maps"`
	AccessKeys BackupCounts `json:"access_keys"`
	Errors     []string     `json:"errors,omitempty"`
}

func (r *BackupImportResult) addError(msg string) {
	if len(r.Errors) < 20 {
		r.Errors = append(r.Errors, msg)
	}
}

// ExportBackup collects endpoints, pool keys, model maps, and access keys into
// one bundle. Secrets are exported in plaintext (same disclosure level as
// ExportKeys); callers must audit and mark the response no-store.
func (s *Store) ExportBackup(ctx context.Context) (*BackupExport, error) {
	out := &BackupExport{Manifest: BackupManifest{Version: BackupVersion, ExportedAt: nowUTC()}}
	if s.EncryptionEnabled() {
		out.Manifest.RequiredFiles = []string{KeyEncryptionSecretFile, KeyEncryptionSaltFile}
		out.Manifest.Note = "This bundle contains decrypted secrets and restores on its own. A copy of the SQLite database file, however, is NOT complete without the required_files next to it: enc:v2 records are unrecoverable if either is lost."
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `SELECT name, base_url, enabled FROM endpoints ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e BackupEndpoint
		var en int
		if err := rows.Scan(&e.Name, &e.BaseURL, &en); err != nil {
			_ = rows.Close()
			return nil, err
		}
		e.Enabled = en == 1
		out.Endpoints = append(out.Endpoints, e)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
SELECT k.key_value, k.label, COALESCE(e.base_url,''), k.priority, k.enabled, COALESCE(k.max_inflight,0)
FROM api_keys k
LEFT JOIN endpoints e ON e.id = k.endpoint_id
ORDER BY k.id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k BackupAPIKey
		var stored string
		var en int
		if err := rows.Scan(&stored, &k.Label, &k.EndpointBaseURL, &k.Priority, &en, &k.MaxInflight); err != nil {
			_ = rows.Close()
			return nil, err
		}
		plain, err := s.openKey(stored)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		k.Key = plain
		k.Enabled = en == 1
		out.APIKeys = append(out.APIKeys, k)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
SELECT m.client_model, m.target_model, COALESCE(e.base_url,''), m.enabled, m.note
FROM model_maps m
LEFT JOIN endpoints e ON e.id = m.endpoint_id AND m.endpoint_id > 0
ORDER BY m.id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m BackupModelMap
		var en int
		if err := rows.Scan(&m.ClientModel, &m.TargetModel, &m.EndpointBaseURL, &en, &m.Note); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.Enabled = en == 1
		out.ModelMaps = append(out.ModelMaps, m)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
SELECT key_value, label, enabled, COALESCE(rate_limit_per_min,0), expires_at,
       COALESCE(token_quota,0), COALESCE(allowed_models,'')
FROM access_keys ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var a BackupAccessKey
		var stored string
		var en int
		var expires sql.NullString
		if err := rows.Scan(&stored, &a.Label, &en, &a.RateLimitPerMin, &expires, &a.TokenQuota, &a.AllowedModels); err != nil {
			_ = rows.Close()
			return nil, err
		}
		plain, err := s.openKey(stored)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		a.Key = plain
		a.Enabled = en == 1
		a.ExpiresAt = parseTimePtr(expires)
		out.AccessKeys = append(out.AccessKeys, a)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return out, nil
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	_ = rows.Close()
	return err
}

// ImportBackup merges a config bundle: upsert by natural key (endpoint
// base_url, key/access-key secret, model-map client_model+endpoint), counting
// created/updated/skipped per entity. Runtime state (key status, counters,
// tokens_used) is never touched. The whole import runs in one transaction;
// per-item validation failures are counted, SQL failures roll everything back.
func (s *Store) ImportBackup(ctx context.Context, pkg *BackupExport) (*BackupImportResult, error) {
	if pkg == nil {
		return nil, fmt.Errorf("empty backup bundle")
	}
	if pkg.Manifest.Version != BackupVersion {
		return nil, &BackupVersionError{Got: pkg.Manifest.Version}
	}
	res := &BackupImportResult{}

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ts := fmtTime(nowUTC())

	endpointID := func(baseURL string) (int64, bool, error) {
		norm, nerr := NormalizeBaseURL(baseURL)
		if nerr != nil {
			return 0, false, nil
		}
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM endpoints WHERE base_url = ? LIMIT 1`, norm).Scan(&id)
		if err == sql.ErrNoRows {
			return 0, false, nil
		}
		return id, err == nil, err
	}

	for _, e := range pkg.Endpoints {
		base, err := NormalizeBaseURL(e.BaseURL)
		if err != nil {
			res.Endpoints.Invalid++
			res.addError("endpoint: " + err.Error())
			continue
		}
		name := strings.TrimSpace(e.Name)
		if name == "" {
			name = base
		}
		var id int64
		var curName string
		var curEnabled int
		err = tx.QueryRowContext(ctx, `SELECT id, name, enabled FROM endpoints WHERE base_url = ?`, base).
			Scan(&id, &curName, &curEnabled)
		switch {
		case err == sql.ErrNoRows:
			// New endpoints pass the same SSRF gate as CreateEndpoint.
			if _, verr := ValidateEndpointURL(ctx, base, s.allowPrivateEndpoints()); verr != nil {
				res.Endpoints.Invalid++
				res.addError("endpoint " + base + ": " + verr.Error())
				continue
			}
			en := 0
			if e.Enabled {
				en = 1
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO endpoints (name, base_url, is_system, enabled, created_at, updated_at)
VALUES (?, ?, 0, ?, ?, ?)`, name, base, en, ts, ts); err != nil {
				return nil, err
			}
			res.Endpoints.Created++
		case err != nil:
			return nil, err
		default:
			wantEnabled := 0
			if e.Enabled {
				wantEnabled = 1
			}
			if curName == name && curEnabled == wantEnabled {
				res.Endpoints.Skipped++
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE endpoints SET name = ?, enabled = ?, updated_at = ? WHERE id = ?`,
				name, wantEnabled, ts, id); err != nil {
				return nil, err
			}
			res.Endpoints.Updated++
		}
	}

	for _, k := range pkg.APIKeys {
		plain := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(k.Key), "Bearer "))
		if len(plain) < 8 {
			res.APIKeys.Invalid++
			res.addError("key too short: " + KeyPrefix(plain))
			continue
		}
		epID, ok, err := endpointID(k.EndpointBaseURL)
		if err != nil {
			return nil, err
		}
		if !ok {
			res.APIKeys.Invalid++
			res.addError("key " + KeyPrefix(plain) + ": endpoint not found: " + k.EndpointBaseURL)
			continue
		}
		prio := k.Priority
		if prio < 0 {
			prio = 0
		}
		if prio > 1000 {
			prio = 1000
		}
		maxInflight := k.MaxInflight
		if maxInflight < 0 {
			maxInflight = 0
		}
		if maxInflight > 10_000 {
			maxInflight = 10_000
		}
		wantEnabled := 0
		if k.Enabled {
			wantEnabled = 1
		}
		hash := HashKey(plain)
		var id int64
		var curLabel string
		var curEp int64
		var curPrio, curEnabled, curInflight int
		err = tx.QueryRowContext(ctx, `
SELECT id, label, endpoint_id, priority, enabled, COALESCE(max_inflight,0)
FROM api_keys WHERE key_hash = ? LIMIT 1`, hash).
			Scan(&id, &curLabel, &curEp, &curPrio, &curEnabled, &curInflight)
		switch {
		case err == sql.ErrNoRows:
			stored, serr := s.sealKey(plain)
			if serr != nil {
				res.APIKeys.Invalid++
				res.addError("encrypt: " + serr.Error())
				continue
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO api_keys (key_value, key_hash, key_prefix, label, endpoint_id, priority, enabled, max_inflight, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'unknown', ?, ?)`,
				stored, hash, KeyPrefix(plain), strings.TrimSpace(k.Label), epID, prio, wantEnabled, maxInflight, ts, ts); err != nil {
				return nil, err
			}
			res.APIKeys.Created++
		case err != nil:
			return nil, err
		default:
			if curLabel == strings.TrimSpace(k.Label) && curEp == epID && curPrio == prio &&
				curEnabled == wantEnabled && curInflight == maxInflight {
				res.APIKeys.Skipped++
				continue
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE api_keys SET label = ?, endpoint_id = ?, priority = ?, enabled = ?, max_inflight = ?, updated_at = ?
WHERE id = ?`, strings.TrimSpace(k.Label), epID, prio, wantEnabled, maxInflight, ts, id); err != nil {
				return nil, err
			}
			res.APIKeys.Updated++
		}
	}

	for _, m := range pkg.ModelMaps {
		cm := strings.TrimSpace(m.ClientModel)
		tm := strings.TrimSpace(m.TargetModel)
		note := strings.TrimSpace(m.Note)
		if cm == "" || tm == "" {
			res.ModelMaps.Invalid++
			res.addError("model map: client_model and target_model required")
			continue
		}
		var epID int64
		if base := strings.TrimSpace(m.EndpointBaseURL); base != "" {
			id, ok, err := endpointID(base)
			if err != nil {
				return nil, err
			}
			if !ok {
				res.ModelMaps.Invalid++
				res.addError("model map " + cm + ": endpoint not found: " + base)
				continue
			}
			epID = id
		}
		wantEnabled := 0
		if m.Enabled {
			wantEnabled = 1
		}
		var id int64
		var curTarget, curNote string
		var curEnabled int
		err := tx.QueryRowContext(ctx, `
SELECT id, target_model, enabled, note FROM model_maps
WHERE client_model = ? AND endpoint_id = ? LIMIT 1`, cm, epID).
			Scan(&id, &curTarget, &curEnabled, &curNote)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.ExecContext(ctx, `
INSERT INTO model_maps (client_model, target_model, endpoint_id, enabled, note, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, cm, tm, epID, wantEnabled, note, ts, ts); err != nil {
				return nil, err
			}
			res.ModelMaps.Created++
		case err != nil:
			return nil, err
		default:
			if curTarget == tm && curEnabled == wantEnabled && curNote == note {
				res.ModelMaps.Skipped++
				continue
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE model_maps SET target_model = ?, enabled = ?, note = ?, updated_at = ? WHERE id = ?`,
				tm, wantEnabled, note, ts, id); err != nil {
				return nil, err
			}
			res.ModelMaps.Updated++
		}
	}

	for _, a := range pkg.AccessKeys {
		plain := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(a.Key), "Bearer "))
		if len(plain) < 12 {
			res.AccessKeys.Invalid++
			res.addError("access key too short: " + KeyPrefix(plain))
			continue
		}
		quota := a.TokenQuota
		if quota < 0 {
			quota = 0
		}
		rpm := a.RateLimitPerMin
		if rpm < 0 {
			rpm = 0
		}
		if rpm > 1_000_000 {
			rpm = 1_000_000
		}
		allowed := NormalizeAllowedModels(a.AllowedModels)
		label := strings.TrimSpace(a.Label)
		wantEnabled := 0
		if a.Enabled {
			wantEnabled = 1
		}
		var wantExpires any
		// Zero time.Time is non-nil but means "no expiry" in JSON (and would
		// permanently fail auth as already-expired). Only future/past non-zero
		// instants are written; zero clears the column.
		if a.ExpiresAt != nil && !a.ExpiresAt.IsZero() {
			wantExpires = fmtTime(*a.ExpiresAt)
		}
		hash := HashKey(plain)
		var id int64
		var curLabel, curAllowed string
		var curEnabled, curRPM int
		var curQuota int64
		var curExpires sql.NullString
		err := tx.QueryRowContext(ctx, `
SELECT id, label, enabled, COALESCE(rate_limit_per_min,0), expires_at,
       COALESCE(token_quota,0), COALESCE(allowed_models,'')
FROM access_keys WHERE key_hash = ? LIMIT 1`, hash).
			Scan(&id, &curLabel, &curEnabled, &curRPM, &curExpires, &curQuota, &curAllowed)
		switch {
		case err == sql.ErrNoRows:
			stored, serr := s.sealKey(plain)
			if serr != nil {
				res.AccessKeys.Invalid++
				res.addError("encrypt: " + serr.Error())
				continue
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO access_keys (key_value, key_hash, key_prefix, label, enabled, rate_limit_per_min, expires_at, token_quota, allowed_models, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				stored, hash, KeyPrefix(plain), label, wantEnabled, rpm, wantExpires, quota, allowed, ts); err != nil {
				return nil, err
			}
			res.AccessKeys.Created++
		case err != nil:
			return nil, err
		default:
			sameExpiry := timesEqual(parseTimePtr(curExpires), a.ExpiresAt)
			if curLabel == label && curEnabled == wantEnabled && curRPM == rpm &&
				curQuota == quota && curAllowed == allowed && sameExpiry {
				res.AccessKeys.Skipped++
				continue
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE access_keys SET label = ?, enabled = ?, rate_limit_per_min = ?, expires_at = ?, token_quota = ?, allowed_models = ?
WHERE id = ?`, label, wantEnabled, rpm, wantExpires, quota, allowed, id); err != nil {
				return nil, err
			}
			res.AccessKeys.Updated++
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateCandidateCache()
	_ = s.refreshAccessKeyHashGap(ctx)
	return res, nil
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// VacuumInto writes a consistent point-in-time copy of the database to dstPath
// via SQLite's VACUUM INTO: a compact single-file snapshot with no WAL
// sidecars, safe against concurrent writers. VACUUM INTO refuses to overwrite,
// so a pre-existing file at dstPath (e.g. left by a crashed earlier backup) is
// removed first — callers must pass a path they own exclusively.
func (s *Store) VacuumInto(ctx context.Context, dstPath string) error {
	if strings.TrimSpace(dstPath) == "" {
		return fmt.Errorf("empty backup destination")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := os.Stat(dstPath); err == nil {
		if err := os.Remove(dstPath); err != nil {
			return fmt.Errorf("remove stale backup target: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat backup target: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dstPath); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}
	// The copy holds the same secrets (sealed or plaintext) as the live DB.
	restrictFileMode(dstPath, 0o600)
	return nil
}
