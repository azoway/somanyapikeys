package ratelimit

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// PerIP limits requests per IP using a fixed window.
type PerIP struct {
	limit  int
	window time.Duration

	mu   sync.Mutex
	hits map[string]*window
}

type window struct {
	start time.Time
	count int
}

func NewPerIP(perMin int) *PerIP {
	if perMin <= 0 {
		return nil
	}
	return &PerIP{
		limit:  perMin,
		window: time.Minute,
		hits:   map[string]*window{},
	}
}

func (p *PerIP) Allow(ip string) bool {
	if p == nil || p.limit <= 0 {
		return true
	}
	ip = strings.TrimSpace(ip)
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	w, ok := p.hits[ip]
	if !ok || now.Sub(w.start) >= p.window {
		p.hits[ip] = &window{start: now, count: 1}
		return true
	}
	if w.count >= p.limit {
		return false
	}
	w.count++
	return true
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
