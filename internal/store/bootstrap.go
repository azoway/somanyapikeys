package store

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// BootstrapResult is written on first-run token/key generation.
type BootstrapResult struct {
	GeneratedAdmin     bool   `json:"generated_admin"`
	GeneratedAccess    bool   `json:"generated_access"`
	GeneratedEncSecret bool   `json:"generated_enc_secret,omitempty"`
	AdminToken         string `json:"admin_token,omitempty"` // only when newly generated
	AccessKey          string `json:"access_key,omitempty"`  // only when newly generated
	AccessKeyPrefix    string `json:"access_key_prefix,omitempty"`
	EncSecret          string `json:"enc_secret,omitempty"` // only when newly generated; never log
	EncSecretFile      string `json:"enc_secret_file,omitempty"`
	EncSaltFile        string `json:"enc_salt_file,omitempty"` // enc:v2 KDF salt; as fatal to lose as the secret
	CredentialsFile    string `json:"credentials_file,omitempty"`
	Message            string `json:"message,omitempty"`
}

// BootstrapTokens ensures admin token and at least one client access key exist.
//
// Rules:
//   - If envAdmin is non-empty, use it (store sealed in meta when missing).
//   - Else load admin from meta; if missing, generate, store sealed, return plaintext once.
//   - If no access_keys rows: create one (from envGateway if set, else generate random).
//   - Writes data/credentials.txt when any secret is newly generated (admin / access / enc).
//
// Call BootstrapKeyEncryption and open the store with the resulting secret before
// this, so meta/keys are sealed.
// Pass enc from BootstrapKeyEncryption so credentials.txt can include KEY_ENCRYPTION_SECRET once.
//
// Insecure template values (change-me-*) must be rejected by config.Load before this runs.
func BootstrapTokens(ctx context.Context, st *Store, dbPath, envAdmin, envGateway string, enc EncryptionBootstrap, log *slog.Logger) (adminToken string, result BootstrapResult, err error) {
	if err := st.EnsureAccessKeysSchema(ctx); err != nil {
		return "", result, err
	}
	if log == nil {
		log = slog.Default()
	}

	envAdmin = strings.TrimSpace(envAdmin)
	envGateway = strings.TrimSpace(envGateway)

	if enc.Generated {
		result.GeneratedEncSecret = true
		result.EncSecret = enc.Secret
		result.EncSecretFile = enc.FilePath
	} else if enc.FilePath != "" {
		result.EncSecretFile = enc.FilePath
	}
	result.EncSaltFile = enc.SaltPath

	// ── Admin token ──
	if envAdmin != "" {
		adminToken = envAdmin
		stored, _ := st.GetMeta(ctx, MetaAdminToken)
		if stored == "" {
			// Failing to persist must be fatal: a later boot without ADMIN_TOKEN
			// would find meta empty and silently generate a brand-new token.
			sealed, e := st.sealKey(envAdmin)
			if e != nil {
				return "", result, e
			}
			if e := st.SetMeta(ctx, MetaAdminToken, sealed); e != nil {
				return "", result, e
			}
		} else if plain, e := st.openKey(stored); e == nil && plain != "" && plain != envAdmin {
			// env-wins is the documented recovery path, but overriding a rotated
			// token must be loud: the stored rotation stays inert while env is set.
			log.Warn("ADMIN_TOKEN env overrides a previously rotated admin token; unset ADMIN_TOKEN to keep dashboard rotations",
				"env_prefix", KeyPrefix(envAdmin),
				"stored_prefix", KeyPrefix(plain))
		}
	} else {
		stored, _ := st.GetMeta(ctx, MetaAdminToken)
		if stored != "" {
			plain, e := st.openKey(stored)
			if e != nil {
				return "", result, fmt.Errorf("decrypt stored admin token: %w", e)
			}
			adminToken = plain
			// If encryption is now on and meta was plaintext, re-seal.
			if st.EncryptionEnabled() && !isSealed(stored) {
				if sealed, e := st.sealKey(plain); e == nil {
					_ = st.SetMeta(ctx, MetaAdminToken, sealed)
				}
			}
		} else {
			tok, e := GenerateAdminToken()
			if e != nil {
				return "", result, e
			}
			sealed, e := st.sealKey(tok)
			if e != nil {
				return "", result, e
			}
			if e := st.SetMeta(ctx, MetaAdminToken, sealed); e != nil {
				return "", result, e
			}
			adminToken = tok
			result.GeneratedAdmin = true
			result.AdminToken = tok
			log.Warn("bootstrap: generated ADMIN token (save it now)", "prefix", KeyPrefix(tok))
		}
	}

	// ── Client access keys ──
	n, err := st.CountAccessKeys(ctx)
	if err != nil {
		return "", result, err
	}
	if n == 0 {
		label := "default"
		plain := ""
		if envGateway != "" {
			plain = envGateway
			label = "from GATEWAY_TOKEN"
		}
		ak, e := st.CreateAccessKey(ctx, label, plain)
		if e != nil {
			return "", result, fmt.Errorf("create default access key: %w", e)
		}
		result.GeneratedAccess = true
		result.AccessKey = ak.Key
		result.AccessKeyPrefix = ak.KeyPrefix
		log.Warn("bootstrap: created client access key for /v1", "prefix", ak.KeyPrefix, "label", label)
	}

	if result.GeneratedAdmin || result.GeneratedAccess || result.GeneratedEncSecret {
		path, e := writeCredentialsFile(dbPath, adminToken, result)
		if e != nil {
			log.Error("bootstrap: write credentials file", "err", e)
		} else {
			result.CredentialsFile = path
			_ = st.SetMeta(ctx, MetaCredentialsNote, path)
			log.Warn("bootstrap: credentials written", "path", path)
		}
		_ = st.SetMeta(ctx, MetaBootstrapDone, time.Now().UTC().Format(time.RFC3339))
		result.Message = "First-run credentials generated. Use Admin token to log in; use Access key as OpenAI api_key for /v1."
	}

	return adminToken, result, nil
}

func writeCredentialsFile(dbPath, admin string, res BootstrapResult) (string, error) {
	dir := filepath.Dir(dbPath)
	if dir == "" || dir == "." {
		dir = "./data"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "credentials.txt")

	// Nothing new → leave existing file alone.
	if !res.GeneratedAdmin && !res.GeneratedAccess && !res.GeneratedEncSecret {
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			return path, nil
		}
	}

	// Only encryption secret newly generated and credentials already exist:
	// append KEY_ENCRYPTION_SECRET without wiping ADMIN / access keys.
	if res.GeneratedEncSecret && !res.GeneratedAdmin && !res.GeneratedAccess {
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			prev, _ := os.ReadFile(path)
			if !strings.Contains(string(prev), "KEY_ENCRYPTION_SECRET=") && res.EncSecret != "" {
				var extra strings.Builder
				if !strings.HasSuffix(string(prev), "\n") {
					extra.WriteByte('\n')
				}
				extra.WriteString("\n# Added: at-rest encryption secret\n")
				extra.WriteString("KEY_ENCRYPTION_SECRET=" + res.EncSecret + "\n")
				if res.EncSecretFile != "" {
					extra.WriteString("# Also at " + res.EncSecretFile + " (0600)\n")
				}
				if res.EncSaltFile != "" {
					extra.WriteString("# Back up " + res.EncSaltFile + " (0600) too: enc:v2 records need both files\n")
				}
				if err := os.WriteFile(path, append(prev, []byte(extra.String())...), 0o600); err != nil {
					return "", err
				}
				_ = os.Chmod(path, 0o600)
			}
			return path, nil
		}
	}

	var b strings.Builder
	b.WriteString("# somanyapikeys first-run credentials\n")
	b.WriteString("# Generated: " + time.Now().Format(time.RFC3339) + "\n")
	b.WriteString("# Protect this file. Delete after copying secrets to a password manager.\n\n")
	if res.GeneratedAdmin && res.AdminToken != "" {
		b.WriteString("ADMIN_TOKEN=" + res.AdminToken + "\n")
	} else if admin != "" {
		b.WriteString("# ADMIN_TOKEN was provided by environment or already stored (not re-printed)\n")
	}
	if res.GeneratedAccess && res.AccessKey != "" {
		b.WriteString("GATEWAY_ACCESS_KEY=" + res.AccessKey + "\n")
		b.WriteString("# Use as OpenAI api_key / Authorization: Bearer <key> against /v1\n")
	}
	if res.GeneratedEncSecret && res.EncSecret != "" {
		b.WriteString("KEY_ENCRYPTION_SECRET=" + res.EncSecret + "\n")
		if res.EncSecretFile != "" {
			b.WriteString("# Also stored at " + res.EncSecretFile + " (0600); required to decrypt SQLite secrets\n")
		} else {
			b.WriteString("# Required to decrypt secrets stored in SQLite (AES-GCM)\n")
		}
	}
	if res.EncSaltFile != "" {
		b.WriteString("# Back up " + res.EncSaltFile + " (0600) with the secret: enc:v2 records need both\n")
	}
	b.WriteString("\n# Upstream provider keys (NVIDIA etc.) are managed separately in Admin → Key list / Import.\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	// Re-assert 0600 (some FS / umask edge cases; also when overwriting an older world-readable file).
	_ = os.Chmod(path, 0o600)
	return path, nil
}

// AdminTokenFromStore returns plaintext admin token from meta if present.
func AdminTokenFromStore(ctx context.Context, st *Store) (string, error) {
	stored, err := st.GetMeta(ctx, MetaAdminToken)
	if err != nil || stored == "" {
		return "", err
	}
	return st.openKey(stored)
}

// SetAdminTokenPlain seals and stores a new admin token in meta.
func (s *Store) SetAdminTokenPlain(ctx context.Context, plain string) error {
	plain = strings.TrimSpace(plain)
	if len(plain) < 16 {
		return fmt.Errorf("admin token too short")
	}
	sealed, err := s.sealKey(plain)
	if err != nil {
		return err
	}
	return s.SetMeta(ctx, MetaAdminToken, sealed)
}

// RotateAdminToken generates a new admin token, stores it, and returns the plaintext once.
func (s *Store) RotateAdminToken(ctx context.Context) (string, error) {
	tok, err := GenerateAdminToken()
	if err != nil {
		return "", err
	}
	if err := s.SetAdminTokenPlain(ctx, tok); err != nil {
		return "", err
	}
	return tok, nil
}
