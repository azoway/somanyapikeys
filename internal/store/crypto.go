package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// encPrefixV1 marks records whose AES key is a bare unsalted SHA-256 of the
	// secret. Never written anymore, but decryption support is permanent: every
	// database created before enc:v2 stores key material this way.
	encPrefixV1 = "enc:v1:"
	// encPrefixV2 marks records whose AES key is PBKDF2-HMAC-SHA256 over the
	// secret and the persisted 16-byte salt. This is the only format written.
	encPrefixV2 = "enc:v2:"
)

// KeyEncryptionSecretFile is the basename next to the DB for the auto-generated at-rest secret.
// Kept outside SQLite so the secret never encrypts itself.
const KeyEncryptionSecretFile = "key_encryption.secret"

// KeyEncryptionSaltFile is the basename next to the DB for the enc:v2 KDF salt.
// Like the secret it lives outside SQLite, and it is just as load-bearing:
// enc:v2 records are unrecoverable if either the secret or the salt is lost.
const KeyEncryptionSaltFile = "key_encryption.salt"

// encSaltLen is the persisted PBKDF2 salt size. RFC 8018 requires >= 8 bytes;
// 16 is the modern default and matches the AES block size.
const encSaltLen = 16

// encKDFIters is the PBKDF2-HMAC-SHA256 iteration count for enc:v2, following the
// OWASP Password Storage recommendation for this PRF. KEY_ENCRYPTION_SECRET may be
// a short operator-chosen passphrase, so the derivation has to carry the cost that
// the passphrase does not. The price is paid once per process (at Open / secret
// change), never per request: ~0.35s of startup CPU buys 600000x the work per guess
// in an offline attack on a stolen database.
//
// The count is not recorded in the record, so changing it would orphan existing
// enc:v2 rows: a different cost needs a new enc:v3 prefix.
const encKDFIters = 600_000

// KeyCrypt optionally encrypts API key material at rest.
type KeyCrypt struct {
	// v1 opens legacy enc:v1 records (unsalted SHA-256). Read-only.
	v1 cipher.AEAD
	// v2 seals and opens enc:v2 records. Nil when no salt could be established,
	// in which case seal fails instead of downgrading new writes to v1.
	v2 cipher.AEAD
}

// cryptoState is a store's at-rest encryption config. The zero value means
// "encryption off"; OpenWithOptions and (*Store).SetKeyEncryptionSecret fill it in.
type cryptoState struct {
	mu    sync.RWMutex
	crypt *KeyCrypt
}

// configure derives the AES keys from secret. An empty secret disables
// encryption; an empty salt yields a read-only (v1-decrypt) state.
func (c *cryptoState) configure(secret string, salt []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(secret) == "" {
		c.crypt = nil
		return nil
	}
	// Derivations use the raw (untrimmed) secret exactly as v1 always has;
	// trimming here would silently change the key for existing databases.
	sum := sha256.Sum256([]byte(secret))
	v1, err := newGCM(sum[:])
	if err != nil {
		return err
	}
	kc := &KeyCrypt{v1: v1}
	if len(salt) > 0 {
		dk, err := pbkdf2.Key(sha256.New, secret, salt, encKDFIters, 32)
		if err != nil {
			return err
		}
		if kc.v2, err = newGCM(dk); err != nil {
			return err
		}
	}
	c.crypt = kc
	return nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *cryptoState) get() *KeyCrypt {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.crypt
}

func (c *cryptoState) seal(plain string) (string, error) {
	kc := c.get()
	if kc == nil {
		return plain, nil
	}
	if kc.v2 == nil {
		// Loud failure by design: silently writing enc:v1 would keep new key
		// material on the brute-forceable unsalted derivation.
		return "", fmt.Errorf("cannot encrypt key material: %s is unavailable, so no enc:v2 key could be derived", KeyEncryptionSaltFile)
	}
	nonce := make([]byte, kc.v2.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := kc.v2.Seal(nonce, nonce, []byte(plain), nil)
	return encPrefixV2 + base64.RawStdEncoding.EncodeToString(out), nil
}

func (c *cryptoState) open(stored string) (string, error) {
	var prefix string
	switch {
	case strings.HasPrefix(stored, encPrefixV2):
		prefix = encPrefixV2
	case strings.HasPrefix(stored, encPrefixV1):
		prefix = encPrefixV1
	default:
		return stored, nil
	}
	kc := c.get()
	if kc == nil {
		return "", fmt.Errorf("encrypted key present but KEY_ENCRYPTION_SECRET is not set")
	}
	aead := kc.v1
	if prefix == encPrefixV2 {
		aead = kc.v2
	}
	if aead == nil {
		return "", fmt.Errorf("%s record present but %s is unavailable", strings.TrimSuffix(prefix, ":"), KeyEncryptionSaltFile)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted key: %w", err)
	}
	ns := aead.NonceSize()
	if len(raw) < ns {
		return "", fmt.Errorf("encrypted key too short")
	}
	plain, err := aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt key: %w", err)
	}
	return string(plain), nil
}

// isSealed reports whether a stored value is an at-rest ciphertext (any version).
func isSealed(stored string) bool {
	return strings.HasPrefix(stored, encPrefixV1) || strings.HasPrefix(stored, encPrefixV2)
}

// SetKeyEncryptionSecret configures at-rest encryption for this store, resolving
// (and creating on first use) the enc:v2 salt beside this store's DB file.
// Empty secret disables encryption.
func (s *Store) SetKeyEncryptionSecret(secret string) error {
	if strings.TrimSpace(secret) == "" {
		return s.crypto.configure("", nil)
	}
	salt, _, err := loadOrCreateKeyEncryptionSalt(s.dbPath, nil)
	if err != nil {
		return err
	}
	return s.crypto.configure(secret, salt)
}

// EncryptionEnabled reports whether at-rest encryption is active for this store.
func (s *Store) EncryptionEnabled() bool {
	return s.crypto.get() != nil
}

func (s *Store) sealKey(plain string) (string, error)  { return s.crypto.seal(plain) }
func (s *Store) openKey(stored string) (string, error) { return s.crypto.open(stored) }

// EncryptionBootstrap is the result of resolving KEY_ENCRYPTION_SECRET.
type EncryptionBootstrap struct {
	Secret        string // active secret (never log this)
	Generated     bool   // true when newly generated this run
	FromEnv       bool
	FromFile      bool
	FilePath      string // path to key_encryption.secret when used/written
	SaltPath      string // path to key_encryption.salt (enc:v2 KDF salt)
	SaltGenerated bool   // true when the salt was newly generated this run
}

// GenerateKeyEncryptionSecret returns a high-entropy secret for AES-GCM at rest.
func GenerateKeyEncryptionSecret() (string, error) {
	return randomToken("sk-enc-", 32)
}

// dataDir is the directory holding the DB and its sidecar secret/salt files.
func dataDir(dbPath string) string {
	dir := filepath.Dir(dbPath)
	if dir == "" || dir == "." {
		dir = "./data"
	}
	return dir
}

// KeyEncryptionSecretPath returns the path of the on-disk secret file next to dbPath.
func KeyEncryptionSecretPath(dbPath string) string {
	return filepath.Join(dataDir(dbPath), KeyEncryptionSecretFile)
}

// KeyEncryptionSaltPath returns the path of the on-disk enc:v2 salt next to dbPath.
func KeyEncryptionSaltPath(dbPath string) string {
	return filepath.Join(dataDir(dbPath), KeyEncryptionSaltFile)
}

// sidecarWriteGrace bounds how long an empty salt/secret file is treated as
// "a concurrent O_EXCL creator opened it but has not written yet" before it is
// declared corrupt.
const sidecarWriteGrace = 500 * time.Millisecond

// readExistingSaltFile returns the salt from a file that already exists. An
// empty (or whitespace-only) file gets a short grace period for a concurrent
// O_EXCL creator to finish writing; past that, empty can only be a crashed
// write and is as fatal as garbage content — regenerating would silently
// orphan every enc:v2 record in the database.
func readExistingSaltFile(path string) ([]byte, error) {
	deadline := time.Now().Add(sidecarWriteGrace)
	for {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read encryption salt: %w", err)
		}
		raw := strings.TrimSpace(string(b))
		// allow KEY_ENCRYPTION_SALT=value style lines, like the secret file
		if strings.HasPrefix(raw, "KEY_ENCRYPTION_SALT=") {
			raw = strings.TrimSpace(strings.TrimPrefix(raw, "KEY_ENCRYPTION_SALT="))
		}
		if raw == "" && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		decoded, derr := hex.DecodeString(raw)
		if raw == "" || derr != nil || len(decoded) != encSaltLen {
			return nil, fmt.Errorf("%s is corrupt (want %d hex-encoded bytes); restore it from backup — enc:v2 key material cannot be decrypted without it", path, encSaltLen)
		}
		return decoded, nil
	}
}

// readExistingSecretFile returns the secret from a file that already exists.
// Empty/whitespace (after a short concurrent-write grace) is fatal — same
// rationale as the salt sidecar: regenerating would orphan every sealed row.
func readExistingSecretFile(path string) (string, error) {
	deadline := time.Now().Add(sidecarWriteGrace)
	for {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read encryption secret: %w", err)
		}
		sec := strings.TrimSpace(string(b))
		if strings.HasPrefix(sec, "KEY_ENCRYPTION_SECRET=") {
			sec = strings.TrimSpace(strings.TrimPrefix(sec, "KEY_ENCRYPTION_SECRET="))
		}
		if sec == "" && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if sec == "" {
			return "", fmt.Errorf("%s is empty or corrupt; restore KEY_ENCRYPTION_SECRET from backup — regenerating would permanently orphan sealed key material", path)
		}
		return sec, nil
	}
}

// dbHasSealedKeyMaterial reports whether the SQLite file already holds at-rest
// ciphertext. Used to refuse silent salt regeneration after a partial restore
// (DB without salt/secret) that would otherwise brick every sealed row.
func dbHasSealedKeyMaterial(dbPath string) bool {
	st, err := os.Stat(dbPath)
	if err != nil || st.Size() == 0 {
		return false
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		// Unreadable DB: fail open for salt create only if we cannot tell —
		// caller still treats missing salt + existing secret carefully.
		return false
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Single-connection peek; ignore missing tables (pre-migrate / empty).
	var n int
	q := `
SELECT (
  (SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='api_keys') +
  (SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='access_keys') +
  (SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='meta')
)`
	if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil || n == 0 {
		return false
	}
	checks := []string{
		`SELECT 1 FROM api_keys WHERE key_value LIKE 'enc:v1:%' OR key_value LIKE 'enc:v2:%' LIMIT 1`,
		`SELECT 1 FROM access_keys WHERE key_value LIKE 'enc:v1:%' OR key_value LIKE 'enc:v2:%' LIMIT 1`,
		`SELECT 1 FROM meta WHERE value LIKE 'enc:v1:%' OR value LIKE 'enc:v2:%' LIMIT 1`,
	}
	for _, c := range checks {
		var one int
		if err := db.QueryRowContext(ctx, c).Scan(&one); err == nil {
			return true
		}
	}
	return false
}

// loadOrCreateKeyEncryptionSalt returns the persisted enc:v2 KDF salt beside dbPath,
// generating a random one (0600, owner-only dir) on first use.
//
// If the salt file is missing but the database already contains sealed key
// material, generation is refused: a fresh salt would make every enc:v2 row
// permanently unreadable (common after restoring only gateway.db).
func loadOrCreateKeyEncryptionSalt(dbPath string, log *slog.Logger) (salt []byte, generated bool, err error) {
	if log == nil {
		log = slog.Default()
	}
	path := KeyEncryptionSaltPath(dbPath)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, fmt.Errorf("create data dir for encryption salt: %w", err)
	}
	_ = os.Chmod(dir, 0o700)

	if _, serr := os.Stat(path); serr == nil {
		existing, err := readExistingSaltFile(path)
		if err != nil {
			return nil, false, err
		}
		_ = os.Chmod(path, 0o600)
		return existing, false, nil
	} else if !os.IsNotExist(serr) {
		return nil, false, fmt.Errorf("read encryption salt: %w", serr)
	}

	if dbHasSealedKeyMaterial(dbPath) {
		return nil, false, fmt.Errorf("%s is missing but the database already contains encrypted key material; restore key_encryption.salt (and key_encryption.secret) from backup — generating a new salt would permanently orphan those rows", path)
	}

	salt = make([]byte, encSaltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, false, err
	}
	// O_EXCL so two processes bootstrapping the same fresh data dir cannot each
	// persist a different salt: the loser adopts the winner's file instead of
	// truncating it, which would permanently orphan the winner's enc:v2 records.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			winner, rerr := readExistingSaltFile(path)
			if rerr != nil {
				return nil, false, rerr
			}
			return winner, false, nil
		}
		return nil, false, fmt.Errorf("write encryption salt: %w", err)
	}
	if _, err := f.Write([]byte(hex.EncodeToString(salt) + "\n")); err != nil {
		_ = f.Close()
		return nil, false, fmt.Errorf("write encryption salt: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, false, fmt.Errorf("write encryption salt: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	log.Warn("bootstrap: generated at-rest encryption salt; back it up with the secret — losing either makes enc:v2 key material unrecoverable",
		"path", path)
	return salt, true, nil
}

// weakSecretLen is the minimum passphrase length before a warning: enc:v2 stretches
// the passphrase with PBKDF2, but a very short one is still guessable offline, and
// any pre-existing enc:v1 records remain on the unsalted SHA-256 derivation.
const weakSecretLen = 24

// WeakKeyEncryptionSecret reports whether a user-supplied secret is too short
// for comfort. Empty (= encryption off) is not "weak".
func WeakKeyEncryptionSecret(secret string) bool {
	secret = strings.TrimSpace(secret)
	return secret != "" && len(secret) < weakSecretLen
}

func warnIfWeakEncryptionSecret(log *slog.Logger, source, secret string) {
	if !WeakKeyEncryptionSecret(secret) {
		return
	}
	log.Warn("KEY_ENCRYPTION_SECRET is shorter than 24 characters; PBKDF2 stretching only slows an offline guess, and older enc:v1 records use unsalted SHA-256 — switch to a long random secret",
		"source", source, "length", len(strings.TrimSpace(secret)))
}

// BootstrapKeyEncryption resolves the at-rest encryption secret:
//  1. Non-empty env KEY_ENCRYPTION_SECRET → use it
//  2. Else data/key_encryption.secret if present → load it
//  3. Else generate, write 0600 file, return Generated=true
//
// When a secret is active it also establishes the enc:v2 KDF salt, so a missing or
// corrupt salt fails at startup instead of on the first write.
//
// Both sidecar files are plaintext (0600) beside the DB — not stored inside SQLite.
func BootstrapKeyEncryption(dbPath, envSecret string, log *slog.Logger) (EncryptionBootstrap, error) {
	if log == nil {
		log = slog.Default()
	}
	out, err := bootstrapEncryptionSecret(dbPath, envSecret, log)
	if err != nil || strings.TrimSpace(out.Secret) == "" {
		return out, err
	}
	_, saltGen, err := loadOrCreateKeyEncryptionSalt(dbPath, log)
	if err != nil {
		return out, err
	}
	out.SaltPath = KeyEncryptionSaltPath(dbPath)
	out.SaltGenerated = saltGen
	return out, nil
}

func bootstrapEncryptionSecret(dbPath, envSecret string, log *slog.Logger) (EncryptionBootstrap, error) {
	var out EncryptionBootstrap
	envSecret = strings.TrimSpace(envSecret)
	filePath := KeyEncryptionSecretPath(dbPath)
	out.FilePath = filePath

	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, fmt.Errorf("create data dir for encryption secret: %w", err)
	}
	_ = os.Chmod(dir, 0o700)

	if envSecret != "" {
		out.Secret = envSecret
		out.FromEnv = true
		warnIfWeakEncryptionSecret(log, "env", envSecret)
		// Persist for restarts without env (local convenience); do not overwrite a different existing file.
		if _, err := os.Stat(filePath); err == nil {
			existing, rerr := readExistingSecretFile(filePath)
			if rerr != nil {
				// Empty/corrupt file with env set: use env, leave file for operator.
				log.Warn("key_encryption.secret is empty or corrupt; using KEY_ENCRYPTION_SECRET from env",
					"file", filePath, "err", rerr)
			} else if existing != envSecret {
				log.Warn("KEY_ENCRYPTION_SECRET env differs from key_encryption.secret file; using env",
					"file", filePath)
			}
		} else if os.IsNotExist(err) {
			if err := writeSecretFileExclusive(filePath, envSecret); err != nil {
				log.Warn("could not write key_encryption.secret from env", "err", err)
			} else {
				log.Info("wrote KEY_ENCRYPTION_SECRET to file for restarts without env", "path", filePath)
			}
		} else {
			return out, fmt.Errorf("stat encryption secret: %w", err)
		}
		return out, nil
	}

	if _, err := os.Stat(filePath); err == nil {
		sec, rerr := readExistingSecretFile(filePath)
		if rerr != nil {
			// File exists but empty/corrupt: fail closed (do not regenerate).
			return out, rerr
		}
		out.Secret = sec
		out.FromFile = true
		warnIfWeakEncryptionSecret(log, "file", sec)
		_ = os.Chmod(filePath, 0o600)
		return out, nil
	} else if !os.IsNotExist(err) {
		return out, fmt.Errorf("stat encryption secret: %w", err)
	}

	// Refuse to invent a new secret when the DB already holds ciphertext —
	// that is the "restored gateway.db without secret file" footgun.
	if dbHasSealedKeyMaterial(dbPath) {
		return out, fmt.Errorf("%s is missing but the database already contains encrypted key material; restore KEY_ENCRYPTION_SECRET (and key_encryption.salt) from backup — generating a new secret would permanently orphan those rows", filePath)
	}

	// Generate with O_EXCL so concurrent first boots share one secret.
	sec, err := GenerateKeyEncryptionSecret()
	if err != nil {
		return out, err
	}
	if err := writeSecretFileExclusive(filePath, sec); err != nil {
		if os.IsExist(err) {
			// Another process won the create; adopt their secret.
			winner, rerr := readExistingSecretFile(filePath)
			if rerr != nil {
				return out, rerr
			}
			out.Secret = winner
			out.FromFile = true
			warnIfWeakEncryptionSecret(log, "file", winner)
			return out, nil
		}
		return out, fmt.Errorf("write key encryption secret: %w", err)
	}
	out.Secret = sec
	out.Generated = true
	out.FromFile = true
	log.Warn("bootstrap: generated KEY_ENCRYPTION_SECRET (save it; full value only in credentials / secret file)",
		"prefix", KeyPrefix(sec),
		"path", filePath,
	)
	return out, nil
}

// writeSecretFileExclusive creates path with O_EXCL and writes the secret.
// Returns os.ErrExist (wrapped via IsExist) when another process created first.
func writeSecretFileExclusive(path, secret string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write([]byte(secret + "\n")); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// HashKey returns a stable SHA-256 hex digest of the plain API key (for uniqueness).
func HashKey(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}
