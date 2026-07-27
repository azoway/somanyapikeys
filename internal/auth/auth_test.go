package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/azoway/somanyapikeys/internal/store"
)

func TestBearerToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if BearerToken(r) != "" {
		t.Fatal("empty")
	}
	r.Header.Set("Authorization", "Bearer secret-token")
	if BearerToken(r) != "secret-token" {
		t.Fatalf("got %q", BearerToken(r))
	}
	r.Header.Set("Authorization", "secret-raw")
	if BearerToken(r) != "secret-raw" {
		t.Fatalf("raw got %q", BearerToken(r))
	}
}

func TestEqualConstantTime(t *testing.T) {
	if !Equal("abc", "abc") {
		t.Fatal("equal")
	}
	if equal("abc", "abd") {
		t.Fatal("not equal")
	}
	if equal("", "x") || equal("x", "") {
		t.Fatal("empty")
	}
}

type fakeValidator struct {
	ok bool
}

func (f fakeValidator) ValidateAccessKey(ctx context.Context, plain string) (bool, error) {
	return f.ok && plain == "ak-good", nil
}

type fakeAuthn struct {
	id       int64
	reject   error // non-nil => known-but-rejected (disabled/expired)
	matchTok string
}

func (f fakeAuthn) ValidateAccessKey(ctx context.Context, plain string) (bool, error) {
	tok := f.matchTok
	if tok == "" {
		tok = "ak-good"
	}
	if f.reject != nil && plain == tok {
		return false, f.reject
	}
	return plain == tok, nil
}
func (f fakeAuthn) AuthenticateAccessKey(ctx context.Context, plain string) (*store.AccessKeyAuth, error) {
	tok := f.matchTok
	if tok == "" {
		tok = "ak-good"
	}
	if plain != tok {
		return nil, nil
	}
	if f.reject != nil {
		return nil, f.reject
	}
	return &store.AccessKeyAuth{ID: f.id, RateLimitPerMin: 10}, nil
}

func TestRequireBearerMultiLegacy(t *testing.T) {
	h := RequireBearerMulti("legacy-tok", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer legacy-tok")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
}

// Seeded GATEWAY_TOKEN that also exists as an access key must prefer the DB
// path so tenancy controls (quota/allowlist/attribution) still apply.
func TestRequireBearerMultiAccessKeyBeatsLegacy(t *testing.T) {
	var gotID int64
	var sawAuth bool
	h := RequireBearerMulti("ak-good", fakeAuthn{id: 7}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := AccessKeyAuthFromContext(r.Context())
		if a != nil {
			sawAuth = true
			gotID = a.ID
		}
		w.WriteHeader(200)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/x", nil)
	req.Header.Set("Authorization", "Bearer ak-good")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !sawAuth || gotID != 7 {
		t.Fatalf("code=%d sawAuth=%v id=%d (access-key path must win over legacy)", rec.Code, sawAuth, gotID)
	}
}

func TestRequireBearerMultiAccessKey(t *testing.T) {
	var gotID int64
	h := RequireBearerMulti("", fakeAuthn{id: 42}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := AccessKeyAuthFromContext(r.Context())
		if a != nil {
			gotID = a.ID
		}
		w.WriteHeader(200)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/x", nil)
	req.Header.Set("Authorization", "Bearer ak-good")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || gotID != 42 {
		t.Fatalf("code=%d id=%d", rec.Code, gotID)
	}
}

func TestRequireBearerMultiUnauthorized(t *testing.T) {
	h := RequireBearerMulti("legacy", fakeValidator{ok: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not run")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("code %d", rec.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["error"] == nil {
		t.Fatalf("body %s", rec.Body.String())
	}
}

// A known access key that is disabled/expired must not be revived by legacy
// GATEWAY_TOKEN equality (common after bootstrap seeds the same secret).
func TestRequireBearerMultiRejectedDoesNotFallThroughToLegacy(t *testing.T) {
	h := RequireBearerMulti("ak-good", fakeAuthn{id: 1, reject: store.ErrAccessKeyRejected}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler must not run for rejected access key")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer ak-good")
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("code=%d want 401 (no legacy fallthrough)", rec.Code)
	}
}

// Pure legacy (env-only secret, no DB row) still works when auth returns nil,nil.
func TestRequireBearerMultiLegacyWhenAccessKeyUnknown(t *testing.T) {
	h := RequireBearerMulti("legacy-only", fakeAuthn{id: 1, matchTok: "ak-other"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if AccessKeyAuthFromContext(r.Context()) != nil {
			t.Fatal("legacy path must not attach AccessKeyAuth")
		}
		w.WriteHeader(200)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer legacy-only")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code=%d want 200", rec.Code)
	}
}

func TestRequireAdmin(t *testing.T) {
	h := RequireAdmin("admin-secret", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	// bearer
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/api/x", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("bearer %d", rec.Code)
	}
	// header
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/admin/api/x", nil)
	req.Header.Set("X-Admin-Token", "admin-secret")
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("header %d", rec.Code)
	}
	// rotate func
	tok := "v1"
	h = RequireAdmin(AdminTokenFunc(func() string { return tok }), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	tok = "v2"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer v2")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("rotate %d", rec.Code)
	}
}
