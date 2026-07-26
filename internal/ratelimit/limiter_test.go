package ratelimit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPerIPAllow(t *testing.T) {
	if NewPerIP(0) != nil {
		t.Fatal("zero should be nil")
	}
	p := NewPerIP(2)
	for i := range 2 {
		if !p.Allow("1.1.1.1") {
			t.Fatalf("request %d within limit should pass", i+1)
		}
	}
	if p.Allow("1.1.1.1") {
		t.Fatal("third should block")
	}
	if !p.Allow("2.2.2.2") {
		t.Fatal("other IP ok")
	}
}

func TestPerIPPrunesExpired(t *testing.T) {
	p := NewPerIP(10)
	old := time.Now().Add(-2 * time.Minute)
	p.mu.Lock()
	for i := 0; i < 5000; i++ {
		p.hits[fmt.Sprintf("10.0.%d.%d", i/256, i%256)] = &window{start: old, count: 1}
	}
	p.mu.Unlock()
	p.Allow("1.1.1.1") // new-window path triggers prune
	p.mu.Lock()
	n := len(p.hits)
	p.mu.Unlock()
	if n > 10 {
		t.Fatalf("expired windows not pruned: %d entries", n)
	}
}

func TestKeyLimiter(t *testing.T) {
	k := NewKeyLimiter()
	if !k.Allow("ak:1", 0) {
		t.Fatal("unlimited")
	}
	if !k.Allow("ak:1", 1) {
		t.Fatal("first")
	}
	if k.Allow("ak:1", 1) {
		t.Fatal("second blocked")
	}
	if !k.Allow("ak:2", 1) {
		t.Fatal("other key")
	}
}

func TestFailLimiter(t *testing.T) {
	var nilF *FailLimiter
	if nilF.Blocked("x") {
		t.Fatal("nil limiter never blocks")
	}
	f := NewFailLimiter(3, time.Minute)
	if f.Blocked("1.1.1.1") {
		t.Fatal("fresh key not blocked")
	}
	for i := 0; i < 3; i++ {
		f.RecordFailure("1.1.1.1")
	}
	if !f.Blocked("1.1.1.1") {
		t.Fatal("should block after limit failures")
	}
	if f.Blocked("2.2.2.2") {
		t.Fatal("other key unaffected")
	}
	f.Reset("1.1.1.1")
	if f.Blocked("1.1.1.1") {
		t.Fatal("reset should unblock")
	}
}

func TestClientIPUntrustedPeerIgnoresForwardHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "8.8.8.8:1234"
	r.Header.Set("X-Forwarded-For", "10.0.0.5, 1.1.1.1")
	r.Header.Set("X-Real-IP", "9.9.9.9")
	if got := ClientIP(r); got != "8.8.8.8" {
		t.Fatalf("spoofed XFF from untrusted peer must be ignored, got %s", got)
	}
}

func TestClientIPTrustedProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "10.0.0.5, 1.1.1.1")
	// rightmost untrusted hop wins; leftmost is client-supplied
	if got := ClientIP(r); got != "1.1.1.1" {
		t.Fatalf("want rightmost untrusted hop 1.1.1.1, got %s", got)
	}

	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Real-IP", "9.9.9.9")
	if got := ClientIP(r); got != "9.9.9.9" {
		t.Fatalf("X-Real-IP via trusted proxy, got %s", got)
	}

	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	if got := ClientIP(r); got != "127.0.0.1" {
		t.Fatalf("no headers falls back to remote, got %s", got)
	}
}

func TestSetTrustedProxies(t *testing.T) {
	if err := SetTrustedProxies([]string{"10.0.0.0/8", "192.168.1.7"}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = SetTrustedProxies([]string{"127.0.0.0/8", "::1/128"})
	}()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.1.2.3:99"
	r.Header.Set("X-Forwarded-For", "1.1.1.1")
	if got := ClientIP(r); got != "1.1.1.1" {
		t.Fatalf("configured trusted proxy should honor XFF, got %s", got)
	}
	r.RemoteAddr = "127.0.0.1:99"
	if got := ClientIP(r); got != "127.0.0.1" {
		t.Fatalf("loopback no longer trusted after override, got %s", got)
	}
	if err := SetTrustedProxies([]string{"not-an-ip"}); err == nil {
		t.Fatal("invalid entry should error")
	}
}
