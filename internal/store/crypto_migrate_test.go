package store

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

// rawStored reads a stored column directly, bypassing decryption, so tests can
// assert the exact on-disk bytes.
func rawStored(t *testing.T, st *Store, query string, args ...any) string {
	t.Helper()
	var v string
	if err := st.db.QueryRow(query, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// insertAPIKeyRaw fabricates an api_keys row with an arbitrary stored key_value
// (v1/v2/plaintext). hashOf keeps key_hash unique and non-empty so the migrate
// hash backfill never touches the row.
func insertAPIKeyRaw(t *testing.T, st *Store, stored, hashOf string) int64 {
	t.Helper()
	ts := fmtTime(nowUTC())
	res, err := st.db.Exec(`
INSERT INTO api_keys (key_value, key_hash, key_prefix, endpoint_id, created_at, updated_at)
VALUES (?, ?, ?, 1, ?, ?)`, stored, HashKey(hashOf), KeyPrefix(hashOf), ts, ts)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func insertAccessKeyRaw(t *testing.T, st *Store, stored, hashOf string) int64 {
	t.Helper()
	res, err := st.db.Exec(`
INSERT INTO access_keys (key_value, key_hash, key_prefix, created_at)
VALUES (?, ?, ?, ?)`, stored, HashKey(hashOf), KeyPrefix(hashOf), fmtTime(nowUTC()))
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestMigrateLegacyEncRecordsAtStartup seeds enc:v1 rows on all three surfaces
// (api_keys, access_keys, admin-token meta), reopens the store, and asserts
// every one became enc:v2 and still decrypts to the original plaintext. A third
// startup must rewrite nothing (a re-seal would change the nonce) and log nothing.
func TestMigrateLegacyEncRecordsAtStartup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const secret = "startup-migration-secret-long-enough"
	ctx := context.Background()

	const (
		apiPlain    = "nvapi-legacy-api-key-abcdefghijklmnop"
		accessPlain = "sk-gw-legacy-access-key-abcdefghijklm"
		adminPlain  = "sk-admin-legacy-token-abcdefghijklmno"
	)

	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	apiID := insertAPIKeyRaw(t, st, sealV1(t, secret, apiPlain), apiPlain)
	accessID := insertAccessKeyRaw(t, st, sealV1(t, secret, accessPlain), accessPlain)
	if err := st.SetMeta(ctx, MetaAdminToken, sealV1(t, secret, adminPlain)); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name  string
		query string
		arg   any
		plain string
	}{
		{"api_keys", `SELECT key_value FROM api_keys WHERE id = ?`, apiID, apiPlain},
		{"access_keys", `SELECT key_value FROM access_keys WHERE id = ?`, accessID, accessPlain},
		{"meta", `SELECT value FROM meta WHERE key = ?`, MetaAdminToken, adminPlain},
	}
	migrated := make([]string, len(checks))
	for i, c := range checks {
		stored := rawStored(t, st2, c.query, c.arg)
		if !strings.HasPrefix(stored, encPrefixV2) {
			t.Fatalf("%s: stored value not re-sealed to enc:v2: %q", c.name, stored[:min(12, len(stored))])
		}
		if got, err := st2.openKey(stored); err != nil || got != c.plain {
			t.Fatalf("%s: migrated record got=%q err=%v", c.name, got, err)
		}
		migrated[i] = stored
	}
	// The admin token round-trips through the public path too.
	if tok, err := AdminTokenFromStore(ctx, st2); err != nil || tok != adminPlain {
		t.Fatalf("AdminTokenFromStore got=%q err=%v", tok, err)
	}
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}

	// Idempotent: a third startup finds zero enc:v1 rows and rewrites nothing.
	st3, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	defer st3.Close()
	for i, c := range checks {
		if got := rawStored(t, st3, c.query, c.arg); got != migrated[i] {
			t.Fatalf("%s: second startup rewrote the record: %q -> %q", c.name, migrated[i], got)
		}
	}
	// And it logs nothing when there is nothing to do.
	var buf strings.Builder
	if err := st3.migrateLegacyEncRecords(ctx, slog.New(slog.NewTextHandler(&buf, nil))); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("no-op migration must not log, got %q", buf.String())
	}
}

// TestMigrateLegacyEncSkipsUndecryptableRow: a v1 row that cannot be decrypted
// (sealed under a different secret) must not brick startup or block the rest of
// the migration; it stays byte-identical for offline recovery.
func TestMigrateLegacyEncSkipsUndecryptableRow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const secret = "skip-undecryptable-secret-long-enough"
	const goodPlain = "nvapi-good-legacy-key-abcdefghijklmno"

	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	badStored := sealV1(t, "an-entirely-different-secret-value", "nvapi-unreachable-plaintext")
	goodID := insertAPIKeyRaw(t, st, sealV1(t, secret, goodPlain), goodPlain)
	badID := insertAPIKeyRaw(t, st, badStored, "hash-placeholder-for-bad-row")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatalf("an undecryptable row must not fail startup: %v", err)
	}
	defer st2.Close()

	good := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, goodID)
	if !strings.HasPrefix(good, encPrefixV2) {
		t.Fatalf("good row must still migrate: %q", good[:min(12, len(good))])
	}
	if got, err := st2.openKey(good); err != nil || got != goodPlain {
		t.Fatalf("good row got=%q err=%v", got, err)
	}
	if bad := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, badID); bad != badStored {
		t.Fatalf("undecryptable row must be left as-is: %q -> %q", badStored, bad)
	}
}

// TestMigrateLegacyEncLeavesOtherRowsUntouched: plaintext and already-enc:v2
// values must survive a migration run byte for byte.
func TestMigrateLegacyEncLeavesOtherRowsUntouched(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const secret = "untouched-rows-secret-long-enough-xx"

	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	const plainStored = "nvapi-plaintext-row-abcdefghijklmnop"
	v2Stored, err := st.sealKey("nvapi-already-v2-row-abcdefghijklmno")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		stored string
	}{
		{"plaintext", plainStored},
		{"enc:v2", v2Stored},
	}
	ids := make([]int64, len(cases))
	for i, c := range cases {
		ids[i] = insertAPIKeyRaw(t, st, c.stored, c.name+"-hash-seed")
	}
	// One real v1 row so the migration actually commits a transaction.
	v1ID := insertAPIKeyRaw(t, st, sealV1(t, secret, "nvapi-v1-neighbor-abcdefghijklmnopq"), "v1-neighbor")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	for i, c := range cases {
		if got := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, ids[i]); got != c.stored {
			t.Fatalf("%s row must be untouched: %q -> %q", c.name, c.stored, got)
		}
	}
	if got := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, v1ID); !strings.HasPrefix(got, encPrefixV2) {
		t.Fatalf("v1 neighbor must migrate: %q", got[:min(12, len(got))])
	}
}

// TestMigrateLegacyEncSkippedWithoutV2 covers both skip conditions: encryption
// off entirely, and a configured secret with no enc:v2 key (no salt).
func TestMigrateLegacyEncSkippedWithoutV2(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const secret = "skip-without-v2-secret-long-enough-x"
	v1Stored := ""

	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	v1Stored = sealV1(t, secret, "nvapi-stays-v1-abcdefghijklmnopqrstu")
	id := insertAPIKeyRaw(t, st, v1Stored, "stays-v1")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Encryption off: open without a secret; the v1 row must survive untouched.
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open without encryption must not fail on v1 rows: %v", err)
	}
	if got := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, id); got != v1Stored {
		t.Fatalf("encryption off: row rewritten %q -> %q", v1Stored, got)
	}

	// v2 unavailable: secret configured but no salt (v1 read-only state).
	if err := st2.crypto.configure(secret, nil); err != nil {
		t.Fatal(err)
	}
	if err := st2.migrateLegacyEncRecords(context.Background(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if got := rawStored(t, st2, `SELECT key_value FROM api_keys WHERE id = ?`, id); got != v1Stored {
		t.Fatalf("v2 unavailable: row rewritten %q -> %q", v1Stored, got)
	}
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}
}
