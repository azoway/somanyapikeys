package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

// exportBackup returns the full config bundle (endpoints, pool keys, model
// maps, access keys, runtime settings) as one JSON download. Secrets are
// plaintext — same disclosure level as /admin/api/keys/export, audited the
// same way.
func (a *API) exportBackup(w http.ResponseWriter, r *http.Request) {
	pkg, err := a.Store.ExportBackup(r.Context())
	if err != nil {
		a.log().Error("backup export", "err", err)
		writeErr(w, 500, "backup export failed")
		return
	}
	settings, err := a.runtime().ExportSettings(r.Context())
	if err != nil {
		a.log().Error("backup export settings", "err", err)
		writeErr(w, 500, "backup export failed")
		return
	}
	pkg.Settings = settings
	_ = a.Store.InsertAdminAudit(r.Context(), "backup_export", "backup", 0,
		fmt.Sprintf("endpoints=%d keys=%d maps=%d access_keys=%d",
			len(pkg.Endpoints), len(pkg.APIKeys), len(pkg.ModelMaps), len(pkg.AccessKeys)))
	noStore(w)
	w.Header().Set("Content-Disposition",
		`attachment; filename=somanyapikeys-config-`+time.Now().UTC().Format("2006-01-02")+`.json`)
	writeJSON(w, 200, pkg)
}

// backupDB streams a consistent point-in-time SQLite snapshot (VACUUM INTO a
// temp file, then sendfile + delete). The snapshot alone is NOT a complete
// backup when at-rest encryption is on: key_encryption.secret and
// key_encryption.salt must be backed up with it (surfaced via headers and the
// UI, since a binary stream has no place for a manifest).
func (a *API) backupDB(w http.ResponseWriter, r *http.Request) {
	tmp, err := os.CreateTemp("", "somanyapikeys-backup-*.db")
	if err != nil {
		a.log().Error("backup db: temp file", "err", err)
		writeErr(w, 500, "database backup failed")
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	// VacuumInto removes the (just-created, empty) target itself: VACUUM INTO
	// requires a non-existent destination.
	if err := a.Store.VacuumInto(r.Context(), tmpPath); err != nil {
		a.log().Error("backup db: vacuum into", "err", err)
		writeErr(w, 500, "database backup failed")
		return
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		a.log().Error("backup db: open snapshot", "err", err)
		writeErr(w, 500, "database backup failed")
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		a.log().Error("backup db: stat snapshot", "err", err)
		writeErr(w, 500, "database backup failed")
		return
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "backup_db", "backup", 0,
		fmt.Sprintf("bytes=%d", st.Size()))
	noStore(w)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", st.Size()))
	w.Header().Set("Content-Disposition",
		`attachment; filename=somanyapikeys-`+time.Now().UTC().Format("2006-01-02")+`.db`)
	if a.Store.EncryptionEnabled() {
		w.Header().Set("X-Backup-Required-Files",
			store.KeyEncryptionSecretFile+", "+store.KeyEncryptionSaltFile)
	}
	w.WriteHeader(200)
	_, _ = io.Copy(w, f)
}

// importBackup merges a config bundle (see store.ImportBackup) and then routes
// the settings snapshot through the runtimecfg Manager so every value passes
// the same validation as the settings PUT — a bad value is rejected per key,
// reported in the response, and never fails the rest of the bundle.
func (a *API) importBackup(w http.ResponseWriter, r *http.Request) {
	var pkg store.BackupExport
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&pkg); err != nil {
		writeErr(w, 400, "invalid json: "+err.Error())
		return
	}
	res, err := a.Store.ImportBackup(r.Context(), &pkg)
	if err != nil {
		var ve *store.BackupVersionError
		if errors.As(err, &ve) {
			writeErr(w, 400, ve.Error())
			return
		}
		a.log().Error("backup import", "err", err)
		writeErr(w, 500, "backup import failed")
		return
	}
	applied, rejected := a.runtime().ImportSettings(r.Context(), pkg.Settings)
	_ = a.Store.InsertAdminAudit(r.Context(), "backup_import", "backup", 0,
		fmt.Sprintf("endpoints=%+v keys=%+v maps=%+v access_keys=%+v settings_applied=%d settings_rejected=%d",
			res.Endpoints, res.APIKeys, res.ModelMaps, res.AccessKeys, len(applied), len(rejected)))
	writeJSON(w, 200, map[string]any{
		"endpoints":         res.Endpoints,
		"api_keys":          res.APIKeys,
		"model_maps":        res.ModelMaps,
		"access_keys":       res.AccessKeys,
		"errors":            res.Errors,
		"settings_applied":  applied,
		"settings_rejected": rejected,
	})
}
