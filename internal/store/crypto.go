package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const encPrefix = "enc:v1:"

// KeyEncryptionSecretFile is the basename next to the DB for the auto-generated at-rest secret.
// Kept outside SQLite so the secret never encrypts itself.
const KeyEncryptionSecretFile = "key_encryption.secret"

// KeyCrypt optionally encrypts API key material at rest.
type KeyCrypt struct {
	gcm cipher.AEAD
}

// cryptoState is mutable at-rest encryption config. Stores opened via plain
// Open share defaultCrypto (configured by the deprecated package-level
// SetKeyEncryptionSecret); OpenWithOptions gives a store its own instance.
type cryptoState struct {
	mu    sync.RWMutex
	crypt *KeyCrypt
}

var defaultCrypto = &cryptoState{}

func (c *cryptoState) configure(secret string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(secret) == "" {
		c.crypt = nil
		return nil
	}
	// Unsalted SHA-256 derivation is kept for compatibility: existing DBs must
	// keep decrypting. Weak-passphrase warning happens in BootstrapKeyEncryption.
	sum := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	c.crypt = &KeyCrypt{gcm: gcm}
	return nil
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
	nonce := make([]byte, kc.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := kc.gcm.Seal(nonce, nonce, []byte(plain), nil)
	return encPrefix + base64.RawStdEncoding.EncodeToString(out), nil
}

func (c *cryptoState) open(stored string) (string, error) {
	if !strings.HasPrefix(stored, encPrefix) {
		return stored, nil
	}
	kc := c.get()
	if kc == nil {
		return "", fmt.Errorf("encrypted key present but KEY_ENCRYPTION_SECRET is not set")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted key: %w", err)
	}
	ns := kc.gcm.NonceSize()
	if len(raw) < ns {
		return "", fmt.Errorf("encrypted key too short")
	}
	plain, err := kc.gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt key: %w", err)
	}
	return string(plain), nil
}

// cryptoRef returns this store's crypto state (process default when unset,
// e.g. zero-value Stores in tests).
func (s *Store) cryptoRef() *cryptoState {
	if s.crypto != nil {
		return s.crypto
	}
	return defaultCrypto
}

// SetKeyEncryptionSecret configures at-rest encryption for this store.
// Empty secret disables encryption. Note: stores opened via plain Open share
// the process-wide default state; use OpenWithOptions for isolation.
func (s *Store) SetKeyEncryptionSecret(secret string) error {
	return s.cryptoRef().configure(secret)
}

// EncryptionEnabled reports whether at-rest encryption is active for this store.
func (s *Store) EncryptionEnabled() bool {
	return s.cryptoRef().get() != nil
}

func (s *Store) sealKey(plain string) (string, error)  { return s.cryptoRef().seal(plain) }
func (s *Store) openKey(stored string) (string, error) { return s.cryptoRef().open(stored) }

// EncryptionBootstrap is the result of resolving KEY_ENCRYPTION_SECRET.
type EncryptionBootstrap struct {
	Secret    string // active secret (never log this)
	Generated bool   // true when newly generated this run
	FromEnv   bool
	FromFile  bool
	FilePath  string // path to key_encryption.secret when used/written
}

// GenerateKeyEncryptionSecret returns a high-entropy secret for AES-GCM at rest.
func GenerateKeyEncryptionSecret() (string, error) {
	return randomToken("sk-enc-", 32)
}

// KeyEncryptionSecretPath returns the path of the on-disk secret file next to dbPath.
func KeyEncryptionSecretPath(dbPath string) string {
	dir := filepath.Dir(dbPath)
	if dir == "" || dir == "." {
		dir = "./data"
	}
	return filepath.Join(dir, KeyEncryptionSecretFile)
}

// weakSecretLen is the minimum passphrase length before a warning: the AES key
// is unsalted SHA-256 of the passphrase (kept for DB compatibility), so a short
// secret makes at-rest encryption brute-forceable.
const weakSecretLen = 24

// WeakKeyEncryptionSecret reports whether a user-supplied secret is too short
// for comfort given the unsalted SHA-256 derivation. Empty (= encryption off)
// is not "weak".
func WeakKeyEncryptionSecret(secret string) bool {
	secret = strings.TrimSpace(secret)
	return secret != "" && len(secret) < weakSecretLen
}

func warnIfWeakEncryptionSecret(log *slog.Logger, source, secret string) {
	if !WeakKeyEncryptionSecret(secret) {
		return
	}
	log.Warn("KEY_ENCRYPTION_SECRET is shorter than 24 characters; the AES key is unsalted SHA-256 of the passphrase, so at-rest encryption is brute-forceable — switch to a long random secret",
		"source", source, "length", len(strings.TrimSpace(secret)))
}

// BootstrapKeyEncryption resolves the at-rest encryption secret:
//  1. Non-empty env KEY_ENCRYPTION_SECRET → use it
//  2. Else data/key_encryption.secret if present → load it
//  3. Else generate, write 0600 file, return Generated=true
//
// The secret file is plaintext (0600) beside the DB — not stored inside SQLite.
func BootstrapKeyEncryption(dbPath, envSecret string, log *slog.Logger) (EncryptionBootstrap, error) {
	if log == nil {
		log = slog.Default()
	}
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
		if b, err := os.ReadFile(filePath); err == nil {
			existing := strings.TrimSpace(string(b))
			if existing != "" && existing != envSecret {
				log.Warn("KEY_ENCRYPTION_SECRET env differs from key_encryption.secret file; using env",
					"file", filePath)
			}
		} else if os.IsNotExist(err) {
			if err := os.WriteFile(filePath, []byte(envSecret+"\n"), 0o600); err != nil {
				log.Warn("could not write key_encryption.secret from env", "err", err)
			} else {
				_ = os.Chmod(filePath, 0o600)
				log.Info("wrote KEY_ENCRYPTION_SECRET to file for restarts without env", "path", filePath)
			}
		}
		return out, nil
	}

	if b, err := os.ReadFile(filePath); err == nil {
		sec := strings.TrimSpace(string(b))
		// allow KEY_ENCRYPTION_SECRET=value style lines
		if strings.HasPrefix(sec, "KEY_ENCRYPTION_SECRET=") {
			sec = strings.TrimSpace(strings.TrimPrefix(sec, "KEY_ENCRYPTION_SECRET="))
		}
		if sec != "" {
			out.Secret = sec
			out.FromFile = true
			warnIfWeakEncryptionSecret(log, "file", sec)
			_ = os.Chmod(filePath, 0o600)
			return out, nil
		}
	}

	// Generate
	sec, err := GenerateKeyEncryptionSecret()
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filePath, []byte(sec+"\n"), 0o600); err != nil {
		return out, fmt.Errorf("write key encryption secret: %w", err)
	}
	_ = os.Chmod(filePath, 0o600)
	out.Secret = sec
	out.Generated = true
	out.FromFile = true
	log.Warn("bootstrap: generated KEY_ENCRYPTION_SECRET (save it; full value only in credentials / secret file)",
		"prefix", KeyPrefix(sec),
		"path", filePath,
	)
	return out, nil
}

// SetKeyEncryptionSecret configures at-rest encryption from a passphrase.
// Empty secret disables encryption (plaintext storage).
//
// Deprecated: configures the process-wide default state shared by stores
// opened via plain Open. Prefer OpenWithOptions or (*Store).SetKeyEncryptionSecret.
func SetKeyEncryptionSecret(secret string) error {
	return defaultCrypto.configure(secret)
}

// SealKey encrypts a raw API key for storage when encryption is enabled.
//
// Deprecated: uses the process-wide default crypto state; store-bound code
// should rely on Store methods so per-store crypto (OpenWithOptions) applies.
func SealKey(plain string) (string, error) {
	return defaultCrypto.seal(plain)
}

// OpenKey decrypts a stored key value (or returns plaintext if unencrypted).
//
// Deprecated: uses the process-wide default crypto state; store-bound code
// should rely on Store methods so per-store crypto (OpenWithOptions) applies.
func OpenKey(stored string) (string, error) {
	return defaultCrypto.open(stored)
}

// EncryptionEnabled reports whether at-rest encryption is active.
//
// Deprecated: reads the process-wide default state; prefer (*Store).EncryptionEnabled.
func EncryptionEnabled() bool {
	return defaultCrypto.get() != nil
}

// HashKey returns a stable SHA-256 hex digest of the plain API key (for uniqueness).
func HashKey(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}
