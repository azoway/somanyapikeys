package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/runtimecfg"
	"github.com/azoway/somanyapikeys/internal/store"
)

func patchProbeInterval(v string) runtimecfg.Patch {
	return runtimecfg.Patch{ProbeInterval: &v}
}

// newBackupAPI wires a real store plus real (unstarted) workers so the
// settings half of import/export exercises the actual runtimecfg path.
func newBackupAPI(t *testing.T) *API {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pool := keypool.New(st, keypool.Config{})
	return &API{
		Store:    st,
		Pool:     pool,
		Probe:    &probe.Worker{Store: st, Pool: pool},
		LogClean: &logclean.Worker{Store: st},
		Config:   &config.Config{},
	}
}

func seedBackupData(t *testing.T, a *API) {
	t.Helper()
	ctx := context.Background()
	ep, err := a.Store.CreateEndpoint(ctx, "Custom", "https://8.8.8.8/v1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.ImportKeys(ctx, store.ImportOpts{
		Keys: []string{"sk-pool-xxxxxxxxxxxx"}, EndpointID: ep.ID, Priority: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.CreateAccessKey(ctx, "client", "sk-gw-handlerhandlerhandler"); err != nil {
		t.Fatal(err)
	}
}

func TestBackupExportHandler(t *testing.T) {
	a := newBackupAPI(t)
	seedBackupData(t, a)
	// A persisted setting must ride along in the bundle.
	if err := a.runtime().Apply(context.Background(), patchProbeInterval("45m")); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	a.exportBackup(rec, httptest.NewRequest(http.MethodGet, "/admin/api/backup/export", nil))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control = %q, want no-store (bundle carries secrets)", cc)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "somanyapikeys-config-") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	var pkg store.BackupExport
	if err := json.Unmarshal(rec.Body.Bytes(), &pkg); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if pkg.Manifest.Version != store.BackupVersion {
		t.Fatalf("version = %d", pkg.Manifest.Version)
	}
	if len(pkg.Endpoints) != 2 || len(pkg.APIKeys) != 1 || len(pkg.AccessKeys) != 1 {
		t.Fatalf("bundle sizes: ep=%d keys=%d ak=%d", len(pkg.Endpoints), len(pkg.APIKeys), len(pkg.AccessKeys))
	}
	if pkg.Settings["probe_interval"] != "45m0s" {
		t.Fatalf("settings = %v, want probe_interval=45m0s", pkg.Settings)
	}
}

func TestBackupImportHandler(t *testing.T) {
	src := newBackupAPI(t)
	seedBackupData(t, src)
	if err := src.runtime().Apply(context.Background(), patchProbeInterval("45m")); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	src.exportBackup(rec, httptest.NewRequest(http.MethodGet, "/admin/api/backup/export", nil))
	if rec.Code != 200 {
		t.Fatalf("export code=%d", rec.Code)
	}
	bundle := rec.Body.Bytes()

	dst := newBackupAPI(t)
	rec = httptest.NewRecorder()
	dst.importBackup(rec, httptest.NewRequest(http.MethodPost, "/admin/api/backup/import", bytes.NewReader(bundle)))
	if rec.Code != 200 {
		t.Fatalf("import code=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Endpoints        store.BackupCounts `json:"endpoints"`
		APIKeys          store.BackupCounts `json:"api_keys"`
		AccessKeys       store.BackupCounts `json:"access_keys"`
		SettingsApplied  map[string]string  `json:"settings_applied"`
		SettingsRejected map[string]string  `json:"settings_rejected"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Endpoints.Created != 1 || out.APIKeys.Created != 1 || out.AccessKeys.Created != 1 {
		t.Fatalf("counts = %+v", out)
	}
	if out.SettingsApplied["probe_interval"] != "45m0s" || len(out.SettingsRejected) != 0 {
		t.Fatalf("settings applied=%v rejected=%v", out.SettingsApplied, out.SettingsRejected)
	}
	// The live worker actually picked the imported interval up.
	if got := dst.Probe.Interval().String(); got != "45m0s" {
		t.Fatalf("live probe interval = %s", got)
	}
}

func TestBackupImportRejectsBadVersionAndBadSettings(t *testing.T) {
	a := newBackupAPI(t)

	// Unknown version → 400, nothing imported.
	body := `{"manifest":{"version":99}}`
	rec := httptest.NewRecorder()
	a.importBackup(rec, httptest.NewRequest(http.MethodPost, "/admin/api/backup/import", strings.NewReader(body)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "unsupported backup version") {
		t.Fatalf("version reject: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Garbage JSON → 400.
	rec = httptest.NewRecorder()
	a.importBackup(rec, httptest.NewRequest(http.MethodPost, "/admin/api/backup/import", strings.NewReader("{")))
	if rec.Code != 400 {
		t.Fatalf("bad json code=%d", rec.Code)
	}

	// A bad setting is rejected per key; good keys and the data still land.
	pkg := map[string]any{
		"manifest": map[string]any{"version": store.BackupVersion},
		"settings": map[string]string{
			"probe_interval":   "1s",       // below runtimecfg minimum
			"probe_enabled":    "false",    // valid
			"totally_unknown":  "whatever", // unknown key
			"log_keep_request": "2000",     // valid
		},
	}
	raw, _ := json.Marshal(pkg)
	rec = httptest.NewRecorder()
	a.importBackup(rec, httptest.NewRequest(http.MethodPost, "/admin/api/backup/import", bytes.NewReader(raw)))
	if rec.Code != 200 {
		t.Fatalf("mixed settings code=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		SettingsApplied  map[string]string `json:"settings_applied"`
		SettingsRejected map[string]string `json:"settings_rejected"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.SettingsApplied) != 2 || out.SettingsApplied["probe_enabled"] != "false" {
		t.Fatalf("applied = %v", out.SettingsApplied)
	}
	if len(out.SettingsRejected) != 2 {
		t.Fatalf("rejected = %v", out.SettingsRejected)
	}
	if _, ok := out.SettingsRejected["probe_interval"]; !ok {
		t.Fatalf("probe_interval not rejected: %v", out.SettingsRejected)
	}
	if _, ok := out.SettingsRejected["totally_unknown"]; !ok {
		t.Fatalf("unknown key not rejected: %v", out.SettingsRejected)
	}
	if a.Probe.Enabled() {
		t.Fatal("probe_enabled=false not applied to live worker")
	}
}

func TestBackupDBHandler(t *testing.T) {
	a := newBackupAPI(t)
	seedBackupData(t, a)

	rec := httptest.NewRecorder()
	a.backupDB(rec, httptest.NewRequest(http.MethodPost, "/admin/api/backup/db", nil))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, ".db") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control = %q", cc)
	}
	// The streamed bytes are a valid SQLite DB with the seeded data.
	tmp := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(tmp, rec.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&n); err != nil {
		t.Fatalf("query restored snapshot: %v", err)
	}
	if n != 1 {
		t.Fatalf("api_keys in snapshot = %d, want 1", n)
	}
}
