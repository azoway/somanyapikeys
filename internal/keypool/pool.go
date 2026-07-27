package keypool

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/store"
)

type Config struct {
	RateLimitCooldown   time.Duration
	ServerErrorCooldown time.Duration
	InvalidCooldown     time.Duration
	// CapacityCooldown is used for upstream worker/capacity saturation
	// (e.g. NVIDIA "Worker local total request limit"). Short by design:
	// slots free quickly and parking all keys hurts more than it helps.
	CapacityCooldown   time.Duration
	AutoDisableInvalid bool
}

type Pool struct {
	store *store.Store
	cfg   Config
	rr    atomic.Uint64
	// notify is optional (nil-safe on every call); set via SetNotifier at wiring time.
	notify *notify.Notifier
}

func New(st *store.Store, cfg Config) *Pool {
	return &Pool{store: st, cfg: cfg}
}

// SetNotifier attaches the webhook notifier for key auto-disable alerts.
// Called once at assembly before serving; nil disables notifications.
func (p *Pool) SetNotifier(n *notify.Notifier) {
	p.notify = n
}

func (p *Pool) SetAutoDisable(v bool) {
	p.cfg.AutoDisableInvalid = v
}

func (p *Pool) AutoDisable() bool {
	return p.cfg.AutoDisableInvalid
}

// NextCandidates returns up to n keys ordered by priority (desc), with fair
// rotation only within the same priority+status band (see NextCandidatesForModel).
func (p *Pool) NextCandidates(ctx context.Context, n int) ([]store.APIKey, error) {
	return p.NextCandidatesForModel(ctx, n, "")
}

// statusRank matches PickCandidatesForModel's status CASE so RR never promotes
// a rate_limited/error key ahead of a valid peer in the same priority.
func statusRank(status string) int {
	switch status {
	case store.StatusValid:
		return 0
	case store.StatusUnknown:
		return 1
	case store.StatusRateLimited:
		return 2
	case store.StatusError:
		return 3
	default:
		return 4
	}
}

// NextCandidatesForModel prefers keys whose endpoint can serve clientModel (discovery / maps).
//
// SQL already ranks by priority → model affinity → status → Laplace success rate.
// Fairness RR only rotates true ties (same priority, status rank, and success/fail
// counters) so affinity and quality order from SQL are never shuffled across bands.
func (p *Pool) NextCandidatesForModel(ctx context.Context, n int, clientModel string) ([]store.APIKey, error) {
	if n < 1 {
		n = 5
	}
	keys, err := p.store.PickCandidatesForModel(ctx, n*4, clientModel)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, nil
	}

	type group struct {
		prio int
		rank int
		succ int64
		fail int64
		keys []store.APIKey
	}
	var groups []group
	for _, k := range keys {
		r := statusRank(k.Status)
		if len(groups) == 0 ||
			groups[len(groups)-1].prio != k.Priority ||
			groups[len(groups)-1].rank != r ||
			groups[len(groups)-1].succ != k.SuccessCount ||
			groups[len(groups)-1].fail != k.FailCount {
			groups = append(groups, group{
				prio: k.Priority, rank: r,
				succ: k.SuccessCount, fail: k.FailCount,
				keys: []store.APIKey{k},
			})
		} else {
			groups[len(groups)-1].keys = append(groups[len(groups)-1].keys, k)
		}
	}

	out := make([]store.APIKey, 0, n)
	for _, g := range groups {
		if len(g.keys) == 0 {
			continue
		}
		// Single-key bands keep SQL order (affinity / Laplace already applied).
		if len(g.keys) == 1 {
			out = append(out, g.keys...)
		} else {
			start := int(p.rr.Add(1)-1) % len(g.keys)
			out = append(out, append(g.keys[start:], g.keys[:start]...)...)
		}
		if len(out) >= n {
			return out[:n], nil
		}
	}
	return out, nil
}

type ClassifyResult struct {
	Status         string
	Retryable      bool
	Cooldown       time.Duration
	Disable        bool
	Message        string
	QuotaExhausted bool
	// Capacity is true when the upstream is temporarily saturated
	// (shared worker/concurrency limit), not when the key itself is bad.
	// Callers should prefer same-key backoff / fail-fast over fan-out switch.
	Capacity bool
}

// capacityHints matches NVIDIA NIM / similar "worker local total request limit" errors.
var capacityHints = []string{
	"resourceexhausted",
	"resource exhausted",
	"worker local total",
	"local total request",
	"request limit reached",
	"concurrent request",
	"too many concurrent",
	"server is overloaded",
	"capacity exceeded",
}

// Classify maps upstream HTTP status + body snippet to key fate.
func Classify(statusCode int, body string) ClassifyResult {
	lower := strings.ToLower(body)
	msg := truncate(body, 240)

	quotaHints := []string{
		"quota", "insufficient", "quota exceeded", "balance", "credit",
		"out of credits", "out of quota", "usage limit", "billing", "payment required",
	}
	invalidHints := []string{
		"invalid api key", "incorrect api key", "invalid_api_key",
		"authentication", "unauthorized", "forbidden", "not authorized",
		"api key not found", "revoked", "disabled",
	}
	rateHints := []string{
		"rate limit", "rate_limit", "too many requests", "throttl",
	}

	hasAny := func(hints []string) bool {
		for _, h := range hints {
			if strings.Contains(lower, h) {
				return true
			}
		}
		return false
	}

	// Capacity / worker saturation: treat as rate_limited + Capacity flag.
	// Must run before generic 5xx so we do not park keys with ServerErrorCooldown
	// or fan-out switches that only amplify load on a shared worker pool.
	if statusCode == 429 || statusCode >= 500 || statusCode == 503 {
		if hasAny(capacityHints) {
			return ClassifyResult{
				Status: store.StatusRateLimited, Retryable: true,
				Message: msg, Capacity: true,
			}
		}
	}

	switch {
	case statusCode == 401 || statusCode == 403:
		if hasAny(quotaHints) {
			return ClassifyResult{
				Status: store.StatusExhausted, Retryable: true,
				Message: msg, QuotaExhausted: true, Disable: true,
			}
		}
		return ClassifyResult{
			Status: store.StatusInvalid, Retryable: true,
			Message: msg, Disable: true,
		}
	case statusCode == 402:
		return ClassifyResult{
			Status: store.StatusExhausted, Retryable: true,
			Message: msg, QuotaExhausted: true, Disable: true,
		}
	case statusCode == 429:
		if hasAny(quotaHints) && !hasAny(rateHints) {
			return ClassifyResult{
				Status: store.StatusExhausted, Retryable: true,
				Message: msg, QuotaExhausted: true, Disable: true,
			}
		}
		if hasAny(quotaHints) && (strings.Contains(lower, "quota") || strings.Contains(lower, "credit") || strings.Contains(lower, "billing")) {
			return ClassifyResult{
				Status: store.StatusExhausted, Retryable: true,
				Message: msg, QuotaExhausted: true, Disable: true,
			}
		}
		return ClassifyResult{
			Status: store.StatusRateLimited, Retryable: true,
			Message: msg,
		}
	case statusCode >= 500:
		return ClassifyResult{
			Status: store.StatusError, Retryable: true,
			Message: msg,
		}
	case statusCode >= 400:
		if hasAny(invalidHints) {
			return ClassifyResult{
				Status: store.StatusInvalid, Retryable: true,
				Message: msg, Disable: true,
			}
		}
		if hasAny(quotaHints) {
			return ClassifyResult{
				Status: store.StatusExhausted, Retryable: true,
				Message: msg, QuotaExhausted: true, Disable: true,
			}
		}
		if hasAny(rateHints) || hasAny(capacityHints) {
			return ClassifyResult{
				Status: store.StatusRateLimited, Retryable: true,
				Message: msg, Capacity: hasAny(capacityHints),
			}
		}
		return ClassifyResult{
			Status: store.StatusError, Retryable: true,
			Message: msg,
		}
	default:
		return ClassifyResult{Status: store.StatusValid, Retryable: false, Message: ""}
	}
}

func (p *Pool) RecordSuccess(ctx context.Context, id int64) error {
	return p.store.ApplyOutcome(ctx, id, store.KeyOutcome{
		Status:  store.StatusValid,
		Success: true,
	})
}

func (p *Pool) RecordFailure(ctx context.Context, id int64, cr ClassifyResult) error {
	var until *time.Time
	cd := p.cooldownFor(cr)
	if cd > 0 {
		t := time.Now().UTC().Add(cd)
		until = &t
	}
	disable := cr.Disable && p.cfg.AutoDisableInvalid
	if cr.Status == store.StatusInvalid || cr.Status == store.StatusExhausted {
		if until == nil {
			t := time.Now().UTC().Add(p.cfg.InvalidCooldown)
			until = &t
		}
	}
	// Capacity is shared worker saturation, not a per-key fault: do not bump
	// fail_count AND do not demote status to rate_limited (that would push the
	// key behind every still-"valid" peer under quality-aware ordering).
	status := cr.Status
	if cr.Capacity {
		status = store.StatusValid
	}
	err := p.store.ApplyOutcome(ctx, id, store.KeyOutcome{
		Status:        status,
		LastError:     cr.Message,
		CooldownUntil: until,
		Success:       false,
		Disable:       disable,
		SkipFailCount: cr.Capacity,
	})
	if err == nil && disable {
		p.notifyDisabled(ctx, id, cr)
	}
	return err
}

func (p *Pool) RecordProbe(ctx context.Context, id int64, cr ClassifyResult, ok bool) error {
	var until *time.Time
	if !ok {
		cd := p.cooldownFor(cr)
		if cd > 0 {
			t := time.Now().UTC().Add(cd)
			until = &t
		}
		if cr.Status == store.StatusInvalid || cr.Status == store.StatusExhausted {
			if until == nil {
				t := time.Now().UTC().Add(p.cfg.InvalidCooldown)
				until = &t
			}
		}
	}
	disable := !ok && cr.Disable && p.cfg.AutoDisableInvalid
	status := cr.Status
	if ok {
		status = store.StatusValid
	}
	err := p.store.ApplyOutcome(ctx, id, store.KeyOutcome{
		Status:        status,
		LastError:     cr.Message,
		CooldownUntil: until,
		Success:       ok,
		Disable:       disable,
		Probed:        true,
	})
	if err == nil && disable {
		p.notifyDisabled(ctx, id, cr)
	}
	return err
}

// notifyDisabled emits a webhook event after a key was auto-disabled. The
// notifier dedupes per key id, so a key repeatedly classified invalid within
// the cooldown window alerts once.
func (p *Pool) notifyDisabled(ctx context.Context, id int64, cr ClassifyResult) {
	if p.notify == nil || !p.notify.Enabled() {
		return
	}
	fields := []notify.Field{
		{Name: "key_id", Value: fmt.Sprintf("%d", id)},
		{Name: "status", Value: cr.Status},
	}
	// Best-effort enrichment; the alert is still useful without it.
	if k, err := p.store.GetKey(ctx, id); err == nil && k != nil {
		fields = append(fields,
			notify.Field{Name: "key_prefix", Value: k.KeyPrefix},
			notify.Field{Name: "endpoint", Value: k.EndpointURL},
		)
	}
	if cr.Message != "" {
		fields = append(fields, notify.Field{Name: "error", Value: cr.Message})
	}
	p.notify.Notify(notify.Event{
		Type:      notify.EventKeyDisabled,
		Title:     "API key auto-disabled",
		Message:   fmt.Sprintf("key #%d was auto-disabled (%s)", id, cr.Status),
		Fields:    fields,
		DedupeKey: fmt.Sprintf("key:%d", id),
	})
}

func (p *Pool) cooldownFor(cr ClassifyResult) time.Duration {
	if cr.Capacity {
		// Capacity is shared across keys on the same deployment. Parking every key
		// empties the pool without freeing worker slots; optional short cooldown only.
		if p.cfg.CapacityCooldown > 0 {
			return p.cfg.CapacityCooldown
		}
		return 0
	}
	switch cr.Status {
	case store.StatusRateLimited:
		return p.cfg.RateLimitCooldown
	case store.StatusError:
		return p.cfg.ServerErrorCooldown
	case store.StatusInvalid, store.StatusExhausted:
		return p.cfg.InvalidCooldown
	default:
		return 0
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
