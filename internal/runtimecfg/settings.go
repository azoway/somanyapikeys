// Package runtimecfg owns the settings that live in the DB and can be changed
// at runtime from the dashboard. Boot restore and the admin PUT handler share
// this one implementation so meta keys, bounds, and parsing cannot drift apart.
package runtimecfg

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/store"
)

// Meta keys. These strings are the persistence contract; nothing outside this
// package should spell them.
const (
	KeyProbeEnabled       = "probe_enabled"
	KeyProbeAutoDisable   = "probe_auto_disable"
	KeyProbeInterval      = "probe_interval"
	KeyProbeSmart         = "probe_smart"
	KeyLogCleanupEnabled  = "log_cleanup_enabled"
	KeyLogCleanupInterval = "log_cleanup_interval"
	KeyLogKeepRequest     = "log_keep_request"
	KeyLogKeepSchedule    = "log_keep_schedule"
	KeyLogCleanupLastAt   = "log_cleanup_last_at"
	KeyWebhookEnabled     = "webhook_enabled"
	KeyWebhookURL         = "webhook_url"
	KeyWebhookFormat      = "webhook_format"
)

// Bounds accepted for runtime settings, enforced identically on boot restore
// and on admin writes.
const (
	ProbeIntervalMin = time.Minute
	ProbeIntervalMax = 365 * 24 * time.Hour

	LogCleanupIntervalMin = time.Minute
	LogCleanupIntervalMax = 24 * time.Hour

	LogKeepRequestMin  = 100
	LogKeepRequestMax  = 1_000_000
	LogKeepScheduleMin = 100
	LogKeepScheduleMax = 3_000_000
)

// Manager applies runtime settings to the live workers and persists them.
type Manager struct {
	Store    *store.Store
	Probe    *probe.Worker
	Pool     *keypool.Pool
	LogClean *logclean.Worker
	Notify   *notify.Notifier
	Cfg      *config.Config

	// mu serializes Apply: the keep values are read from the live workers and
	// written back (read-modify-write), and persist-then-apply ordering must
	// not interleave between two calls or DB and live state diverge. Callers
	// must therefore share one Manager instance across concurrent writes.
	mu sync.Mutex
}

// Patch is a partial update; nil fields are left unchanged.
type Patch struct {
	ProbeEnabled       *bool
	ProbeAutoDisable   *bool
	ProbeInterval      *string
	ProbeSmart         *bool
	LogCleanupEnabled  *bool
	LogCleanupInterval *string
	LogKeepRequest     *int
	LogKeepSchedule    *int
	WebhookEnabled     *bool
	WebhookURL         *string
	WebhookFormat      *string
}

// ValidationError marks a rejected patch value (maps to HTTP 400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// Restore seeds the live workers from env defaults, then lets stored settings
// override them. Called once at boot before serving.
func (m *Manager) Restore(ctx context.Context) {
	if m == nil || m.Store == nil {
		return
	}
	if m.Probe != nil {
		m.Probe.SetEnabled(m.Cfg.ProbeEnabled)
		m.Probe.SetSmart(m.Cfg.ProbeSmart)
		m.Probe.SetInterval(m.Cfg.ProbeInterval)
	}
	if m.Pool != nil {
		m.Pool.SetAutoDisable(m.Cfg.ProbeAutoDisable)
	}
	if m.LogClean != nil {
		m.LogClean.SetKeep(m.Cfg.LogKeepRequest, m.Cfg.LogKeepSchedule)
		m.LogClean.SetInterval(m.Cfg.LogCleanupInterval)
		m.LogClean.SetEnabled(m.Cfg.LogCleanupEnabled)
	}

	if m.Probe != nil {
		if v, ok := m.boolMeta(ctx, KeyProbeEnabled); ok {
			m.Probe.SetEnabled(v)
		}
		if v, ok := m.boolMeta(ctx, KeyProbeSmart); ok {
			m.Probe.SetSmart(v)
		}
		if v, _ := m.Store.GetMeta(ctx, KeyProbeInterval); v != "" {
			if d, err := parseDuration(v, ProbeIntervalMin, ProbeIntervalMax); err == nil {
				m.Probe.SetInterval(d)
			}
		}
	}
	if m.Pool != nil {
		if v, ok := m.boolMeta(ctx, KeyProbeAutoDisable); ok {
			m.Pool.SetAutoDisable(v)
		}
	}
	if m.Notify != nil {
		if m.Cfg != nil {
			m.Notify.SetFormat(normalizeFormat(m.Cfg.WebhookFormat))
			m.Notify.SetURL(m.Cfg.WebhookURL)
			m.Notify.SetEnabled(m.Cfg.WebhookEnabled)
		}
		// Stored URL is applied without re-validating: boot may run offline
		// (DNS check would fail closed) and the guarded outbound HTTP client
		// enforces the private-network policy again at dial time anyway.
		if v, _ := m.Store.GetMeta(ctx, KeyWebhookFormat); v != "" && notify.ValidFormat(v) {
			m.Notify.SetFormat(v)
		}
		if v, _ := m.Store.GetMeta(ctx, KeyWebhookURL); v != "" {
			m.Notify.SetURL(v)
		}
		if v, ok := m.boolMeta(ctx, KeyWebhookEnabled); ok {
			m.Notify.SetEnabled(v)
		}
	}
	if m.LogClean == nil {
		return
	}
	if v, ok := m.boolMeta(ctx, KeyLogCleanupEnabled); ok {
		m.LogClean.SetEnabled(v)
	}
	if v, _ := m.Store.GetMeta(ctx, KeyLogCleanupInterval); v != "" {
		if d, err := parseDuration(v, LogCleanupIntervalMin, LogCleanupIntervalMax); err == nil {
			m.LogClean.SetInterval(d)
		}
	}
	keepReq, keepSched := m.LogClean.KeepRequest(), m.LogClean.KeepSchedule()
	if v, _ := m.Store.GetMeta(ctx, KeyLogKeepRequest); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= LogKeepRequestMin && n <= LogKeepRequestMax {
			keepReq = n
		}
	}
	if v, _ := m.Store.GetMeta(ctx, KeyLogKeepSchedule); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= LogKeepScheduleMin && n <= LogKeepScheduleMax {
			keepSched = n
		}
	}
	m.LogClean.SetKeep(keepReq, keepSched)
	if v, _ := m.Store.GetMeta(ctx, KeyLogCleanupLastAt); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			m.LogClean.SeedLastRunAt(t)
		}
	}
}

// Apply validates a patch, applies it to the live workers, and persists it.
// A *ValidationError means nothing was applied.
func (m *Manager) Apply(ctx context.Context, p Patch) error {
	if m == nil || m.Store == nil {
		return invalid("settings unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Validate everything before touching live state so a rejected field
	// cannot leave the workers half-updated.
	var probeInterval, logInterval time.Duration
	if p.ProbeInterval != nil {
		d, err := parseDuration(*p.ProbeInterval, ProbeIntervalMin, ProbeIntervalMax)
		if err != nil {
			return invalid("invalid probe_interval: %s (use Go duration like 5m, 30m, 1h, 7d; range %s–%s)",
				err, ProbeIntervalMin, ProbeIntervalMax)
		}
		probeInterval = d
	}
	if p.LogCleanupInterval != nil {
		d, err := parseDuration(*p.LogCleanupInterval, LogCleanupIntervalMin, LogCleanupIntervalMax)
		if err != nil {
			return invalid("invalid log_cleanup_interval: %s (range %s–%s)",
				err, LogCleanupIntervalMin, LogCleanupIntervalMax)
		}
		logInterval = d
	}
	if p.LogKeepRequest != nil && (*p.LogKeepRequest < LogKeepRequestMin || *p.LogKeepRequest > LogKeepRequestMax) {
		return invalid("log_keep_request must be %d–%d", LogKeepRequestMin, LogKeepRequestMax)
	}
	if p.LogKeepSchedule != nil && (*p.LogKeepSchedule < LogKeepScheduleMin || *p.LogKeepSchedule > LogKeepScheduleMax) {
		return invalid("log_keep_schedule must be %d–%d", LogKeepScheduleMin, LogKeepScheduleMax)
	}
	var webhookURL, webhookFormat string
	if m.Notify != nil {
		if p.WebhookFormat != nil {
			webhookFormat = strings.TrimSpace(*p.WebhookFormat)
			if !notify.ValidFormat(webhookFormat) {
				return invalid("webhook_format must be one of: %s", strings.Join(notify.Formats, ", "))
			}
		}
		if p.WebhookURL != nil {
			webhookURL = strings.TrimSpace(*p.WebhookURL)
			// Empty clears the webhook; a set URL obeys the same shape and
			// private-network (SSRF) policy as upstream endpoint URLs.
			if webhookURL != "" {
				allowPrivate := m.Cfg != nil && m.Cfg.AllowPrivateEndpoints
				if _, err := store.ValidateEndpointURL(ctx, webhookURL, allowPrivate); err != nil {
					return invalid("invalid webhook_url: %s", err)
				}
			}
		}
		// The telegram format needs chat_id in the URL query (the Bot API body
		// carries it); check the effective URL+format pair, whichever side of
		// it this patch changes.
		effURL, effFormat := m.Notify.URL(), m.Notify.Format()
		if p.WebhookURL != nil {
			effURL = webhookURL
		}
		if p.WebhookFormat != nil {
			effFormat = webhookFormat
		}
		if (p.WebhookURL != nil || p.WebhookFormat != nil) &&
			effFormat == notify.FormatTelegram && effURL != "" {
			if err := notify.ValidateTelegramURL(effURL); err != nil {
				return invalid("invalid webhook_url: %s", err)
			}
		}
	}

	// Persist first, in one transaction, then mutate live workers. A failed
	// write therefore reports an error with nothing applied, instead of a 200
	// whose setting silently reverts on the next restart.
	meta := map[string]string{}
	var apply []func()

	if p.ProbeEnabled != nil && m.Probe != nil {
		v := *p.ProbeEnabled
		meta[KeyProbeEnabled] = strconv.FormatBool(v)
		apply = append(apply, func() { m.Probe.SetEnabled(v) })
	}
	if p.ProbeAutoDisable != nil && m.Pool != nil {
		v := *p.ProbeAutoDisable
		meta[KeyProbeAutoDisable] = strconv.FormatBool(v)
		apply = append(apply, func() { m.Pool.SetAutoDisable(v) })
	}
	if p.ProbeSmart != nil && m.Probe != nil {
		v := *p.ProbeSmart
		meta[KeyProbeSmart] = strconv.FormatBool(v)
		apply = append(apply, func() { m.Probe.SetSmart(v) })
	}
	if p.ProbeInterval != nil && m.Probe != nil {
		meta[KeyProbeInterval] = probeInterval.String()
		apply = append(apply, func() { m.Probe.SetInterval(probeInterval) })
	}

	if m.LogClean != nil {
		if p.LogCleanupEnabled != nil {
			v := *p.LogCleanupEnabled
			meta[KeyLogCleanupEnabled] = strconv.FormatBool(v)
			apply = append(apply, func() { m.LogClean.SetEnabled(v) })
		}
		if p.LogCleanupInterval != nil {
			meta[KeyLogCleanupInterval] = logInterval.String()
			apply = append(apply, func() { m.LogClean.SetInterval(logInterval) })
		}
		if p.LogKeepRequest != nil || p.LogKeepSchedule != nil {
			keepReq, keepSched := m.LogClean.KeepRequest(), m.LogClean.KeepSchedule()
			if p.LogKeepRequest != nil {
				keepReq = *p.LogKeepRequest
			}
			if p.LogKeepSchedule != nil {
				keepSched = *p.LogKeepSchedule
			}
			// Both values are already inside SetKeep's clamp range: explicit ones
			// passed validation above, inherited ones come from the worker.
			meta[KeyLogKeepRequest] = strconv.Itoa(keepReq)
			meta[KeyLogKeepSchedule] = strconv.Itoa(keepSched)
			apply = append(apply, func() { m.LogClean.SetKeep(keepReq, keepSched) })
		}
	}

	if m.Notify != nil {
		if p.WebhookEnabled != nil {
			v := *p.WebhookEnabled
			meta[KeyWebhookEnabled] = strconv.FormatBool(v)
			apply = append(apply, func() { m.Notify.SetEnabled(v) })
		}
		if p.WebhookURL != nil {
			meta[KeyWebhookURL] = webhookURL
			apply = append(apply, func() { m.Notify.SetURL(webhookURL) })
		}
		if p.WebhookFormat != nil {
			meta[KeyWebhookFormat] = webhookFormat
			apply = append(apply, func() { m.Notify.SetFormat(webhookFormat) })
		}
	}

	if err := m.Store.SetMetaMulti(ctx, meta); err != nil {
		return fmt.Errorf("persist settings: %w", err)
	}
	for _, fn := range apply {
		fn()
	}
	return nil
}

// ExportableKeys are the settings included in a config backup: everything this
// package persists except last-run bookkeeping (runtime state, not config).
func ExportableKeys() []string {
	return []string{
		KeyProbeEnabled, KeyProbeAutoDisable, KeyProbeInterval, KeyProbeSmart,
		KeyLogCleanupEnabled, KeyLogCleanupInterval, KeyLogKeepRequest, KeyLogKeepSchedule,
		KeyWebhookEnabled, KeyWebhookURL, KeyWebhookFormat,
	}
}

// ExportSettings returns the persisted runtime settings (stored-format strings)
// for a config backup. Keys the operator never changed are absent.
func (m *Manager) ExportSettings(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range ExportableKeys() {
		v, err := m.Store.GetMeta(ctx, k)
		if err != nil {
			return nil, err
		}
		if v != "" {
			out[k] = v
		}
	}
	return out, nil
}

// ImportSettings applies a backup's settings snapshot one key at a time
// through the same Apply validation, so a single bad value is rejected (and
// reported) without failing the rest. Unknown keys are rejected by name.
// Returned maps: applied key → stored value, rejected key → reason.
func (m *Manager) ImportSettings(ctx context.Context, settings map[string]string) (applied map[string]string, rejected map[string]string) {
	applied = map[string]string{}
	rejected = map[string]string{}
	// Iterate the known-key list (stable order) rather than the input map.
	known := map[string]bool{}
	for _, k := range ExportableKeys() {
		known[k] = true
	}
	for k := range settings {
		if !known[k] {
			rejected[k] = "unknown setting"
		}
	}
	for _, k := range ExportableKeys() {
		v, ok := settings[k]
		if !ok {
			continue
		}
		p, err := patchForKey(k, v)
		if err != nil {
			rejected[k] = err.Error()
			continue
		}
		if err := m.Apply(ctx, p); err != nil {
			rejected[k] = err.Error()
			continue
		}
		applied[k] = v
	}
	return applied, rejected
}

// patchForKey builds a single-field Patch from a stored-format value.
func patchForKey(key, value string) (Patch, error) {
	boolVal := func() (*bool, error) {
		switch value {
		case "true", "1":
			v := true
			return &v, nil
		case "false", "0":
			v := false
			return &v, nil
		default:
			return nil, fmt.Errorf("must be true or false")
		}
	}
	intVal := func() (*int, error) {
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("must be an integer")
		}
		return &n, nil
	}
	switch key {
	case KeyProbeEnabled:
		v, err := boolVal()
		return Patch{ProbeEnabled: v}, err
	case KeyProbeAutoDisable:
		v, err := boolVal()
		return Patch{ProbeAutoDisable: v}, err
	case KeyProbeSmart:
		v, err := boolVal()
		return Patch{ProbeSmart: v}, err
	case KeyProbeInterval:
		return Patch{ProbeInterval: &value}, nil
	case KeyLogCleanupEnabled:
		v, err := boolVal()
		return Patch{LogCleanupEnabled: v}, err
	case KeyLogCleanupInterval:
		return Patch{LogCleanupInterval: &value}, nil
	case KeyLogKeepRequest:
		v, err := intVal()
		return Patch{LogKeepRequest: v}, err
	case KeyLogKeepSchedule:
		v, err := intVal()
		return Patch{LogKeepSchedule: v}, err
	case KeyWebhookEnabled:
		v, err := boolVal()
		return Patch{WebhookEnabled: v}, err
	case KeyWebhookURL:
		return Patch{WebhookURL: &value}, nil
	case KeyWebhookFormat:
		return Patch{WebhookFormat: &value}, nil
	default:
		return Patch{}, fmt.Errorf("unknown setting")
	}
}

func (m *Manager) boolMeta(ctx context.Context, key string) (bool, bool) {
	v, _ := m.Store.GetMeta(ctx, key)
	switch v {
	case "":
		return false, false
	case "true", "1":
		return true, true
	default:
		return false, true
	}
}

// normalizeFormat maps an unset/unknown env WEBHOOK_FORMAT to generic so a
// typo degrades to a working webhook instead of a silently dead one.
func normalizeFormat(f string) string {
	f = strings.TrimSpace(f)
	if !notify.ValidFormat(f) {
		return notify.FormatGeneric
	}
	return f
}

// parseDuration accepts the flexible forms the dashboard offers (including the
// "7d" day unit) and enforces the bounds shared with boot restore.
func parseDuration(s string, min, max time.Duration) (time.Duration, error) {
	d, err := config.ParseFlexibleDuration(s)
	if err != nil {
		return 0, err
	}
	if d < min {
		return 0, fmt.Errorf("minimum is %s", min)
	}
	if d > max {
		return 0, fmt.Errorf("maximum is %s", max)
	}
	return d, nil
}
