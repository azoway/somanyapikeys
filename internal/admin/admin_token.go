package admin

import (
	"net/http"

	"github.com/azoway/somanyapikeys/internal/store"
)

// getAdminToken reveals the current admin login secret (audit logged).
func (a *API) getAdminToken(w http.ResponseWriter, r *http.Request) {
	tok := a.Config.GetAdminToken()
	if tok == "" {
		// fallback to store
		plain, err := store.AdminTokenFromStore(r.Context(), a.Store)
		if err != nil || plain == "" {
			writeErr(w, 404, "admin token not found")
			return
		}
		tok = plain
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_token_reveal", "admin_token", 0, "prefix="+store.KeyPrefix(tok))
	noStore(w)
	writeJSON(w, 200, map[string]any{
		"key":        tok,
		"key_prefix": store.KeyPrefix(tok),
		"source":     "runtime",
	})
}

// rotateAdminToken generates a new admin token, persists it, and updates live config.
// The response includes the new full secret once; old sessions become invalid.
func (a *API) rotateAdminToken(w http.ResponseWriter, r *http.Request) {
	newTok, err := a.Store.RotateAdminToken(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.Config.SetAdminToken(newTok)
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_token_rotate", "admin_token", 0, "prefix="+store.KeyPrefix(newTok))
	out := map[string]any{
		"ok":         true,
		"key":        newTok,
		"key_prefix": store.KeyPrefix(newTok),
		"message":    "admin token rotated; update browser login and credentials file",
	}
	// A rotate only survives restart when the token lives in the DB: an
	// ADMIN_TOKEN in the environment wins at bootstrap and would revert it.
	if a.Config.EnvAdminSet {
		out["env_override"] = true
		out["warning"] = "ADMIN_TOKEN is set in the environment and will override this rotation on restart; unset it to keep dashboard rotations"
	}
	noStore(w)
	writeJSON(w, 200, out)
}
