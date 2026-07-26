package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

func (a *API) listAccessKeys(w http.ResponseWriter, r *http.Request) {
	f := store.AccessKeyFilter{}
	f.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	f.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	if e := r.URL.Query().Get("enabled"); e == "true" || e == "1" {
		v := true
		f.Enabled = &v
	} else if e == "false" || e == "0" {
		v := false
		f.Enabled = &v
	}
	items, total, err := a.Store.ListAccessKeys(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.AccessKey{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

// getAccessKey returns one client key including the full secret (admin only).
func (a *API) getAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	ak, err := a.Store.GetAccessKey(r.Context(), id, true)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "access_key_reveal", "access_key", id, "prefix="+ak.KeyPrefix)
	noStore(w)
	writeJSON(w, 200, ak)
}

type createAccessKeyReq struct {
	Label         string `json:"label"`
	Key           string `json:"key"` // optional custom secret; empty = auto-generate
	ExpiresAt     string `json:"expires_at"`
	TokenQuota    *int64 `json:"token_quota"`
	AllowedModels string `json:"allowed_models"`
}

// parseExpiresAt validates an expiry: RFC3339 or empty (nil = no expiry).
func parseExpiresAt(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("expires_at must be RFC3339 or empty")
	}
	return &t, nil
}

func (a *API) createAccessKey(w http.ResponseWriter, r *http.Request) {
	var req createAccessKeyReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	expires, err := parseExpiresAt(req.ExpiresAt)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.TokenQuota != nil && *req.TokenQuota < 0 {
		writeErr(w, 400, "token_quota must be >= 0")
		return
	}
	ak, err := a.Store.CreateAccessKey(r.Context(), req.Label, req.Key)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if expires != nil {
		if err := a.Store.SetAccessKeyExpiresAt(r.Context(), ak.ID, expires); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		ak.ExpiresAt = expires
	}
	if req.TokenQuota != nil {
		if err := a.Store.SetAccessKeyTokenQuota(r.Context(), ak.ID, *req.TokenQuota); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		ak.TokenQuota = *req.TokenQuota
	}
	if m := store.NormalizeAllowedModels(req.AllowedModels); m != "" {
		if err := a.Store.SetAccessKeyAllowedModels(r.Context(), ak.ID, m); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		ak.AllowedModels = m
	}
	// full key only in this response
	noStore(w)
	writeJSON(w, 200, ak)
}

type patchAccessKeyReq struct {
	Label           *string `json:"label"`
	Enabled         *bool   `json:"enabled"`
	RateLimitPerMin *int    `json:"rate_limit_per_min"`
	ExpiresAt       *string `json:"expires_at"` // "" clears the expiry
	TokenQuota      *int64  `json:"token_quota"`
	AllowedModels   *string `json:"allowed_models"`
	TokensUsed      *int64  `json:"tokens_used"` // only 0 accepted: explicit usage reset
}

func (a *API) patchAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req patchAccessKeyReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if req.Label != nil {
		if err := a.Store.UpdateAccessKeyLabel(r.Context(), id, *req.Label); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.Enabled != nil {
		if err := a.Store.SetAccessKeyEnabled(r.Context(), id, *req.Enabled); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.RateLimitPerMin != nil {
		if err := a.Store.SetAccessKeyRateLimit(r.Context(), id, *req.RateLimitPerMin); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.ExpiresAt != nil {
		expires, err := parseExpiresAt(*req.ExpiresAt)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if err := a.Store.SetAccessKeyExpiresAt(r.Context(), id, expires); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.TokenQuota != nil {
		if err := a.Store.SetAccessKeyTokenQuota(r.Context(), id, *req.TokenQuota); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.AllowedModels != nil {
		if err := a.Store.SetAccessKeyAllowedModels(r.Context(), id, *req.AllowedModels); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.TokensUsed != nil {
		if *req.TokensUsed != 0 {
			writeErr(w, 400, "tokens_used can only be reset to 0")
			return
		}
		if err := a.Store.ResetAccessKeyTokensUsed(r.Context(), id); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *API) deleteAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteAccessKey(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
