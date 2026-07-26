package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/azoway/somanyapikeys/internal/modelsync"
	"github.com/azoway/somanyapikeys/internal/store"
)

func (a *API) listDiscoveredModels(w http.ResponseWriter, r *http.Request) {
	var epID int64
	if v := r.URL.Query().Get("endpoint_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeErr(w, 400, "bad endpoint_id")
			return
		}
		epID = id
	}
	items, err := a.Store.ListDiscoveredModels(r.Context(), epID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.DiscoveredModel{}
	}
	total, _ := a.Store.CountDiscoveredModels(r.Context(), epID)
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

type discoverReq struct {
	EndpointID *int64 `json:"endpoint_id"`
	All        bool   `json:"all"`
}

func (a *API) discoverModels(w http.ResponseWriter, r *http.Request) {
	if a.ModelSync == nil {
		writeErr(w, 503, "model discovery not available")
		return
	}
	var req discoverReq
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.All || req.EndpointID == nil {
		results, err := a.ModelSync.DiscoverAll(r.Context())
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if results == nil {
			results = []modelsync.DiscoverResult{}
		}
		ok := 0
		for _, x := range results {
			if x.Error == "" {
				ok++
			}
		}
		writeJSON(w, 200, map[string]any{"results": results, "endpoints_ok": ok, "endpoints_total": len(results)})
		return
	}
	res, err := a.ModelSync.DiscoverEndpoint(r.Context(), *req.EndpointID)
	if err != nil {
		// still return partial result with error for UI
		if res != nil {
			writeJSON(w, 200, map[string]any{"results": []any{res}, "endpoints_ok": 0, "endpoints_total": 1})
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"results": []any{res}, "endpoints_ok": 1, "endpoints_total": 1})
}

func (a *API) listModelMaps(w http.ResponseWriter, r *http.Request) {
	items, err := a.Store.ListModelMaps(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.ModelMap{}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

type modelMapCreateReq struct {
	ClientModel string `json:"client_model"`
	TargetModel string `json:"target_model"`
	EndpointID  int64  `json:"endpoint_id"`
	Note        string `json:"note"`
}

func (a *API) createModelMap(w http.ResponseWriter, r *http.Request) {
	var req modelMapCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	m, err := a.Store.CreateModelMap(r.Context(), req.ClientModel, req.TargetModel, req.EndpointID, req.Note)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, m)
}

type modelMapImportReq struct {
	// Items for structured import
	Items []store.ModelMapImportItem `json:"items"`
	// Or text lines: client_model,target_model[,endpoint_id][,note]
	Text string `json:"text"`
}

func (a *API) importModelMaps(w http.ResponseWriter, r *http.Request) {
	var req modelMapImportReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	items := req.Items
	if len(items) == 0 && strings.TrimSpace(req.Text) != "" {
		// CSV lines: do NOT use splitLines (it splits on commas for key paste).
		raw := strings.ReplaceAll(req.Text, "\r\n", "\n")
		raw = strings.ReplaceAll(raw, "\r", "\n")
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 2 {
				continue
			}
			it := store.ModelMapImportItem{
				ClientModel: strings.TrimSpace(parts[0]),
				TargetModel: strings.TrimSpace(parts[1]),
			}
			if len(parts) >= 3 {
				if id, err := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64); err == nil {
					it.EndpointID = id
				} else {
					it.Note = strings.TrimSpace(parts[2])
				}
			}
			if len(parts) >= 4 {
				it.Note = strings.TrimSpace(strings.Join(parts[3:], ","))
			}
			items = append(items, it)
		}
	}
	res, err := a.Store.ImportModelMaps(r.Context(), items)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

type modelMapPatchReq struct {
	TargetModel *string `json:"target_model"`
	EndpointID  *int64  `json:"endpoint_id"`
	Enabled     *bool   `json:"enabled"`
	Note        *string `json:"note"`
}

func (a *API) patchModelMap(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req modelMapPatchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateModelMap(r.Context(), id, req.TargetModel, req.EndpointID, req.Enabled, req.Note); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	m, err := a.Store.GetModelMap(r.Context(), id)
	if err != nil || m == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, m)
}

func (a *API) deleteModelMap(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteModelMap(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
