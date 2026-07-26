package ratelimit

import (
	"net"
	"net/http"
	"net/netip"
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
		pruneExpired(p.hits, now, p.window)
		return true
	}
	if w.count >= p.limit {
		return false
	}
	w.count++
	return true
}

// pruneExpired bounds limiter maps: once the map grows past a threshold,
// expired windows are dropped so unauthenticated traffic cannot grow it forever.
func pruneExpired(hits map[string]*window, now time.Time, ttl time.Duration) {
	if len(hits) <= 4096 {
		return
	}
	for k, w := range hits {
		if now.Sub(w.start) >= ttl {
			delete(hits, k)
		}
	}
}

// KeyLimiter limits requests per opaque key id (e.g. access_key id) with a fixed window.
type KeyLimiter struct {
	window time.Duration
	mu     sync.Mutex
	hits   map[string]*window
}

func NewKeyLimiter() *KeyLimiter {
	return &KeyLimiter{
		window: time.Minute,
		hits:   map[string]*window{},
	}
}

// Allow reports whether key may proceed under perMin (0 or negative = unlimited).
func (k *KeyLimiter) Allow(key string, perMin int) bool {
	if k == nil || perMin <= 0 {
		return true
	}
	key = strings.TrimSpace(key)
	if key == "" {
		key = "unknown"
	}
	now := time.Now()
	k.mu.Lock()
	defer k.mu.Unlock()
	w, ok := k.hits[key]
	if !ok || now.Sub(w.start) >= k.window {
		k.hits[key] = &window{start: now, count: 1}
		pruneExpired(k.hits, now, k.window)
		return true
	}
	if w.count >= perMin {
		return false
	}
	w.count++
	return true
}

// FailLimiter blocks a client after too many failed attempts (e.g. bad admin
// tokens) within a fixed window. Successful auth resets the counter.
type FailLimiter struct {
	limit  int
	window time.Duration
	mu     sync.Mutex
	hits   map[string]*window
}

func NewFailLimiter(limit int, windowDur time.Duration) *FailLimiter {
	if limit <= 0 {
		return nil
	}
	return &FailLimiter{limit: limit, window: windowDur, hits: map[string]*window{}}
}

func (f *FailLimiter) Blocked(key string) bool {
	if f == nil {
		return false
	}
	now := time.Now()
	f.mu.Lock()
	defer f.mu.Unlock()
	w, ok := f.hits[key]
	if !ok || now.Sub(w.start) >= f.window {
		return false
	}
	return w.count >= f.limit
}

func (f *FailLimiter) RecordFailure(key string) {
	if f == nil {
		return
	}
	now := time.Now()
	f.mu.Lock()
	defer f.mu.Unlock()
	w, ok := f.hits[key]
	if !ok || now.Sub(w.start) >= f.window {
		f.hits[key] = &window{start: now, count: 1}
		pruneExpired(f.hits, now, f.window)
		return
	}
	w.count++
}

func (f *FailLimiter) Reset(key string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.hits, key)
}

// Trusted proxies: X-Forwarded-For / X-Real-IP are only honored when the
// direct peer (RemoteAddr) is a trusted proxy; otherwise any client could
// spoof its IP for rate limiting and request logs. Defaults to loopback,
// matching the documented same-host reverse-proxy deployment.
var (
	trustedMu       sync.RWMutex
	trustedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
	}
)

// SetTrustedProxies replaces the trusted proxy set. Entries may be CIDRs or
// plain IPs. Call once at startup, before serving.
func SetTrustedProxies(entries []string) error {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			prefixes = append(prefixes, p)
			continue
		}
		a, err := netip.ParseAddr(e)
		if err != nil {
			return &net.AddrError{Err: "invalid trusted proxy", Addr: e}
		}
		prefixes = append(prefixes, netip.PrefixFrom(a, a.BitLen()))
	}
	trustedMu.Lock()
	trustedPrefixes = prefixes
	trustedMu.Unlock()
	return nil
}

func isTrustedProxy(addr string) bool {
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	a = a.Unmap()
	trustedMu.RLock()
	defer trustedMu.RUnlock()
	for _, p := range trustedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ClientIP returns the caller's IP. When the direct peer is a trusted proxy,
// X-Forwarded-For is walked right-to-left and the first untrusted hop wins
// (proxies append the real peer, so left entries are client-supplied).
func ClientIP(r *http.Request) string {
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	if !isTrustedProxy(remote) {
		return remote
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			hop := strings.TrimSpace(parts[i])
			if _, err := netip.ParseAddr(hop); err != nil {
				continue
			}
			if !isTrustedProxy(hop) {
				return hop
			}
		}
		// every hop trusted: leftmost is the origin
		if first := strings.TrimSpace(parts[0]); first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	return remote
}
