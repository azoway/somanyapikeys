package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// newBackupFixture seeds a store with one custom endpoint, pool keys, model
// maps, and an access key so export has one of everything.
func newBackupFixture(t *testing.T) (*Store, context.Context) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	ep, err := st.CreateEndpoint(ctx, "Custom", "https://8.8.8.8/v1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ImportKeys(ctx, ImportOpts{
		Keys: []string{"sk-pool-aaaaaaaaaaaa", "sk-pool-bbbbbbbbbbbb"}, Label: "batch", EndpointID: ep.ID, Priority: 200,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateModelMap(ctx, "gpt-4o", "meta/llama-3.1-8b-instruct", 0, "global"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateModelMap(ctx, "gpt-4o", "google/gemma", ep.ID, "scoped"); err != nil {
		t.Fatal(err)
	}
	ak, err := st.CreateAccessKey(ctx, "team-a", "sk-gw-backupbackupbackup")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyTokenQuota(ctx, ak.ID, 5000); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyAllowedModels(ctx, ak.ID, "gpt-4o, gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}
	return st, ctx
}

func TestExportBackupStructure(t *testing.T) {
	st, ctx := newBackupFixture(t)
	pkg, err := st.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Version != BackupVersion {
		t.Fatalf("version = %d, want %d", pkg.Manifest.Version, BackupVersion)
	}
	if pkg.Manifest.ExportedAt.IsZero() {
		t.Fatal("exported_at is zero")
	}
	// Plaintext store: no sidecar files to remind about.
	if len(pkg.Manifest.RequiredFiles) != 0 {
		t.Fatalf("required_files = %v, want empty without encryption", pkg.Manifest.RequiredFiles)
	}
	if len(pkg.Endpoints) != 2 { // system NVIDIA + custom
		t.Fatalf("endpoints = %d, want 2", len(pkg.Endpoints))
	}
	if len(pkg.APIKeys) != 2 {
		t.Fatalf("api_keys = %d, want 2", len(pkg.APIKeys))
	}
	for _, k := range pkg.APIKeys {
		if k.Key == "" || k.EndpointBaseURL != "https://8.8.8.8/v1" || k.Priority != 200 || !k.Enabled {
			t.Fatalf("api key export = %+v", k)
		}
	}
	if len(pkg.ModelMaps) != 2 {
		t.Fatalf("model_maps = %d, want 2", len(pkg.ModelMaps))
	}
	var sawGlobal, sawScoped bool
	for _, m := range pkg.ModelMaps {
		switch m.EndpointBaseURL {
		case "":
			sawGlobal = m.TargetModel == "meta/llama-3.1-8b-instruct"
		case "https://8.8.8.8/v1":
			sawScoped = m.TargetModel == "google/gemma"
		}
	}
	if !sawGlobal || !sawScoped {
		t.Fatalf("model map scoping lost: %+v", pkg.ModelMaps)
	}
	if len(pkg.AccessKeys) != 1 {
		t.Fatalf("access_keys = %d, want 1", len(pkg.AccessKeys))
	}
	ak := pkg.AccessKeys[0]
	if ak.Key != "sk-gw-backupbackupbackup" || ak.Label != "team-a" ||
		ak.TokenQuota != 5000 || ak.AllowedModels != "gpt-4o,gpt-4o-mini" {
		t.Fatalf("access key export = %+v", ak)
	}
}

func TestExportBackupEncryptedListsRequiredFiles(t *testing.T) {
	st, err := OpenWithOptions(filepath.Join(t.TempDir(), "e.db"), OpenOptions{
		KeyEncryptionSecret: "sk-enc-test-secret-long-enough-000",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.CreateAccessKey(ctx, "x", "sk-gw-encencencencenc"); err != nil {
		t.Fatal(err)
	}
	pkg, err := st.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{KeyEncryptionSecretFile, KeyEncryptionSaltFile}
	if len(pkg.Manifest.RequiredFiles) != 2 ||
		pkg.Manifest.RequiredFiles[0] != want[0] || pkg.Manifest.RequiredFiles[1] != want[1] {
		t.Fatalf("required_files = %v, want %v", pkg.Manifest.RequiredFiles, want)
	}
	// Sealed at rest, plaintext in the bundle.
	if pkg.AccessKeys[0].Key != "sk-gw-encencencencenc" {
		t.Fatalf("access key not decrypted in export: %q", pkg.AccessKeys[0].Key)
	}
}

func TestImportBackupVersionRejected(t *testing.T) {
	st, ctx := newBackupFixture(t)
	for _, v := range []int{0, 2, 99} {
		_, err := st.ImportBackup(ctx, &BackupExport{Manifest: BackupManifest{Version: v}})
		if err == nil {
			t.Fatalf("version %d accepted", v)
		}
		if _, ok := err.(*BackupVersionError); !ok {
			t.Fatalf("version %d: err %T = %v, want *BackupVersionError", v, err, err)
		}
	}
	if _, err := st.ImportBackup(ctx, nil); err == nil {
		t.Fatal("nil bundle accepted")
	}
}

// TestImportBackupRoundTrip exports one store and imports into a fresh one:
// everything created, nothing skipped, and a second import is a full no-op.
func TestImportBackupRoundTrip(t *testing.T) {
	src, ctx := newBackupFixture(t)
	pkg, err := src.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}

	dst, err := Open(filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	res, err := dst.ImportBackup(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	// NVIDIA system endpoint exists in dst already (same base_url, same fields).
	if res.Endpoints.Created != 1 || res.Endpoints.Skipped != 1 {
		t.Fatalf("endpoints = %+v", res.Endpoints)
	}
	if res.APIKeys.Created != 2 || res.APIKeys.Updated != 0 || res.APIKeys.Skipped != 0 {
		t.Fatalf("api_keys = %+v", res.APIKeys)
	}
	if res.ModelMaps.Created != 2 {
		t.Fatalf("model_maps = %+v", res.ModelMaps)
	}
	if res.AccessKeys.Created != 1 {
		t.Fatalf("access_keys = %+v", res.AccessKeys)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v", res.Errors)
	}

	// Imported access key authenticates with its limits intact.
	auth, err := dst.AuthenticateAccessKey(ctx, "sk-gw-backupbackupbackup")
	if err != nil || auth == nil {
		t.Fatalf("imported access key auth = %v, %v", auth, err)
	}
	if auth.TokenQuota != 5000 || len(auth.AllowedModels) != 2 {
		t.Fatalf("imported access key limits = %+v", auth)
	}
	// Imported pool keys are exportable again (decryptable, correct endpoint).
	keys, err := dst.ExportKeys(ctx, false)
	if err != nil || len(keys) != 2 {
		t.Fatalf("re-export keys = %v, %v", keys, err)
	}
	// Model map still resolves with endpoint scoping.
	eps, _ := dst.ListEndpoints(ctx)
	var customID int64
	for _, e := range eps {
		if e.BaseURL == "https://8.8.8.8/v1" {
			customID = e.ID
		}
	}
	if got, _ := dst.ResolveModelMap(ctx, "gpt-4o", customID); got != "google/gemma" {
		t.Fatalf("scoped map after import = %q", got)
	}

	// Idempotent: second import skips everything.
	res2, err := dst.ImportBackup(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Endpoints.Created != 0 || res2.Endpoints.Updated != 0 ||
		res2.APIKeys.Skipped != 2 || res2.ModelMaps.Skipped != 2 || res2.AccessKeys.Skipped != 1 {
		t.Fatalf("second import = %+v", res2)
	}
}

// TestImportBackupMergeSemantics covers updated (field drift on the natural
// key) and invalid (unknown endpoint, short key) paths.
func TestImportBackupMergeSemantics(t *testing.T) {
	st, ctx := newBackupFixture(t)
	pkg, err := st.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Drift every entity: same natural keys, different mutable fields.
	pkg.Endpoints[1].Name = "Renamed"
	pkg.APIKeys[0].Label = "relabeled"
	pkg.APIKeys[0].Priority = 50
	pkg.ModelMaps[0].TargetModel = "new/target"
	pkg.AccessKeys[0].TokenQuota = 123
	exp := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	pkg.AccessKeys[0].ExpiresAt = &exp
	// And two invalid rows.
	pkg.APIKeys = append(pkg.APIKeys, BackupAPIKey{Key: "sk-orphan-cccccccccc", EndpointBaseURL: "https://nowhere.invalid/v1"})
	pkg.AccessKeys = append(pkg.AccessKeys, BackupAccessKey{Key: "short"})

	res, err := st.ImportBackup(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Endpoints.Updated != 1 || res.Endpoints.Skipped != 1 {
		t.Fatalf("endpoints = %+v", res.Endpoints)
	}
	if res.APIKeys.Updated != 1 || res.APIKeys.Skipped != 1 || res.APIKeys.Invalid != 1 {
		t.Fatalf("api_keys = %+v", res.APIKeys)
	}
	if res.ModelMaps.Updated != 1 || res.ModelMaps.Skipped != 1 {
		t.Fatalf("model_maps = %+v", res.ModelMaps)
	}
	if res.AccessKeys.Updated != 1 || res.AccessKeys.Invalid != 1 {
		t.Fatalf("access_keys = %+v", res.AccessKeys)
	}
	if len(res.Errors) != 2 {
		t.Fatalf("errors = %v", res.Errors)
	}

	// Updates landed.
	pkg2, err := st.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pkg2.Endpoints[1].Name != "Renamed" {
		t.Fatalf("endpoint rename lost: %+v", pkg2.Endpoints[1])
	}
	if pkg2.APIKeys[0].Label != "relabeled" || pkg2.APIKeys[0].Priority != 50 {
		t.Fatalf("key update lost: %+v", pkg2.APIKeys[0])
	}
	if pkg2.AccessKeys[0].TokenQuota != 123 || pkg2.AccessKeys[0].ExpiresAt == nil ||
		!pkg2.AccessKeys[0].ExpiresAt.Equal(exp) {
		t.Fatalf("access key update lost: %+v", pkg2.AccessKeys[0])
	}
}

// TestImportBackupDoesNotTouchRuntimeState pins that merge-updating a key or
// access key leaves counters, status, and tokens_used alone.
func TestImportBackupDoesNotTouchRuntimeState(t *testing.T) {
	st, ctx := newBackupFixture(t)
	pkg, err := st.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate runtime state.
	keys, _, err := st.ListKeys(ctx, KeyFilter{})
	if err != nil || len(keys) == 0 {
		t.Fatalf("list keys: %v", err)
	}
	if err := st.ApplyOutcome(ctx, keys[0].ID, KeyOutcome{Status: StatusValid, Success: true}); err != nil {
		t.Fatal(err)
	}
	aks, _, err := st.ListAccessKeys(ctx, AccessKeyFilter{})
	if err != nil || len(aks) != 1 {
		t.Fatalf("list access keys: %v", err)
	}
	// tokens_used accumulates via the log pipeline.
	akID := aks[0].ID
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "r1", Model: "m", Success: true, TotalTokens: 77, AccessKeyID: &akID,
	}); err != nil {
		t.Fatal(err)
	}

	pkg.APIKeys[0].Label = "poke"
	pkg.AccessKeys[0].Label = "poke"
	if _, err := st.ImportBackup(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	keys2, _, err := st.ListKeys(ctx, KeyFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var succ int64
	for _, k := range keys2 {
		succ += k.SuccessCount
	}
	if succ != 1 {
		t.Fatalf("success_count sum = %d, want 1 (runtime state clobbered)", succ)
	}
	ak, err := st.GetAccessKey(ctx, aks[0].ID, false)
	if err != nil || ak.TokensUsed != 77 {
		t.Fatalf("tokens_used = %d (err %v), want 77", ak.TokensUsed, err)
	}
}

func TestVacuumIntoSnapshot(t *testing.T) {
	st, ctx := newBackupFixture(t)
	dst := filepath.Join(t.TempDir(), "snap.db")
	if err := st.VacuumInto(ctx, dst); err != nil {
		t.Fatal(err)
	}
	// Overwrite path: VACUUM INTO requires a missing target; VacuumInto must
	// clear a stale file first.
	if err := st.VacuumInto(ctx, dst); err != nil {
		t.Fatalf("second vacuum over existing file: %v", err)
	}

	db, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var nKeys, nAccess, nMaps int
	if err := db.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&nKeys); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM access_keys`).Scan(&nAccess); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM model_maps`).Scan(&nMaps); err != nil {
		t.Fatal(err)
	}
	if nKeys != 2 || nAccess != 1 || nMaps != 2 {
		t.Fatalf("snapshot rows: keys=%d access=%d maps=%d", nKeys, nAccess, nMaps)
	}
	if err := st.VacuumInto(ctx, ""); err == nil {
		t.Fatal("empty destination accepted")
	}
}

func TestImportBackupZeroExpiresAtClears(t *testing.T) {
	st, ctx := newBackupFixture(t)
	zero := time.Time{}
	pkg := &BackupExport{
		Manifest: BackupManifest{Version: BackupVersion},
		AccessKeys: []BackupAccessKey{{
			Key:       "sk-gw-zeroexpiry-00000000",
			Label:     "z",
			Enabled:   true,
			ExpiresAt: &zero,
		}},
	}
	res, err := st.ImportBackup(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if res.AccessKeys.Created != 1 {
		t.Fatalf("access_keys = %+v", res.AccessKeys)
	}
	auth, err := st.AuthenticateAccessKey(ctx, "sk-gw-zeroexpiry-00000000")
	if err != nil || auth == nil {
		t.Fatalf("zero expires_at must not permanently expire the key: auth=%v err=%v", auth, err)
	}
}

func TestImportBackupEndpointURLNormalize(t *testing.T) {
	st, ctx := newBackupFixture(t)
	// Endpoint without trailing slash already exists from fixture (8.8.8.8/v1).
	// Key that references the same base with a trailing slash must still attach.
	pkg := &BackupExport{
		Manifest: BackupManifest{Version: BackupVersion},
		APIKeys: []BackupAPIKey{{
			Key:             "sk-pool-normalize-zzzz",
			EndpointBaseURL: "https://8.8.8.8/v1/",
			Priority:        50,
			Enabled:         true,
		}},
	}
	res, err := st.ImportBackup(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if res.APIKeys.Created != 1 {
		t.Fatalf("api_keys = %+v errors=%v", res.APIKeys, res.Errors)
	}
}
