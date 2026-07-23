package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPerIPAllow(t *testing.T) {
	if NewPerIP(0) != nil {
		t.Fatal("zero should be nil")
	}
	p := NewPerIP(2)
	if !p.Allow("1.1.1.1") || !p.Allow("1.1.1.1") {
		t.Fatal("first two ok")
	}
	if p.Allow("1.1.1.1") {
		t.Fatal("third should block")
	}
	if !p.Allow("2.2.2.2") {
		t.Fatal("other IP ok")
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

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Forwarded-For", "10.0.0.5, 1.1.1.1")
	if ClientIP(r) != "10.0.0.5" {
		t.Fatalf("xff %s", ClientIP(r))
	}
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Real-IP", "9.9.9.9")
	if ClientIP(r) != "9.9.9.9" {
		t.Fatalf("xri %s", ClientIP(r))
	}
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "8.8.8.8:1234"
	if ClientIP(r) != "8.8.8.8" {
		t.Fatalf("remote %s", ClientIP(r))
	}
}
