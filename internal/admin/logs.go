package admin

import (
	"net/http"
	"strconv"

	"github.com/azoway/somanyapikeys/internal/store"
)

func (a *API) listRequestLogs(w http.ResponseWriter, r *http.Request) {
	f := parseLogFilter(r)
	items, total, err := a.Store.ListRequestLogs(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.RequestLog{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": f.Offset, "limit": f.Limit})
}

func (a *API) listScheduleLogs(w http.ResponseWriter, r *http.Request) {
	f := parseLogFilter(r)
	items, total, err := a.Store.ListScheduleLogs(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.ScheduleLog{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": f.Offset, "limit": f.Limit})
}

func (a *API) runLogCleanup(w http.ResponseWriter, r *http.Request) {
	if a.LogClean == nil {
		writeErr(w, 503, "log cleanup not available")
		return
	}
	res, err := a.LogClean.Run(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if res == nil {
		writeJSON(w, 200, map[string]any{"ok": true, "message": "cleanup already running"})
		return
	}
	writeJSON(w, 200, res)
}

func parseLogFilter(r *http.Request) store.LogFilter {
	q := r.URL.Query()
	f := store.LogFilter{RequestID: q.Get("request_id")}
	if kid := q.Get("key_id"); kid != "" {
		if id, err := strconv.ParseInt(kid, 10, 64); err == nil {
			f.KeyID = &id
		}
	}
	if akid := q.Get("access_key_id"); akid != "" {
		if id, err := strconv.ParseInt(akid, 10, 64); err == nil {
			f.AccessKeyID = &id
		}
	}
	if s := q.Get("success"); s == "true" || s == "1" {
		v := true
		f.Success = &v
	} else if s == "false" || s == "0" {
		v := false
		f.Success = &v
	}
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f.Limit == 0 {
		f.Limit = 50
	}
	return f
}
