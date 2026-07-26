package store

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
)

// TestBootstrapTokensEnvAdminSealFailureIsFatal: when ADMIN_TOKEN comes from
// the env but sealing it fails (v2 unavailable), BootstrapTokens must return
// the error. Swallowing it leaves meta empty, and a later boot without
// ADMIN_TOKEN would silently generate a brand-new admin token.
func TestBootstrapTokensEnvAdminSealFailureIsFatal(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	// Pre-create an access key while the store is still plaintext, so the
	// bootstrap run below exercises only the admin-token path.
	if _, err := st.CreateAccessKey(ctx, "pre", "sk-gw-preexisting-key-0123456789"); err != nil {
		t.Fatal(err)
	}

	// Secret with no salt: v1 records decrypt, but sealKey fails (v2 unavailable).
	if err := st.crypto.configure("legacy-secret-from-v0.5.0-long", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.sealKey("probe"); err == nil {
		t.Fatal("fixture broken: sealKey should fail without a salt")
	}

	const envAdmin = "env-admin-token-0123456789abcdef"
	log := slog.New(slog.DiscardHandler)
	if _, _, err := BootstrapTokens(ctx, st, dbPath, envAdmin, "", EncryptionBootstrap{}, log); err == nil {
		t.Fatal("BootstrapTokens must fail when the env admin token cannot be sealed")
	}
	if stored, _ := st.GetMeta(ctx, MetaAdminToken); stored != "" {
		t.Fatalf("meta admin token = %q, want empty after a failed seal", stored)
	}
}
