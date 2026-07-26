package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/store"
)

func (a *API) listKeys(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.KeyFilter{
		Status: q.Get("status"),
		Query:  q.Get("q"),
	}
	if e := q.Get("enabled"); e == "true" || e == "1" {
		v := true
		f.Enabled = &v
	} else if e == "false" || e == "0" {
		v := false
		f.Enabled = &v
	}
	if ep := q.Get("endpoint_id"); ep != "" {
		if id, err := strconv.ParseInt(ep, 10, 64); err == nil {
			f.EndpointID = &id
		}
	}
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f.Limit == 0 {
		f.Limit = 50
	}
	keys, total, err := a.Store.ListKeys(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if keys == nil {
		keys = []store.APIKey{}
	}
	writeJSON(w, 200, map[string]any{
		"items":  keys,
		"total":  total,
		"offset": f.Offset,
		"limit":  f.Limit,
	})
}

type importReq struct {
	Keys       string   `json:"keys"`
	Label      string   `json:"label"`
	Lines      []string `json:"lines"`
	EndpointID int64    `json:"endpoint_id"`
	Priority   *int     `json:"priority"`
}

func (a *API) importKeys(w http.ResponseWriter, r *http.Request) {
	var req importReq
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, 400, "invalid json: "+err.Error())
			return
		}
	} else {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		req.Keys = string(b)
	}
	var lines []string
	if len(req.Lines) > 0 {
		lines = req.Lines
	} else {
		lines = splitLines(req.Keys)
	}
	prio := 100
	if req.Priority != nil {
		prio = *req.Priority
	}
	res, err := a.Store.ImportKeys(r.Context(), store.ImportOpts{
		Keys:       lines,
		Label:      req.Label,
		EndpointID: req.EndpointID,
		Priority:   prio,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (a *API) exportKeys(w http.ResponseWriter, r *http.Request) {
	onlyEnabled := r.URL.Query().Get("enabled") == "1" || r.URL.Query().Get("enabled") == "true"
	keys, err := a.Store.ExportKeys(r.Context(), onlyEnabled)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// Bulk plaintext disclosure of the whole pool: the highest-impact admin
	// action, so it is audited like the single-key reveals next to it.
	_ = a.Store.InsertAdminAudit(r.Context(), "keys_export", "api_keys", 0,
		"count="+strconv.Itoa(len(keys))+" only_enabled="+strconv.FormatBool(onlyEnabled))
	noStore(w)
	format := r.URL.Query().Get("format")
	if format == "json" {
		writeJSON(w, 200, map[string]any{"keys": keys, "count": len(keys)})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=apikeys.txt")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(strings.Join(keys, "\n")))
	if len(keys) > 0 {
		_, _ = w.Write([]byte("\n"))
	}
}

type batchReq struct {
	Action string  `json:"action"`
	IDs    []int64 `json:"ids"`
	Status string  `json:"status"`
}

func (a *API) batchKeys(w http.ResponseWriter, r *http.Request) {
	var req batchReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	var n int64
	var err error
	switch req.Action {
	case "enable":
		n, err = a.Store.SetEnabled(r.Context(), req.IDs, true)
	case "disable":
		n, err = a.Store.SetEnabled(r.Context(), req.IDs, false)
	case "delete":
		n, err = a.Store.DeleteKeys(r.Context(), req.IDs)
	case "enable_status":
		n, err = a.Store.SetEnabledByFilter(r.Context(), req.Status, true)
	case "disable_status":
		n, err = a.Store.SetEnabledByFilter(r.Context(), req.Status, false)
	case "delete_status":
		n, err = a.Store.DeleteByStatus(r.Context(), req.Status)
	default:
		writeErr(w, 400, "unknown action")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, store.BatchResult{Affected: n})
}

type patchReq struct {
	Label       *string `json:"label"`
	Enabled     *bool   `json:"enabled"`
	Priority    *int    `json:"priority"`
	EndpointID  *int64  `json:"endpoint_id"`
	MaxInflight *int    `json:"max_inflight"`
}

func (a *API) patchKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req patchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateKey(r.Context(), id, req.Label, req.Enabled, req.Priority, req.EndpointID); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.MaxInflight != nil {
		if err := a.Store.SetKeyMaxInflight(r.Context(), id, *req.MaxInflight); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	k, err := a.Store.GetKey(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if k == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, k.Public())
}

func (a *API) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	n, err := a.Store.DeleteKeys(r.Context(), []int64{id})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, store.BatchResult{Affected: n})
}

type probeReq struct {
	IDs []int64 `json:"ids"`
	All bool    `json:"all"`
}

func (a *API) probe(w http.ResponseWriter, r *http.Request) {
	var req probeReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	var (
		res *probe.RunResult
		err error
	)
	if len(req.IDs) > 0 {
		res, err = a.Probe.RunIDs(r.Context(), req.IDs)
	} else {
		res, err = a.Probe.RunAll(r.Context())
	}
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

type keyTestReq struct {
	Model        string `json:"model"`
	Message      string `json:"message"`
	MaxTokens    int    `json:"max_tokens"`
	UpdateStatus *bool  `json:"update_status"`
}

// testKey runs an interactive chat/completions against one key and returns the full response.
func (a *API) testKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req keyTestReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && err != io.EOF {
		writeErr(w, 400, "invalid json")
		return
	}
	update := true
	if req.UpdateStatus != nil {
		update = *req.UpdateStatus
	}
	// Apply model mapping if client-facing name is configured.
	model := strings.TrimSpace(req.Model)
	if model != "" {
		k, err := a.Store.GetKey(r.Context(), id)
		if err == nil && k != nil {
			if target, err := a.Store.ResolveModelMap(r.Context(), model, k.EndpointID); err == nil && target != "" {
				model = target
			}
		}
	}
	res, err := a.Probe.ChatTest(r.Context(), id, probe.ChatTestOpts{
		Model:        model,
		Message:      req.Message,
		MaxTokens:    req.MaxTokens,
		UpdateStatus: update,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}
