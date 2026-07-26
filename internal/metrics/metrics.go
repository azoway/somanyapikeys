package metrics

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Registry holds lightweight in-process counters/histograms for Prometheus text format.
// requestsTotal is populated once in New and only read afterwards, so every
// counter here is lock-free.
type Registry struct {
	enabled atomic.Bool

	requestsTotal    map[string]*atomic.Int64 // status class -> count
	keySwitches      atomic.Int64
	upstreamOK       atomic.Int64
	upstreamFail     atomic.Int64
	upstreamLatency  *latencyHist
	rateLimited      atomic.Int64
	promptTokens     atomic.Int64
	completionTokens atomic.Int64
	totalTokens      atomic.Int64
}

func New() *Registry {
	r := &Registry{
		requestsTotal:   map[string]*atomic.Int64{},
		upstreamLatency: newLatencyHist(),
	}
	for _, k := range []string{"2xx", "4xx", "5xx", "other"} {
		r.requestsTotal[k] = &atomic.Int64{}
	}
	r.enabled.Store(true)
	return r
}

func (r *Registry) SetEnabled(v bool) {
	if r == nil {
		return
	}
	r.enabled.Store(v)
}
func (r *Registry) Enabled() bool { return r != nil && r.enabled.Load() }

func (r *Registry) IncRequest(status int) {
	if r == nil || !r.enabled.Load() {
		return
	}
	key := "other"
	switch {
	case status >= 200 && status < 300:
		key = "2xx"
	case status >= 400 && status < 500:
		key = "4xx"
	case status >= 500:
		key = "5xx"
	}
	if c := r.requestsTotal[key]; c != nil {
		c.Add(1)
	}
}

func (r *Registry) IncKeySwitch() {
	if r == nil || !r.enabled.Load() {
		return
	}
	r.keySwitches.Add(1)
}

func (r *Registry) ObserveUpstream(ok bool, latency time.Duration) {
	if r == nil || !r.enabled.Load() {
		return
	}
	if ok {
		r.upstreamOK.Add(1)
	} else {
		r.upstreamFail.Add(1)
	}
	r.upstreamLatency.observe(latency.Milliseconds())
}

func (r *Registry) IncRateLimited() {
	if r == nil || !r.enabled.Load() {
		return
	}
	r.rateLimited.Add(1)
}

// AddTokens records OpenAI-compatible usage parsed from upstream responses.
func (r *Registry) AddTokens(prompt, completion, total int64) {
	if r == nil || !r.enabled.Load() {
		return
	}
	if prompt > 0 {
		r.promptTokens.Add(prompt)
	}
	if completion > 0 {
		r.completionTokens.Add(completion)
	}
	if total > 0 {
		r.totalTokens.Add(total)
	} else if prompt > 0 || completion > 0 {
		r.totalTokens.Add(prompt + completion)
	}
}

func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if r == nil || !r.enabled.Load() {
			http.Error(w, "metrics disabled", 404)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		var b strings.Builder
		b.WriteString("# HELP somanyapikeys_requests_total Proxy requests by status class\n")
		b.WriteString("# TYPE somanyapikeys_requests_total counter\n")
		for k, c := range r.requestsTotal {
			fmt.Fprintf(&b, "somanyapikeys_requests_total{class=%q} %d\n", k, c.Load())
		}
		b.WriteString("# HELP somanyapikeys_key_switches_total Key switches during proxy retries\n")
		b.WriteString("# TYPE somanyapikeys_key_switches_total counter\n")
		fmt.Fprintf(&b, "somanyapikeys_key_switches_total %d\n", r.keySwitches.Load())
		b.WriteString("# HELP somanyapikeys_upstream_requests_total Upstream attempts\n")
		b.WriteString("# TYPE somanyapikeys_upstream_requests_total counter\n")
		fmt.Fprintf(&b, "somanyapikeys_upstream_requests_total{result=%q} %d\n", "ok", r.upstreamOK.Load())
		fmt.Fprintf(&b, "somanyapikeys_upstream_requests_total{result=%q} %d\n", "fail", r.upstreamFail.Load())
		b.WriteString("# HELP somanyapikeys_upstream_latency_ms Upstream latency histogram (ms)\n")
		b.WriteString("# TYPE somanyapikeys_upstream_latency_ms histogram\n")
		b.WriteString(r.upstreamLatency.prometheus("somanyapikeys_upstream_latency_ms"))
		b.WriteString("# HELP somanyapikeys_rate_limited_total Gateway rate-limit rejections\n")
		b.WriteString("# TYPE somanyapikeys_rate_limited_total counter\n")
		fmt.Fprintf(&b, "somanyapikeys_rate_limited_total %d\n", r.rateLimited.Load())
		b.WriteString("# HELP somanyapikeys_tokens_total Token usage by type (process lifetime)\n")
		b.WriteString("# TYPE somanyapikeys_tokens_total counter\n")
		fmt.Fprintf(&b, "somanyapikeys_tokens_total{type=%q} %d\n", "prompt", r.promptTokens.Load())
		fmt.Fprintf(&b, "somanyapikeys_tokens_total{type=%q} %d\n", "completion", r.completionTokens.Load())
		fmt.Fprintf(&b, "somanyapikeys_tokens_total{type=%q} %d\n", "total", r.totalTokens.Load())
		_, _ = w.Write([]byte(b.String()))
	})
}

type latencyHist struct {
	mu      sync.Mutex
	count   int64
	sumMs   int64
	buckets []struct {
		le  int64
		cnt int64
	}
}

func newLatencyHist() *latencyHist {
	les := []int64{50, 100, 250, 500, 1000, 2500, 5000, 10000, 30000}
	h := &latencyHist{}
	for _, le := range les {
		h.buckets = append(h.buckets, struct {
			le  int64
			cnt int64
		}{le: le})
	}
	return h
}

func (h *latencyHist) observe(ms int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.count++
	h.sumMs += ms
	for i := range h.buckets {
		if ms <= h.buckets[i].le {
			h.buckets[i].cnt++
		}
	}
}

func (h *latencyHist) prometheus(name string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	var cum int64
	for _, bk := range h.buckets {
		cum = bk.cnt
		fmt.Fprintf(&b, "%s_bucket{le=%q} %d\n", name, fmt.Sprintf("%d", bk.le), cum)
	}
	fmt.Fprintf(&b, "%s_bucket{le=%q} %d\n", name, "+Inf", h.count)
	fmt.Fprintf(&b, "%s_sum %d\n", name, h.sumMs)
	fmt.Fprintf(&b, "%s_count %d\n", name, h.count)
	return b.String()
}
