package keypool

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/store"
)

type Config struct {
	RateLimitCooldown   time.Duration
	ServerErrorCooldown time.Duration
	InvalidCooldown     time.Duration
	AutoDisableInvalid  bool
}

type Pool struct {
	store *store.Store
	cfg   Config
	rr    atomic.Uint64
}

func New(st *store.Store, cfg Config) *Pool {
	return &Pool{store: st, cfg: cfg}
}

func (p *Pool) SetAutoDisable(v bool) {
	p.cfg.AutoDisableInvalid = v
}

func (p *Pool) AutoDisable() bool {
	return p.cfg.AutoDisableInvalid
}

// NextCandidates returns up to n keys ordered by priority (desc), with fair rotation within same priority.
func (p *Pool) NextCandidates(ctx context.Context, n int) ([]store.APIKey, error) {
	return p.NextCandidatesForModel(ctx, n, "")
}

// NextCandidatesForModel prefers keys whose endpoint can serve clientModel (discovery / maps).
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

	// Group by priority, rotate within each group for fairness, preserve priority order.
	type group struct {
		prio int
		keys []store.APIKey
	}
	var groups []group
	for _, k := range keys {
		if len(groups) == 0 || groups[len(groups)-1].prio != k.Priority {
			groups = append(groups, group{prio: k.Priority, keys: []store.APIKey{k}})
		} else {
			groups[len(groups)-1].keys = append(groups[len(groups)-1].keys, k)
		}
	}

	out := make([]store.APIKey, 0, n)
	for _, g := range groups {
		if len(g.keys) == 0 {
			continue
		}
		start := int(p.rr.Add(1)-1) % len(g.keys)
		rotated := append(g.keys[start:], g.keys[:start]...)
		out = append(out, rotated...)
		if len(out) >= n {
			return out[:n], nil
		}
	}
	return out, nil
}

type ClassifyResult struct {
	Status         string
	Retryable      bool
	Cooldown        time.Duration
	Disable        bool
	Message        string
	QuotaExhausted bool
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
		if hasAny(rateHints) {
			return ClassifyResult{
				Status: store.StatusRateLimited, Retryable: true,
				Message: msg,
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
	return p.store.ApplyOutcome(ctx, id, store.KeyOutcome{
		Status:        cr.Status,
		LastError:     cr.Message,
		CooldownUntil: until,
		Success:       false,
		Disable:       disable,
	})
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
	return p.store.ApplyOutcome(ctx, id, store.KeyOutcome{
		Status:        status,
		LastError:     cr.Message,
		CooldownUntil: until,
		Success:       ok,
		Disable:       disable,
		Probed:        true,
	})
}

func (p *Pool) cooldownFor(cr ClassifyResult) time.Duration {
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
