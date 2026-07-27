package store

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// sealV1 reproduces the pre-enc:v2 write path byte for byte: AES-256 key =
// unsalted SHA-256(secret), AES-GCM with the nonce prepended, "enc:v1:" tag.
// Literals (not the package consts) on purpose — this pins the on-disk format
// of every database written before enc:v2 existed.
func sealV1(t *testing.T, secret, plain string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatal(err)
	}
	return "enc:v1:" + base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

func testSalt(t *testing.T, b byte) []byte {
	t.Helper()
	return bytes.Repeat([]byte{b}, encSaltLen)
}

// A v1 record must open even when no salt is available at all (v2 disabled),
// and sealing in that state must fail loudly instead of writing enc:v1.
func TestOpenV1WithoutSalt(t *testing.T) {
	const secret = "legacy-secret-from-v0.5.0"
	plain := "nvapi-legacy-abcdefghijklmnopqrstuvwxyz"
	rec := sealV1(t, secret, plain)

	var cs cryptoState
	if err := cs.configure(secret, nil); err != nil {
		t.Fatal(err)
	}
	got, err := cs.open(rec)
	if err != nil || got != plain {
		t.Fatalf("v1 open got=%q err=%v", got, err)
	}
	if _, err := cs.seal(plain); err == nil {
		t.Fatal("seal must fail without a salt rather than downgrade to enc:v1")
	} else if !strings.Contains(err.Error(), KeyEncryptionSaltFile) {
		t.Fatalf("seal error should name the salt file: %v", err)
	}
}

// The regression that protects existing deployments: enc:v1 records written by
// the old code path still open once enc:v2 is active.
func TestOpenV1RecordAfterV2Upgrade(t *testing.T) {
	const secret = "legacy-secret-from-v0.5.0"
	plain := "nvapi-legacy-abcdefghijklmnopqrstuvwxyz"
	rec := sealV1(t, secret, plain)

	var cs cryptoState
	if err := cs.configure(secret, testSalt(t, 0x11)); err != nil {
		t.Fatal(err)
	}
	got, err := cs.open(rec)
	if err != nil || got != plain {
		t.Fatalf("v1 record must still open under enc:v2 config: got=%q err=%v", got, err)
	}
	// New writes move to v2 while the v1 row stays readable.
	sealed, err := cs.seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "enc:v2:") {
		t.Fatalf("new writes must be enc:v2, got %q", sealed[:min(12, len(sealed))])
	}
}

func TestSealOpenV2RoundTripAndRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	const secret = "roundtrip-secret-long-enough-value"
	plain := "nvapi-abcdefghijklmnopqrstuvwxyz012345"

	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	if !st.EncryptionEnabled() {
		t.Fatal("expected encryption on")
	}

	sealed, err := st.sealKey(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, "enc:v2:") {
		t.Fatalf("stored value must carry the enc:v2 prefix, got %q", sealed[:min(12, len(sealed))])
	}
	got, err := st.openKey(sealed)
	if err != nil || got != plain {
		t.Fatalf("round trip got=%q err=%v", got, err)
	}
	// Plaintext passthrough for unprefixed values.
	if got, err := st.openKey(plain); err != nil || got != plain {
		t.Fatalf("plain passthrough got=%q err=%v", got, err)
	}
	// Random nonce per seal.
	again, err := st.sealKey(plain)
	if err != nil {
		t.Fatal(err)
	}
	if again == sealed {
		t.Fatal("two seals of the same plaintext must differ (nonce reuse)")
	}
	// A legacy record in the same store still opens.
	if got, err := st.openKey(sealV1(t, secret, plain)); err != nil || got != plain {
		t.Fatalf("v1 record in v2 store got=%q err=%v", got, err)
	}

	saltBefore, err := os.ReadFile(KeyEncryptionSaltPath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulated restart: same secret, salt reloaded from disk.
	st2, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	saltAfter, err := os.ReadFile(KeyEncryptionSaltPath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saltBefore, saltAfter) {
		t.Fatalf("salt must persist across restart: %q -> %q", saltBefore, saltAfter)
	}
	if got, err := st2.openKey(sealed); err != nil || got != plain {
		t.Fatalf("after restart got=%q err=%v", got, err)
	}
}

func TestDistinctSaltsAreIncompatible(t *testing.T) {
	const secret = "same-secret-different-salts-xxxx"
	plain := "nvapi-abcdefghijklmnopqrstuvwxyz012345"

	var a, b cryptoState
	if err := a.configure(secret, testSalt(t, 0xAA)); err != nil {
		t.Fatal(err)
	}
	if err := b.configure(secret, testSalt(t, 0xBB)); err != nil {
		t.Fatal(err)
	}

	sealedA, err := a.seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	sealedB, err := b.seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if sealedA == sealedB {
		t.Fatal("different salts must produce different ciphertexts")
	}
	if _, err := b.open(sealedA); err == nil {
		t.Fatal("store B must not open store A's enc:v2 record")
	}
	if _, err := a.open(sealedB); err == nil {
		t.Fatal("store A must not open store B's enc:v2 record")
	}
	// The v1 derivation ignores the salt, so legacy records stay portable.
	rec := sealV1(t, secret, plain)
	for name, cs := range map[string]*cryptoState{"a": &a, "b": &b} {
		if got, err := cs.open(rec); err != nil || got != plain {
			t.Fatalf("%s: v1 record must open regardless of salt: got=%q err=%v", name, got, err)
		}
	}
}

func TestKeyEncryptionSaltFileHardening(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")

	salt, generated, err := loadOrCreateKeyEncryptionSalt(dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if !generated || len(salt) != encSaltLen {
		t.Fatalf("generated=%v len=%d", generated, len(salt))
	}
	path := KeyEncryptionSaltPath(dbPath)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("salt file mode %04o", fi.Mode().Perm())
	}
	if di, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	} else if di.Mode().Perm() != 0o700 {
		t.Fatalf("data dir mode %04o", di.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(salt) != strings.TrimSpace(string(raw)) {
		t.Fatalf("salt file content %q does not match returned salt", raw)
	}

	// Reload returns the same bytes and does not regenerate.
	again, generated, err := loadOrCreateKeyEncryptionSalt(dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if generated || !bytes.Equal(salt, again) {
		t.Fatalf("reload generated=%v equal=%v", generated, bytes.Equal(salt, again))
	}

	// KEY_ENCRYPTION_SALT=<hex> lines are accepted like the secret file.
	if err := os.WriteFile(path, []byte("KEY_ENCRYPTION_SALT="+hex.EncodeToString(salt)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if again, _, err = loadOrCreateKeyEncryptionSalt(dbPath, nil); err != nil || !bytes.Equal(salt, again) {
		t.Fatalf("env-style line: equal=%v err=%v", bytes.Equal(salt, again), err)
	}

	// A corrupt salt is fatal, never silently replaced.
	if err := os.WriteFile(path, []byte("not-hex\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadOrCreateKeyEncryptionSalt(dbPath, nil); err == nil {
		t.Fatal("corrupt salt must be fatal")
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(salt[:4])+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadOrCreateKeyEncryptionSalt(dbPath, nil); err == nil {
		t.Fatal("short salt must be fatal")
	}
	if _, err := BootstrapKeyEncryption(dbPath, "env-secret-long-enough-value-xx", nil); err == nil {
		t.Fatal("bootstrap must fail on a corrupt salt")
	}
}

// TestKeyEncryptionSaltConcurrentCreate races fresh-dir bootstraps: every
// caller must end up with the single salt that won the O_EXCL create. Before
// O_EXCL, each racer truncated the file with its own salt and the losers'
// enc:v2 records became permanently undecryptable.
func TestKeyEncryptionSaltConcurrentCreate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const n = 16
	salts := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			salts[i], _, errs[i] = loadOrCreateKeyEncryptionSalt(dbPath, slog.New(slog.DiscardHandler))
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("racer %d: %v", i, errs[i])
		}
		if !bytes.Equal(salts[i], salts[0]) {
			t.Fatalf("racer %d got salt %x, racer 0 got %x — concurrent bootstrap split the salt", i, salts[i], salts[0])
		}
	}
	raw, err := os.ReadFile(KeyEncryptionSaltPath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != hex.EncodeToString(salts[0]) {
		t.Fatalf("salt file %q does not match the salt every racer returned", raw)
	}
}

// TestKeyEncryptionSaltEmptyFileIsFatal: creation is O_EXCL-then-write, so an
// existing empty file can only be a crashed write. Regenerating over it would
// silently orphan every enc:v2 record — it must fail like any corrupt salt.
func TestKeyEncryptionSaltEmptyFileIsFatal(t *testing.T) {
	cases := map[string]string{
		"empty":        "",
		"whitespace":   " \n\t\n",
		"bare env key": "KEY_ENCRYPTION_SALT=\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "t.db")
			path := KeyEncryptionSaltPath(dbPath)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := loadOrCreateKeyEncryptionSalt(dbPath, slog.New(slog.DiscardHandler)); err == nil {
				t.Fatal("empty salt file must be fatal, not silently regenerated")
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != content {
				t.Fatalf("salt file was rewritten to %q (err=%v); a corrupt salt must be left for recovery", b, err)
			}
		})
	}
}

// TestKeyEncryptionSecretEmptyFileIsFatal mirrors salt: empty secret must not
// regenerate (that would orphan every sealed row after a crashed write).
func TestKeyEncryptionSecretEmptyFileIsFatal(t *testing.T) {
	cases := map[string]string{
		"empty":        "",
		"whitespace":   " \n\t\n",
		"bare env key": "KEY_ENCRYPTION_SECRET=\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "t.db")
			path := KeyEncryptionSecretPath(dbPath)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := BootstrapKeyEncryption(dbPath, "", slog.New(slog.DiscardHandler)); err == nil {
				t.Fatal("empty secret file must be fatal, not silently regenerated")
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != content {
				t.Fatalf("secret file was rewritten to %q (err=%v)", b, err)
			}
		})
	}
}

// TestKeyEncryptionSecretConcurrentCreate: O_EXCL first-boot must converge on
// one secret (same race class as salt).
func TestKeyEncryptionSecretConcurrentCreate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	const n = 16
	secrets := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			b, err := BootstrapKeyEncryption(dbPath, "", slog.New(slog.DiscardHandler))
			secrets[i], errs[i] = b.Secret, err
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("racer %d: %v", i, errs[i])
		}
		if secrets[i] == "" || secrets[i] != secrets[0] {
			t.Fatalf("racer %d secret mismatch (empty=%v)", i, secrets[i] == "")
		}
	}
}

// TestMissingSaltWithSealedDBIsFatal: restore footgun — DB present, salt gone.
func TestMissingSaltWithSealedDBIsFatal(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	secret := "restore-footgun-secret-long-enough"
	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ImportKeys(context.Background(), ImportOpts{
		Keys: []string{"nvapi-restore-test-aaaaaaaaaaaaaaaa"}, Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	saltPath := KeyEncryptionSaltPath(dbPath)
	if err := os.Remove(saltPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadOrCreateKeyEncryptionSalt(dbPath, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("missing salt beside sealed DB must be fatal")
	}
	if _, err := os.Stat(saltPath); !os.IsNotExist(err) {
		t.Fatalf("salt must not be regenerated: %v", err)
	}
}

// TestMissingSecretWithSealedDBIsFatal: restore footgun — DB present, secret gone.
func TestMissingSecretWithSealedDBIsFatal(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	secret := "restore-footgun-secret-long-enough-2"
	st, err := OpenWithOptions(dbPath, OpenOptions{KeyEncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ImportKeys(context.Background(), ImportOpts{
		Keys: []string{"nvapi-restore-test-bbbbbbbbbbbbbbbb"}, Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	secPath := KeyEncryptionSecretPath(dbPath)
	if err := os.Remove(secPath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	// OpenWithOptions still has secret in memory via options; bootstrap path is what operators hit.
	if _, err := BootstrapKeyEncryption(dbPath, "", slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("missing secret beside sealed DB must be fatal")
	}
	if _, err := os.Stat(secPath); !os.IsNotExist(err) {
		t.Fatalf("secret must not be regenerated: %v", err)
	}
}

func TestWeakKeyEncryptionSecretWarning(t *testing.T) {
	cases := []struct {
		secret string
		weak   bool
	}{
		{"", false},
		{"tiny-passphrase", true},
		{strings.Repeat("a", weakSecretLen-1), true},
		{strings.Repeat("a", weakSecretLen), false},
		{strings.Repeat("a", weakSecretLen+1), false},
		{"  " + strings.Repeat("a", weakSecretLen-1) + "  ", true}, // length is measured trimmed
	}
	for _, tc := range cases {
		if got := WeakKeyEncryptionSecret(tc.secret); got != tc.weak {
			t.Errorf("WeakKeyEncryptionSecret(len %d) = %v, want %v", len(tc.secret), got, tc.weak)
		}
		var buf strings.Builder
		warnIfWeakEncryptionSecret(slog.New(slog.NewTextHandler(&buf, nil)), "test", tc.secret)
		if warned := strings.Contains(buf.String(), "KEY_ENCRYPTION_SECRET"); warned != tc.weak {
			t.Errorf("warn for len %d = %v, want %v (%q)", len(tc.secret), warned, tc.weak, buf.String())
		}
		if tc.weak && strings.Contains(buf.String(), strings.TrimSpace(tc.secret)) {
			t.Error("warning must not log the secret itself")
		}
	}
}
