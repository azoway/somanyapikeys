package store

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestBootstrapAndAccessKeys(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	admin, res, err := BootstrapTokens(ctx, st, dbPath, "", "", EncryptionBootstrap{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if admin == "" || !res.GeneratedAdmin || !res.GeneratedAccess || res.AccessKey == "" {
		t.Fatalf("bootstrap res=%+v admin=%q", res, admin)
	}

	// second boot: no re-gen
	admin2, res2, err := BootstrapTokens(ctx, st, dbPath, "", "", EncryptionBootstrap{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if admin2 != admin || res2.GeneratedAdmin || res2.GeneratedAccess {
		t.Fatalf("second boot regen admin=%q res=%+v", admin2, res2)
	}

	ok, err := st.ValidateAccessKey(ctx, res.AccessKey)
	if err != nil || !ok {
		t.Fatalf("validate %v %v", ok, err)
	}
	ok, err = st.ValidateAccessKey(ctx, "sk-gw-wrong")
	if err != nil || ok {
		t.Fatalf("wrong key should fail")
	}

	// create custom
	ak, err := st.CreateAccessKey(ctx, "team-a", "sk-gw-customcustomcustomcustom")
	if err != nil {
		t.Fatal(err)
	}
	if ak.Key == "" {
		t.Fatal("missing full key on create")
	}
	items, total, err := st.ListAccessKeys(ctx, AccessKeyFilter{})
	if err != nil || total < 2 {
		t.Fatalf("list total=%d err=%v", total, err)
	}
	if items[0].Key != "" {
		t.Fatal("list must not return full key")
	}
	_ = st.SetAccessKeyEnabled(ctx, ak.ID, false)
	ok, _ = st.ValidateAccessKey(ctx, ak.Key)
	if ok {
		t.Fatal("disabled key should fail")
	}

	// reveal full secret by id
	got, err := st.GetAccessKey(ctx, ak.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != ak.Key {
		t.Fatalf("reveal key mismatch got=%q want=%q", got.Key, ak.Key)
	}
	hidden, err := st.GetAccessKey(ctx, ak.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Key != "" {
		t.Fatal("non-reveal must omit full key")
	}
}

// insertLegacyAccessKey plants a pre-hash row (plaintext key_value, empty key_hash).
func insertLegacyAccessKey(t *testing.T, st *Store, plain string) {
	t.Helper()
	if _, err := st.db.Exec(`
INSERT INTO access_keys (key_value, key_hash, key_prefix, label, enabled, rate_limit_per_min, created_at)
VALUES (?, '', ?, 'legacy', 1, 0, ?)`, plain, KeyPrefix(plain), fmtTime(nowUTC())); err != nil {
		t.Fatal(err)
	}
}

func TestAccessKeyHashBackfill(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Fresh store: no hashless rows, slow path gated off.
	if got := st.accessKeyHashGap.Load(); got != 0 {
		t.Fatalf("fresh gap=%d want 0", got)
	}

	plain := "sk-gw-legacy-backfill-000000000000"
	insertLegacyAccessKey(t, st, plain)
	if err := st.refreshAccessKeyHashGap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := st.accessKeyHashGap.Load(); got != 1 {
		t.Fatalf("gap after legacy insert=%d want 1", got)
	}

	// Schema-ensure migration backfills the hash and closes the gap.
	if err := st.EnsureAccessKeysSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	var hash string
	if err := st.db.QueryRow(`SELECT key_hash FROM access_keys WHERE key_value = ?`, plain).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash != HashKey(plain) {
		t.Fatalf("backfilled hash=%q want %q", hash, HashKey(plain))
	}
	if got := st.accessKeyHashGap.Load(); got != 0 {
		t.Fatalf("gap after backfill=%d want 0", got)
	}

	// Backfilled row authenticates via the indexed fast path.
	auth, err := st.AuthenticateAccessKey(context.Background(), plain)
	if err != nil || auth == nil {
		t.Fatalf("auth after backfill: %v %v", auth, err)
	}
}

func TestAccessKeySlowPathHealAndSkip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	plain := "sk-gw-legacy-heal-111111111111"
	insertLegacyAccessKey(t, st, plain)
	if err := st.refreshAccessKeyHashGap(ctx); err != nil {
		t.Fatal(err)
	}

	// Hash miss falls into the slow path, matches, and heals key_hash.
	auth, err := st.AuthenticateAccessKey(ctx, plain)
	if err != nil || auth == nil {
		t.Fatalf("slow-path auth: %v %v", auth, err)
	}
	var hash string
	if err := st.db.QueryRow(`SELECT key_hash FROM access_keys WHERE key_value = ?`, plain).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash != HashKey(plain) {
		t.Fatalf("slow-path heal hash=%q want %q", hash, HashKey(plain))
	}
	if got := st.accessKeyHashGap.Load(); got != 0 {
		t.Fatalf("gap after heal=%d want 0", got)
	}

	// With the gap closed, unknown tokens skip the scan and just miss.
	auth, err = st.authenticateAccessKeySlow(ctx, "sk-gw-unknown-token-2222222222")
	if err != nil || auth != nil {
		t.Fatalf("slow path must skip when gap=0: %v %v", auth, err)
	}
	// Healed key keeps authenticating (fast path now).
	auth, err = st.AuthenticateAccessKey(ctx, plain)
	if err != nil || auth == nil {
		t.Fatalf("fast-path auth after heal: %v %v", auth, err)
	}

	// Hashless disabled rows still count toward the gap so revoke stays fail-closed.
	plain2 := "sk-gw-legacy-heal-333333333333"
	insertLegacyAccessKey(t, st, plain2)
	if err := st.refreshAccessKeyHashGap(ctx); err != nil {
		t.Fatal(err)
	}
	var id2 int64
	if err := st.db.QueryRow(`SELECT id FROM access_keys WHERE key_value = ?`, plain2).Scan(&id2); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyEnabled(ctx, id2, false); err != nil {
		t.Fatal(err)
	}
	if got := st.accessKeyHashGap.Load(); got != 1 {
		t.Fatalf("gap after disabling legacy row=%d want 1 (disabled hashless still scanned)", got)
	}
	auth, err = st.AuthenticateAccessKey(ctx, plain2)
	if !errors.Is(err, ErrAccessKeyRejected) || auth != nil {
		t.Fatalf("disabled hashless key must reject: auth=%v err=%v", auth, err)
	}
}

// captureHandler records log messages for warning assertions.
type captureHandler struct {
	mu   sync.Mutex
	msgs []string
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.msgs = append(h.msgs, r.Message)
	h.mu.Unlock()
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureHandler) contains(sub string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.msgs {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}

func TestBootstrapEnvAdminOverridesRotatedTokenLoudly(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	if _, _, err := BootstrapTokens(ctx, st, dbPath, "", "", EncryptionBootstrap{}, nil); err != nil {
		t.Fatal(err)
	}
	rotated, err := st.RotateAdminToken(ctx)
	if err != nil {
		t.Fatal(err)
	}

	capH := &captureHandler{}
	envTok := "sk-admin-env-override-0000000000"
	admin, _, err := BootstrapTokens(ctx, st, dbPath, envTok, "", EncryptionBootstrap{}, slog.New(capH))
	if err != nil {
		t.Fatal(err)
	}
	if admin != envTok {
		t.Fatalf("env must win: got %q", admin)
	}
	if !capH.contains("overrides a previously rotated admin token") {
		t.Fatalf("expected loud override warning, got %v", capH.msgs)
	}
	// Stored rotation survives so unsetting ADMIN_TOKEN restores it.
	plain, err := AdminTokenFromStore(ctx, st)
	if err != nil || plain != rotated {
		t.Fatalf("stored rotation lost: %q err=%v", plain, err)
	}

	// Matching env value stays quiet.
	capH2 := &captureHandler{}
	if _, _, err := BootstrapTokens(ctx, st, dbPath, rotated, "", EncryptionBootstrap{}, slog.New(capH2)); err != nil {
		t.Fatal(err)
	}
	if capH2.contains("overrides a previously rotated admin token") {
		t.Fatal("no warning expected when env matches stored token")
	}
}

func TestRestrictDataFiles(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	cred := filepath.Join(dir, "credentials.txt")
	if err := os.WriteFile(cred, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dbPath, 0o644)

	RestrictDataFiles(dbPath)

	for _, p := range []string{dbPath, cred} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if m := fi.Mode().Perm(); m != 0o600 {
			t.Fatalf("%s mode=%04o want 0600", filepath.Base(p), m)
		}
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Open sets dir to 0700
	if m := di.Mode().Perm(); m&0o077 != 0 {
		t.Fatalf("dir should not be group/other accessible, mode=%04o", m)
	}
}
