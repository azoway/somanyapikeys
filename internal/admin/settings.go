package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/runtimecfg"
)

func (a *API) getSettings(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"probe_enabled":        a.Probe.Enabled(),
		"probe_auto_disable":   a.Pool.AutoDisable(),
		"probe_interval":       a.Probe.Interval().String(),
		"probe_concurrency":    a.Config.ProbeConcurrency,
		"probe_running":        a.Probe.Running(),
		"probe_smart":          a.Probe.Smart(),
		"stream_include_usage": a.Config.StreamIncludeUsage,
	}
	if a.LogClean != nil {
		out["log_cleanup_enabled"] = a.LogClean.Enabled()
		out["log_cleanup_interval"] = a.LogClean.Interval().String()
		out["log_keep_request"] = a.LogClean.KeepRequest()
		out["log_keep_schedule"] = a.LogClean.KeepSchedule()
		out["log_cleanup_running"] = a.LogClean.Running()
		if t := a.LogClean.LastRunAt(); t != nil {
			out["log_cleanup_last_at"] = t.Format(time.RFC3339)
		} else if v, _ := a.Store.GetMeta(r.Context(), "log_cleanup_last_at"); v != "" {
			out["log_cleanup_last_at"] = v
		}
		delR, delS := a.LogClean.LastDeleted()
		out["log_cleanup_last_deleted_request"] = delR
		out["log_cleanup_last_deleted_schedule"] = delS
	}
	if reqN, schedN, err := a.Store.LogCounts(r.Context()); err == nil {
		out["log_request_count"] = reqN
		out["log_schedule_count"] = schedN
	}
	if a.Notify != nil {
		out["webhook_enabled"] = a.Notify.Enabled()
		out["webhook_url"] = a.Notify.URL()
		out["webhook_format"] = a.Notify.Format()
	}
	writeJSON(w, 200, out)
}

type settingsReq struct {
	ProbeEnabled       *bool   `json:"probe_enabled"`
	ProbeAutoDisable   *bool   `json:"probe_auto_disable"`
	ProbeInterval      *string `json:"probe_interval"`
	ProbeSmart         *bool   `json:"probe_smart"`
	LogCleanupEnabled  *bool   `json:"log_cleanup_enabled"`
	LogCleanupInterval *string `json:"log_cleanup_interval"`
	LogKeepRequest     *int    `json:"log_keep_request"`
	LogKeepSchedule    *int    `json:"log_keep_schedule"`
	WebhookEnabled     *bool   `json:"webhook_enabled"`
	WebhookURL         *string `json:"webhook_url"`
	WebhookFormat      *string `json:"webhook_format"`
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	patch := runtimecfg.Patch{
		ProbeEnabled:       req.ProbeEnabled,
		ProbeAutoDisable:   req.ProbeAutoDisable,
		ProbeInterval:      req.ProbeInterval,
		ProbeSmart:         req.ProbeSmart,
		LogCleanupEnabled:  req.LogCleanupEnabled,
		LogCleanupInterval: req.LogCleanupInterval,
		LogKeepRequest:     req.LogKeepRequest,
		LogKeepSchedule:    req.LogKeepSchedule,
		WebhookEnabled:     req.WebhookEnabled,
		WebhookURL:         req.WebhookURL,
		WebhookFormat:      req.WebhookFormat,
	}
	if err := a.runtime().Apply(r.Context(), patch); err != nil {
		var ve *runtimecfg.ValidationError
		if errors.As(err, &ve) {
			writeErr(w, 400, ve.Msg)
			return
		}
		// Generic body: the raw error can carry SQLite internals.
		a.log().Error("persist settings", "err", err)
		writeErr(w, 500, "failed to persist settings")
		return
	}
	a.getSettings(w, r)
}

// testWebhook fires one synchronous test event with the currently applied
// URL/format (save first, then test). Bypasses the enabled flag and the
// dedupe cooldown so the button works during configuration.
func (a *API) testWebhook(w http.ResponseWriter, r *http.Request) {
	if a.Notify == nil {
		writeErr(w, 503, "webhook notifier unavailable")
		return
	}
	if err := a.Notify.Test(r.Context()); err != nil {
		if errors.Is(err, notify.ErrNotConfigured) {
			writeErr(w, 400, err.Error())
			return
		}
		// Body may echo upstream details; keep it terse but actionable.
		writeErr(w, 502, "webhook test failed: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
