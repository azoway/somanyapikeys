package admin

import (
	"net/http"
	"strconv"

	"github.com/azoway/somanyapikeys/internal/store"
)

// usageSeries serves GET /admin/api/usage/series?days=30 — one zero-filled
// row per UTC day for the dashboard chart.
func (a *API) usageSeries(w http.ResponseWriter, r *http.Request) {
	days := parseUsageDays(r)
	items, err := a.Store.DailyUsageSeries(r.Context(), days)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.DailyUsageSeries{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "days": days})
}

// usageDaily serves GET /admin/api/usage/daily?days=&model=&endpoint_id=&access_key_id=
// — raw day × model × endpoint × access-key buckets.
func (a *API) usageDaily(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.DailyUsageFilter{
		Days:  parseUsageDays(r),
		Model: q.Get("model"),
	}
	if v := q.Get("endpoint_id"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.EndpointID = &id
		}
	}
	if v := q.Get("access_key_id"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.AccessKeyID = &id
		}
	}
	items, err := a.Store.ListDailyUsage(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.DailyUsage{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "days": f.Days})
}

// parseUsageDays clamps ?days= to [1, 366], defaulting to 30.
func parseUsageDays(r *http.Request) int {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = 30
	}
	if days > 366 {
		days = 366
	}
	return days
}
