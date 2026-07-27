package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/metrics"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/ratelimit"
	"github.com/azoway/somanyapikeys/internal/store"
)

const (
	testAdminToken  = "admin-token-for-tests-0123456789"
	testAccessKey   = "sk-gw-test-access-key-0123456789"
	testGatewayAddr = "203.0.113.7:41000" // untrusted (not loopback) by default
)

// nopSink swallows proxy logs so the route tests do not depend on the log path.
type nopSink struct{}

func (nopSink) InsertRequestLog(context.Context, store.RequestLog) error   { return nil }
func (nopSink) InsertScheduleLog(context.Context, store.ScheduleLog) error { return nil }

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testConfig() *config.Config {
	return &config.Config{
		Listen:                        "127.0.0.1:0",
		Upstream:                      "https://upstream.invalid/v1",
		AdminToken:                    testAdminToken,
		RetryMaxKeySwitches:           1,
		UpstreamResponseHeaderTimeout: time.Second,
		UpstreamNonStreamTimeout:      time.Second,
		GlobalUpstreamMaxConns:        4,
		MetricsEnabled:                true,
		MetricsAuth:                   true,
		AdminMaxFailPerMin:            0, // brake off unless a test asks for it
		AdminFailBlock:                time.Minute,
	}
}

type harness struct {
	h   http.Handler
	st  *store.Store
	cfg *config.Config
	reg *metrics.Registry
}

// newHarness builds the real server handler over a temp store, mirroring how
// cmd/server wires it (minus the started background workers).
func newHarness(t *testing.T, tweak func(*config.Config)) *harness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.CreateAccessKey(context.Background(), "test", testAccessKey); err != nil {
		t.Fatalf("CreateAccessKey: %v", err)
	}

	cfg := testConfig()
	if tweak != nil {
		tweak(cfg)
	}
	pool := keypool.New(st, keypool.Config{})
	reg := metrics.New()
	h := New(Options{
		Config:   cfg,
		Store:    st,
		Pool:     pool,
		Probe:    &probe.Worker{Store: st, Pool: pool},
		LogClean: &logclean.Worker{Store: st},
		Logs:     nopSink{},
		Metrics:  reg,
		Log:      discardLogger(),
		Version:  "v0.7.1-test",
		Commit:   "abc1234",
		Date:     "2026-07-27T00:00:00Z",
	})
	return &harness{h: h, st: st, cfg: cfg, reg: reg}
}

func (hn *harness) do(r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	hn.h.ServeHTTP(rec, r)
	return rec
}

func newReq(method, path string, body string) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r.RemoteAddr = testGatewayAddr
	return r
}

const chatBody = `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`

// ---------------------------------------------------------------------------
// /healthz
// ---------------------------------------------------------------------------

func TestHealthzIsPublicAndMinimal(t *testing.T) {
	hn := newHarness(t, nil)
	rec := hn.do(newReq("GET", "/healthz", ""))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != `{"ok":true}` {
		t.Fatalf("body = %q, want %q", got, `{"ok":true}`)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	// No secrets may leak into the liveness body.
	for _, secret := range []string{testAdminToken, testAccessKey} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("healthz body leaked a secret")
		}
	}
}

func TestHealthzIgnoresBadCredentials(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) {
		c.AdminMaxFailPerMin = 1
	})
	for _, tok := range []string{"", "wrong", testAdminToken} {
		r := newReq("GET", "/healthz", "")
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		if rec := hn.do(r); rec.Code != http.StatusOK {
			t.Fatalf("GET /healthz with token %q = %d, want 200", tok, rec.Code)
		}
	}
}

func TestHealthzOnlyGET(t *testing.T) {
	hn := newHarness(t, nil)
	// Registered as "GET /healthz"; other verbs fall through to the root handler.
	rec := hn.do(newReq("POST", "/healthz", ""))
	if rec.Code == http.StatusOK {
		t.Fatalf("POST /healthz = 200, want a non-200 (route is GET-only)")
	}
}

// ---------------------------------------------------------------------------
// /v1 auth
// ---------------------------------------------------------------------------

func TestV1RequiresBearerToken(t *testing.T) {
	cases := []struct {
		name   string
		header string
		value  string
	}{
		{"no header", "", ""},
		{"empty bearer", "Authorization", "Bearer "},
		{"wrong key", "Authorization", "Bearer sk-gw-not-a-real-key-000000"},
		{"raw wrong token", "Authorization", "sk-gw-not-a-real-key-000000"},
		{"admin token is not a client key", "Authorization", "Bearer " + testAdminToken},
		{"x-admin-token is not accepted on /v1", "X-Admin-Token", testAccessKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t, nil)
			for _, path := range []string{"/v1/chat/completions", "/v1/models", "/v1"} {
				r := newReq("POST", path, chatBody)
				if tc.header != "" {
					r.Header.Set(tc.header, tc.value)
				}
				if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
					t.Fatalf("POST %s = %d, want 401 (body %q)", path, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

func TestV1WithValidAccessKeyReachesProxy(t *testing.T) {
	hn := newHarness(t, nil)
	for _, hdr := range []string{"Bearer " + testAccessKey, testAccessKey} {
		r := newReq("POST", "/v1/chat/completions", chatBody)
		r.Header.Set("Authorization", hdr)
		rec := hn.do(r)

		if rec.Code == http.StatusUnauthorized {
			t.Fatalf("auth header %q got 401; a valid access key must reach the proxy", hdr)
		}
		// No upstream keys are configured, so the proxy answers with a gateway error.
		if rec.Code != http.StatusServiceUnavailable && rec.Code != http.StatusBadGateway {
			t.Fatalf("got %d (body %q), want 503/502 from the proxy with an empty pool",
				rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "gateway_error") &&
			!strings.Contains(rec.Body.String(), "no_available_key") {
			t.Fatalf("body %q does not look like a proxy gateway error", rec.Body.String())
		}
	}
}

func TestV1LegacyGatewayTokenAccepted(t *testing.T) {
	const legacy = "legacy-gateway-token-0123456789"
	hn := newHarness(t, func(c *config.Config) { c.GatewayToken = legacy })

	r := newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer "+legacy)
	if rec := hn.do(r); rec.Code == http.StatusUnauthorized {
		t.Fatal("legacy GATEWAY_TOKEN got 401")
	}

	r = newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer "+legacy+"x")
	if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
		t.Fatalf("near-miss legacy token = %d, want 401", rec.Code)
	}
}

// Bootstrap-style: GATEWAY_TOKEN secret is also an access_keys row. Disabling
// the row must revoke /v1 access even though Config.GatewayToken still matches.
func TestV1DisabledSeededGatewayTokenIs401(t *testing.T) {
	const secret = "sk-gw-seeded-disabled-0000000000"
	hn := newHarness(t, func(c *config.Config) { c.GatewayToken = secret })
	ctx := context.Background()

	ak, err := hn.st.CreateAccessKey(ctx, "from GATEWAY_TOKEN", secret)
	if err != nil {
		t.Fatalf("CreateAccessKey: %v", err)
	}
	// While enabled, same secret uses the access-key path (not 401).
	r := newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer "+secret)
	if rec := hn.do(r); rec.Code == http.StatusUnauthorized {
		t.Fatalf("enabled seeded key got 401: %s", rec.Body.String())
	}

	if err := hn.st.SetAccessKeyEnabled(ctx, ak.ID, false); err != nil {
		t.Fatal(err)
	}
	r = newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer "+secret)
	rec := hn.do(r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled seeded key = %d, want 401 (no legacy fallthrough); body=%q",
			rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// /admin/api config (build identity for dashboard)
// ---------------------------------------------------------------------------

func TestAdminConfigExposesVersion(t *testing.T) {
	hn := newHarness(t, nil)
	r := newReq("GET", "/admin/api/config", "")
	r.Header.Set("Authorization", "Bearer "+testAdminToken)
	rec := hn.do(r)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != "v0.7.1-test" {
		t.Fatalf("version=%v want v0.7.1-test", body["version"])
	}
	if body["commit"] != "abc1234" {
		t.Fatalf("commit=%v", body["commit"])
	}
	if body["build_date"] != "2026-07-27T00:00:00Z" {
		t.Fatalf("build_date=%v", body["build_date"])
	}
}

// ---------------------------------------------------------------------------
// /admin/api auth
// ---------------------------------------------------------------------------

func TestAdminAPIRequiresToken(t *testing.T) {
	cases := []struct {
		name   string
		header string
		value  string
	}{
		{"no credentials", "", ""},
		{"wrong bearer", "Authorization", "Bearer nope"},
		{"wrong x-admin-token", "X-Admin-Token", "nope"},
		{"access key is not an admin token", "Authorization", "Bearer " + testAccessKey},
		{"truncated admin token", "Authorization", "Bearer " + testAdminToken[:len(testAdminToken)-1]},
		{"admin token with suffix", "X-Admin-Token", testAdminToken + "x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t, nil)
			r := newReq("GET", "/admin/api/health", "")
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			rec := hn.do(r)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("GET /admin/api/health = %d, want 401 (body %q)", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), testAdminToken) {
				t.Fatal("401 body leaked the admin token")
			}
		})
	}
}

func TestAdminAPIAcceptsBothHeaders(t *testing.T) {
	cases := []struct {
		name  string
		apply func(*http.Request)
	}{
		{"Authorization Bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testAdminToken) }},
		{"Authorization bearer lowercase", func(r *http.Request) { r.Header.Set("Authorization", "bearer "+testAdminToken) }},
		{"Authorization raw token", func(r *http.Request) { r.Header.Set("Authorization", testAdminToken) }},
		{"X-Admin-Token", func(r *http.Request) { r.Header.Set("X-Admin-Token", testAdminToken) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t, nil)
			r := newReq("GET", "/admin/api/health", "")
			tc.apply(r)
			rec := hn.do(r)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /admin/api/health = %d, want 200 (body %q)", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"ok":true`) {
				t.Fatalf("body = %q, want the admin health payload", rec.Body.String())
			}
		})
	}
}

// TestAdminAPIHonorsRotatedToken pins that auth reads the live token through
// Config.GetAdminToken rather than capturing it at construction.
func TestAdminAPIHonorsRotatedToken(t *testing.T) {
	hn := newHarness(t, nil)
	const rotated = "rotated-admin-token-0123456789"
	hn.cfg.SetAdminToken(rotated)

	r := newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token after rotate = %d, want 401", rec.Code)
	}

	r = newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", rotated)
	if rec := hn.do(r); rec.Code != http.StatusOK {
		t.Fatalf("rotated token = %d, want 200", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// /metrics
// ---------------------------------------------------------------------------

func TestMetricsAuthEnabled(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) {
		c.MetricsEnabled = true
		c.MetricsAuth = true
	})
	if rec := hn.do(newReq("GET", "/metrics", "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /metrics = %d, want 401", rec.Code)
	}

	for _, hdr := range []string{"Authorization", "X-Admin-Token"} {
		r := newReq("GET", "/metrics", "")
		if hdr == "Authorization" {
			r.Header.Set(hdr, "Bearer "+testAdminToken)
		} else {
			r.Header.Set(hdr, testAdminToken)
		}
		rec := hn.do(r)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /metrics with %s = %d, want 200", hdr, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "somanyapikeys_requests_total") {
			t.Fatalf("body does not look like a Prometheus exposition: %q", rec.Body.String())
		}
	}
}

func TestMetricsAuthDisabledIsPublic(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) {
		c.MetricsEnabled = true
		c.MetricsAuth = false
	})
	rec := hn.do(newReq("GET", "/metrics", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("public GET /metrics = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "somanyapikeys_") {
		t.Fatalf("body = %q, want metrics", rec.Body.String())
	}
}

func TestMetricsDisabledRouteAbsent(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) { c.MetricsEnabled = false })
	for _, hdr := range []string{"", testAdminToken} {
		r := newReq("GET", "/metrics", "")
		if hdr != "" {
			r.Header.Set("X-Admin-Token", hdr)
		}
		rec := hn.do(r)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /metrics with METRICS_ENABLED=false = %d, want 404 (body %q)",
				rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "somanyapikeys_") {
			t.Fatal("disabled /metrics still exposed samples")
		}
	}
}

func TestMetricsNilRegistryRouteAbsent(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	cfg := testConfig()
	pool := keypool.New(st, keypool.Config{})
	h := New(Options{
		Config: cfg, Store: st, Pool: pool,
		Probe:    &probe.Worker{Store: st, Pool: pool},
		LogClean: &logclean.Worker{Store: st},
		Logs:     nopSink{}, Metrics: nil, Log: discardLogger(),
	})
	rec := httptest.NewRecorder()
	r := newReq("GET", "/metrics", "")
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /metrics with a nil registry = %d, want 404", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// admin failed-attempt brake
// ---------------------------------------------------------------------------

// TestAdminFailBrakeBlocks documents the current intended behavior: once an IP
// trips the brake it is blocked *before* the token compare, so even a correct
// token gets 429 until the window expires. Changing that must be deliberate.
func TestAdminFailBrakeBlocks(t *testing.T) {
	const maxFail = 3
	hn := newHarness(t, func(c *config.Config) {
		c.AdminMaxFailPerMin = maxFail
		c.AdminFailBlock = time.Minute
	})

	for i := 0; i < maxFail; i++ {
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", "wrong")
		if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d = %d, want 401", i+1, rec.Code)
		}
	}

	// Attempt maxFail+1 with a wrong token is now braked.
	r := newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", "wrong")
	rec := hn.do(r)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt %d = %d, want 429", maxFail+1, rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "too_many_failed_attempts") {
		t.Fatalf("429 body = %q, want too_many_failed_attempts", rec.Body.String())
	}

	// The correct token is ALSO braked while blocked (current behavior).
	r = newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("correct token while blocked = %d, want 429 (current intended behavior)", rec.Code)
	}
}

func TestAdminFailBrakeIsPerIP(t *testing.T) {
	const maxFail = 2
	hn := newHarness(t, func(c *config.Config) {
		c.AdminMaxFailPerMin = maxFail
		c.AdminFailBlock = time.Minute
	})
	for i := 0; i < maxFail+1; i++ {
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", "wrong")
		hn.do(r)
	}
	// A different peer must be unaffected.
	r := newReq("GET", "/admin/api/health", "")
	r.RemoteAddr = "198.51.100.4:5555"
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusOK {
		t.Fatalf("other IP with correct token = %d, want 200", rec.Code)
	}
}

func TestAdminFailBrakeResetOnSuccess(t *testing.T) {
	const maxFail = 3
	hn := newHarness(t, func(c *config.Config) {
		c.AdminMaxFailPerMin = maxFail
		c.AdminFailBlock = time.Minute
	})
	// One short of the limit, then succeed: the counter resets.
	for i := 0; i < maxFail-1; i++ {
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", "wrong")
		hn.do(r)
	}
	r := newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusOK {
		t.Fatalf("correct token below the limit = %d, want 200", rec.Code)
	}
	// Full budget again.
	for i := 0; i < maxFail; i++ {
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", "wrong")
		if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
			t.Fatalf("post-reset attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
}

func TestAdminFailBrakeDisabledByDefault(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) { c.AdminMaxFailPerMin = 0 })
	for i := 0; i < 20; i++ {
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", "wrong")
		if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d with the brake off = %d, want 401", i+1, rec.Code)
		}
	}
	r := newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusOK {
		t.Fatalf("correct token with the brake off = %d, want 200", rec.Code)
	}
}

// TestMetricsSharesAdminBrake records that /metrics and /admin/api share one
// FailLimiter, so guessing at /metrics also locks out /admin/api.
func TestMetricsSharesAdminBrake(t *testing.T) {
	const maxFail = 2
	hn := newHarness(t, func(c *config.Config) {
		c.MetricsEnabled = true
		c.MetricsAuth = true
		c.AdminMaxFailPerMin = maxFail
		c.AdminFailBlock = time.Minute
	})
	for i := 0; i < maxFail; i++ {
		r := newReq("GET", "/metrics", "")
		r.Header.Set("X-Admin-Token", "wrong")
		if rec := hn.do(r); rec.Code != http.StatusUnauthorized {
			t.Fatalf("metrics attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	r := newReq("GET", "/admin/api/health", "")
	r.Header.Set("X-Admin-Token", testAdminToken)
	if rec := hn.do(r); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("admin API after /metrics guessing = %d, want 429 (shared brake)", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// CORS
// ---------------------------------------------------------------------------

func TestCORS(t *testing.T) {
	const origin = "https://console.example.com"
	cases := []struct {
		name      string
		origins   []string
		reqOrigin string
		wantAllow string
		wantVary  string
	}{
		{"unconfigured emits nothing", nil, origin, "", ""},
		{"unconfigured with no Origin header", nil, "", "", ""},
		{"empty slice emits nothing", []string{}, origin, "", ""},
		{"wildcard", []string{"*"}, origin, "*", ""},
		{"wildcard with no Origin header", []string{"*"}, "", "*", ""},
		{"allowlist match reflects", []string{origin}, origin, origin, "Origin"},
		{"allowlist match is case-insensitive", []string{"https://CONSOLE.example.com"}, origin, origin, "Origin"},
		// Allowlist misses still vary on Origin, or a shared cache could serve
		// the no-CORS variant to an allowed origin (and vice versa).
		{"allowlist non-match still varies", []string{origin}, "https://evil.example.com", "", "Origin"},
		{"allowlist with no Origin header still varies", []string{origin}, "", "", "Origin"},
		{"multi allowlist second entry", []string{"https://a.example", origin}, origin, origin, "Origin"},
		{"wildcard anywhere in list wins", []string{"https://a.example", "*"}, "https://evil.example", "*", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t, func(c *config.Config) { c.CORSOrigins = tc.origins })
			r := newReq("POST", "/v1/chat/completions", chatBody)
			r.Header.Set("Authorization", "Bearer "+testAccessKey)
			if tc.reqOrigin != "" {
				r.Header.Set("Origin", tc.reqOrigin)
			}
			rec := hn.do(r)

			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.wantAllow {
				t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, tc.wantAllow)
			}
			if got := rec.Header().Get("Vary"); got != tc.wantVary {
				t.Fatalf("Vary = %q, want %q", got, tc.wantVary)
			}
			if tc.wantAllow == "" {
				for _, h := range []string{"Access-Control-Allow-Headers", "Access-Control-Allow-Methods"} {
					if v := rec.Header().Get(h); v != "" {
						t.Fatalf("%s = %q, want empty when the origin is not allowed", h, v)
					}
				}
			} else {
				if v := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(v, "X-Admin-Token") {
					t.Fatalf("Access-Control-Allow-Headers = %q, want it to include X-Admin-Token", v)
				}
				if v := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(v, "OPTIONS") {
					t.Fatalf("Access-Control-Allow-Methods = %q, want it to include OPTIONS", v)
				}
			}
		})
	}
}

// TestCORSVaryAddIfAbsent pins the Add-if-absent contract: an upstream Vary
// survives, and repeated application does not duplicate "Origin".
func TestCORSVaryAddIfAbsent(t *testing.T) {
	const origin = "https://console.example.com"
	rec := httptest.NewRecorder()
	rec.Header().Set("Vary", "Accept-Encoding")
	r := httptest.NewRequest("GET", "/v1/models", nil)
	r.Header.Set("Origin", "https://evil.example.com")

	applyCORS(rec, r, []string{origin})
	vary := strings.Join(rec.Header().Values("Vary"), ", ")
	if !strings.Contains(vary, "Accept-Encoding") {
		t.Fatalf("Vary = %q, upstream value was clobbered", vary)
	}
	if !strings.Contains(vary, "Origin") {
		t.Fatalf("Vary = %q, want Origin on an allowlist miss", vary)
	}

	applyCORS(rec, r, []string{origin})
	if got := strings.Count(strings.Join(rec.Header().Values("Vary"), ", "), "Origin"); got != 1 {
		t.Fatalf("Vary lists Origin %d times after re-application, want 1", got)
	}
}

func TestCORSOnlyOnAPIPaths(t *testing.T) {
	const origin = "https://console.example.com"
	hn := newHarness(t, func(c *config.Config) { c.CORSOrigins = []string{"*"} })
	for _, path := range []string{"/healthz", "/metrics", "/"} {
		r := newReq("GET", path, "")
		r.Header.Set("Origin", origin)
		rec := hn.do(r)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("%s emitted Access-Control-Allow-Origin = %q, want none", path, got)
		}
	}
	for _, path := range []string{"/v1/chat/completions", "/admin/api/health"} {
		r := newReq("GET", path, "")
		r.Header.Set("Origin", origin)
		rec := hn.do(r)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("%s Access-Control-Allow-Origin = %q, want *", path, got)
		}
	}
}

func TestOptionsPreflight(t *testing.T) {
	const origin = "https://console.example.com"
	for _, path := range []string{"/v1/chat/completions", "/v1", "/admin/api/settings"} {
		t.Run(path, func(t *testing.T) {
			hn := newHarness(t, func(c *config.Config) { c.CORSOrigins = []string{origin} })
			r := newReq("OPTIONS", path, "")
			r.Header.Set("Origin", origin)
			r.Header.Set("Access-Control-Request-Method", "POST")
			rec := hn.do(r)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("OPTIONS %s = %d, want 204", path, rec.Code)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Fatalf("preflight Access-Control-Allow-Origin = %q, want %q", got, origin)
			}
			if rec.Body.Len() != 0 {
				t.Fatalf("preflight body = %q, want empty", rec.Body.String())
			}
		})
	}
}

// TestOptionsPreflightNeedsNoAuth: preflights carry no credentials, so they must
// short-circuit before auth rather than 401.
func TestOptionsPreflightNeedsNoAuth(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) { c.CORSOrigins = []string{"*"} })
	rec := hn.do(newReq("OPTIONS", "/v1/chat/completions", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unauthenticated OPTIONS /v1 = %d, want 204", rec.Code)
	}
}

// TestOptionsPreflightRequiresCORSConfigured pins that "CORS_ORIGINS empty = no
// CORS" also covers preflight: with CORS off, OPTIONS falls through to the
// normal handler chain instead of being answered 204 unauthenticated. The
// short-circuit only exists to serve a configured browser origin.
func TestOptionsPreflightRequiresCORSConfigured(t *testing.T) {
	hn := newHarness(t, func(c *config.Config) { c.CORSOrigins = nil })
	for _, path := range []string{"/v1/chat/completions", "/admin/api/keys"} {
		rec := hn.do(newReq("OPTIONS", path, ""))
		if rec.Code == http.StatusNoContent {
			t.Fatalf("OPTIONS %s answered 204 with CORS off; preflight must require CORS_ORIGINS", path)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("OPTIONS %s emitted Access-Control-Allow-Origin = %q with CORS off", path, got)
		}
	}

	// With CORS configured, preflight is answered without credentials so the
	// browser can proceed to the real (authenticated) request.
	hn = newHarness(t, func(c *config.Config) { c.CORSOrigins = []string{"*"} })
	for _, path := range []string{"/v1/chat/completions", "/admin/api/keys"} {
		rec := hn.do(newReq("OPTIONS", path, ""))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("OPTIONS %s with CORS on = %d, want 204", path, rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("OPTIONS %s body = %q, want empty", path, rec.Body.String())
		}
	}
	// Non-API paths never get the short-circuit.
	if rec := hn.do(newReq("OPTIONS", "/healthz", "")); rec.Code == http.StatusNoContent {
		t.Fatal("OPTIONS /healthz = 204; the short-circuit should be /v1 + /admin/api only")
	}
}

// ---------------------------------------------------------------------------
// trusted proxies + per-IP rate limit
// ---------------------------------------------------------------------------

// TestSpoofedXFFCannotEvadeRateLimit is the core trusted-proxy guarantee: an
// untrusted direct peer's X-Forwarded-For must be ignored for rate limiting.
func TestSpoofedXFFCannotEvadeRateLimit(t *testing.T) {
	restoreTrustedProxies(t)
	hn := newHarness(t, func(c *config.Config) { c.GatewayRateLimitPerMin = 1 })

	first := newReq("POST", "/v1/chat/completions", chatBody)
	first.Header.Set("Authorization", "Bearer "+testAccessKey)
	first.Header.Set("X-Forwarded-For", "198.51.100.1")
	if rec := hn.do(first); rec.Code == http.StatusTooManyRequests {
		t.Fatalf("first request already rate limited: %q", rec.Body.String())
	}

	second := newReq("POST", "/v1/chat/completions", chatBody)
	second.Header.Set("Authorization", "Bearer "+testAccessKey)
	second.Header.Set("X-Forwarded-For", "198.51.100.2") // different spoofed client
	rec := hn.do(second)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request from the same untrusted peer = %d, want 429 (spoofed XFF must be ignored)", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "60" {
		t.Fatalf("Retry-After = %q, want 60", got)
	}
	if !strings.Contains(rec.Body.String(), "rate_limited") {
		t.Fatalf("429 body = %q, want a rate_limited gateway error", rec.Body.String())
	}
}

func TestSpoofedXRealIPCannotEvadeRateLimit(t *testing.T) {
	restoreTrustedProxies(t)
	hn := newHarness(t, func(c *config.Config) { c.GatewayRateLimitPerMin = 1 })
	for i, ip := range []string{"198.51.100.1", "198.51.100.2"} {
		r := newReq("POST", "/v1/chat/completions", chatBody)
		r.Header.Set("Authorization", "Bearer "+testAccessKey)
		r.Header.Set("X-Real-IP", ip)
		rec := hn.do(r)
		if i == 1 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("second request = %d, want 429 (spoofed X-Real-IP must be ignored)", rec.Code)
		}
	}
}

// TestTrustedProxyXFFIsHonored is the positive control: when the direct peer IS
// trusted, distinct forwarded clients get distinct rate-limit buckets — which is
// what makes the spoofing test above meaningful.
func TestTrustedProxyXFFIsHonored(t *testing.T) {
	restoreTrustedProxies(t)
	if err := ratelimit.SetTrustedProxies([]string{"203.0.113.7"}); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	hn := newHarness(t, func(c *config.Config) { c.GatewayRateLimitPerMin = 1 })

	for _, ip := range []string{"198.51.100.1", "198.51.100.2"} {
		r := newReq("POST", "/v1/chat/completions", chatBody)
		r.Header.Set("Authorization", "Bearer "+testAccessKey)
		r.Header.Set("X-Forwarded-For", ip)
		if rec := hn.do(r); rec.Code == http.StatusTooManyRequests {
			t.Fatalf("XFF %q from a trusted peer was rate limited; buckets should be per forwarded client", ip)
		}
	}
	// Same forwarded client twice does trip the limit.
	for i := 0; i < 2; i++ {
		r := newReq("POST", "/v1/chat/completions", chatBody)
		r.Header.Set("Authorization", "Bearer "+testAccessKey)
		r.Header.Set("X-Forwarded-For", "198.51.100.9")
		rec := hn.do(r)
		if i == 1 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("repeat forwarded client = %d, want 429", rec.Code)
		}
	}
}

func TestGatewayRateLimitAppliesBeforeAuth(t *testing.T) {
	restoreTrustedProxies(t)
	hn := newHarness(t, func(c *config.Config) { c.GatewayRateLimitPerMin = 1 })
	// No credentials at all: the first is 401, the second is braked by the limiter.
	if rec := hn.do(newReq("POST", "/v1/chat/completions", chatBody)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("first unauthenticated request = %d, want 401", rec.Code)
	}
	if rec := hn.do(newReq("POST", "/v1/chat/completions", chatBody)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second unauthenticated request = %d, want 429", rec.Code)
	}
}

func TestGatewayRateLimitDisabledByDefault(t *testing.T) {
	restoreTrustedProxies(t)
	hn := newHarness(t, nil) // GatewayRateLimitPerMin == 0
	for i := 0; i < 10; i++ {
		r := newReq("POST", "/v1/chat/completions", chatBody)
		r.Header.Set("Authorization", "Bearer "+testAccessKey)
		if rec := hn.do(r); rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d rate limited with the limit disabled", i+1)
		}
	}
}

func TestGatewayRateLimitDoesNotApplyToAdminOrHealth(t *testing.T) {
	restoreTrustedProxies(t)
	hn := newHarness(t, func(c *config.Config) { c.GatewayRateLimitPerMin = 1 })
	for i := 0; i < 5; i++ {
		if rec := hn.do(newReq("GET", "/healthz", "")); rec.Code != http.StatusOK {
			t.Fatalf("/healthz #%d = %d, want 200", i+1, rec.Code)
		}
		r := newReq("GET", "/admin/api/health", "")
		r.Header.Set("X-Admin-Token", testAdminToken)
		if rec := hn.do(r); rec.Code != http.StatusOK {
			t.Fatalf("/admin/api/health #%d = %d, want 200", i+1, rec.Code)
		}
	}
}

// restoreTrustedProxies snapshots the process-global trusted proxy set and puts
// the documented loopback default back after the test.
func restoreTrustedProxies(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		if err := ratelimit.SetTrustedProxies([]string{"127.0.0.0/8", "::1/128"}); err != nil {
			t.Fatalf("restoring trusted proxies: %v", err)
		}
	})
}

// ---------------------------------------------------------------------------
// route surface
// ---------------------------------------------------------------------------

func TestRootWithoutWebFS(t *testing.T) {
	hn := newHarness(t, nil)
	rec := hn.do(newReq("GET", "/", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "somanyapikeys gateway") {
		t.Fatalf("body = %q, want the no-UI placeholder", rec.Body.String())
	}
	if rec := hn.do(newReq("GET", "/nope", "")); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nope = %d, want 404", rec.Code)
	}
}

// TestUnauthenticatedRoutesAreOnlyHealthzAndRoot is a whole-surface sweep: any
// new route that answers 2xx without credentials should be a deliberate choice.
func TestUnauthenticatedRoutesAreOnlyHealthzAndRoot(t *testing.T) {
	hn := newHarness(t, nil)
	public := map[string]bool{"GET /healthz": true, "GET /": true}
	probes := []struct{ method, path string }{
		{"GET", "/healthz"},
		{"GET", "/"},
		{"GET", "/metrics"},
		{"GET", "/v1/models"},
		{"POST", "/v1/chat/completions"},
		{"POST", "/v1/embeddings"},
		{"GET", "/admin/api/health"},
		{"GET", "/admin/api/stats"},
		{"GET", "/admin/api/keys"},
		{"GET", "/admin/api/keys/export"},
		{"GET", "/admin/api/access-keys"},
		{"GET", "/admin/api/admin-token"},
		{"GET", "/admin/api/settings"},
		{"GET", "/admin/api/config"},
		{"GET", "/admin/api/endpoints"},
		{"GET", "/admin/api/logs/requests"},
	}
	for _, p := range probes {
		body := ""
		if p.method == "POST" {
			body = chatBody
		}
		rec := hn.do(newReq(p.method, p.path, body))
		key := p.method + " " + p.path
		ok2xx := rec.Code >= 200 && rec.Code < 300
		if ok2xx && !public[key] {
			t.Fatalf("%s answered %d without credentials; only %v should be public",
				key, rec.Code, keys(public))
		}
		if !ok2xx && public[key] {
			t.Fatalf("%s = %d, want 2xx (public route)", key, rec.Code)
		}
		if strings.Contains(rec.Body.String(), testAdminToken) ||
			strings.Contains(rec.Body.String(), testAccessKey) {
			t.Fatalf("%s leaked a secret in an unauthenticated response", key)
		}
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// ---------------------------------------------------------------------------
// access key expiry + token quota
// ---------------------------------------------------------------------------

func TestV1ExpiredAccessKeyIs401(t *testing.T) {
	hn := newHarness(t, nil)
	ctx := context.Background()
	const expiredKey = "sk-gw-expired-access-key-0000000"
	ak, err := hn.st.CreateAccessKey(ctx, "expired", expiredKey)
	if err != nil {
		t.Fatalf("CreateAccessKey: %v", err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if err := hn.st.SetAccessKeyExpiresAt(ctx, ak.ID, &past); err != nil {
		t.Fatalf("SetAccessKeyExpiresAt: %v", err)
	}

	r := newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer "+expiredKey)
	rec := hn.do(r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired key = %d, want 401 (body %q)", rec.Code, rec.Body.String())
	}
	// Same body as any wrong key: expiry must not be distinguishable.
	if !strings.Contains(rec.Body.String(), "invalid_api_key") {
		t.Fatalf("401 body = %q, want the standard invalid_api_key error", rec.Body.String())
	}

	// The still-future twin keeps working.
	future := time.Now().UTC().Add(time.Hour)
	ak2, err := hn.st.CreateAccessKey(ctx, "future", "sk-gw-future-access-key-00000000")
	if err != nil {
		t.Fatal(err)
	}
	if err := hn.st.SetAccessKeyExpiresAt(ctx, ak2.ID, &future); err != nil {
		t.Fatal(err)
	}
	r = newReq("POST", "/v1/chat/completions", chatBody)
	r.Header.Set("Authorization", "Bearer sk-gw-future-access-key-00000000")
	if rec := hn.do(r); rec.Code == http.StatusUnauthorized {
		t.Fatalf("future-expiry key got 401: %q", rec.Body.String())
	}
}

func TestV1TokenQuota(t *testing.T) {
	cases := []struct {
		name    string
		quota   int64
		used    int64
		want429 bool
	}{
		{"under quota", 1000, 5, false},
		{"unlimited quota ignores usage", 0, 999999, false},
		{"at quota", 100, 100, true},
		{"over quota", 100, 150, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t, nil)
			ctx := context.Background()
			const key = "sk-gw-quota-access-key-000000000"
			ak, err := hn.st.CreateAccessKey(ctx, "quota", key)
			if err != nil {
				t.Fatal(err)
			}
			if err := hn.st.SetAccessKeyTokenQuota(ctx, ak.ID, tc.quota); err != nil {
				t.Fatal(err)
			}
			if tc.used > 0 {
				// Accumulate usage the way production does: through the log pipeline.
				if err := hn.st.InsertRequestLog(ctx, store.RequestLog{
					RequestID: "seed", Success: true, TotalTokens: tc.used, AccessKeyID: &ak.ID,
				}); err != nil {
					t.Fatal(err)
				}
			}
			r := newReq("POST", "/v1/chat/completions", chatBody)
			r.Header.Set("Authorization", "Bearer "+key)
			rec := hn.do(r)
			if tc.want429 {
				if rec.Code != http.StatusTooManyRequests {
					t.Fatalf("code = %d, want 429 (body %q)", rec.Code, rec.Body.String())
				}
				body := rec.Body.String()
				if !strings.Contains(body, `"code":"quota_exceeded"`) || !strings.Contains(body, `"type":"tokens"`) {
					t.Fatalf("429 body = %q, want quota_exceeded/tokens error JSON", body)
				}
				return
			}
			if rec.Code == http.StatusTooManyRequests || rec.Code == http.StatusUnauthorized {
				t.Fatalf("code = %d, want the request to reach the proxy (body %q)", rec.Code, rec.Body.String())
			}
		})
	}
}
