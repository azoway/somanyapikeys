package admin

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/azoway/somanyapikeys/internal/store"
)

func (a *API) listEndpoints(w http.ResponseWriter, r *http.Request) {
	eps, err := a.Store.ListEndpoints(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if eps == nil {
		eps = []store.Endpoint{}
	}
	writeJSON(w, 200, map[string]any{"items": eps})
}

type endpointCreateReq struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
}

func (a *API) createEndpoint(w http.ResponseWriter, r *http.Request) {
	var req endpointCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	ep, err := a.Store.CreateEndpoint(r.Context(), req.Name, req.BaseURL)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, ep)
}

type endpointPatchReq struct {
	Name    *string `json:"name"`
	Enabled *bool   `json:"enabled"`
}

func (a *API) patchEndpoint(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req endpointPatchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateEndpoint(r.Context(), id, req.Name, req.Enabled); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ep, err := a.Store.GetEndpoint(r.Context(), id)
	if err != nil || ep == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, ep)
}

func (a *API) deleteEndpoint(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteEndpoint(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
