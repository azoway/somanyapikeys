package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/auth"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/store"
)

// memSink captures request/schedule logs in memory for assertions.
type memSink struct {
	mu     sync.Mutex
	reqs   []store.RequestLog
	scheds []store.ScheduleLog
}

func (m *memSink) InsertRequestLog(_ context.Context, l store.RequestLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reqs = append(m.reqs, l)
	return nil
}

func (m *memSink) InsertScheduleLog(_ context.Context, l store.ScheduleLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheds = append(m.scheds, l)
	return nil
}

func (m *memSink) actions() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.scheds))
	for _, s := range m.scheds {
		out = append(out, s.Action)
	}
	return out
}

func (m *memSink) hasAction(a string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.scheds {
		if s.Action == a {
			return true
		}
	}
	return false
}

func (m *memSink) findActions(a string) []store.ScheduleLog {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.ScheduleLog
	for _, s := range m.scheds {
		if s.Action == a {
			out = append(out, s)
		}
	}
	return out
}

func (m *memSink) lastReq() (store.RequestLog, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.reqs) == 0 {
		return store.RequestLog{}, false
	}
	return m.reqs[len(m.reqs)-1], true
}

type proxyEnv struct {
	st   *store.Store
	sink *memSink
	h    *Handler
}

// requireSockets skips tests that need a real listener when the environment
// denies binds (sandboxed test runs cannot bind ports; httptest.NewServer
// would panic and abort the whole test binary). Full socket coverage still
// runs in CI / normal dev environments.
func requireSockets(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind sockets in this environment: %v", err)
	}
	_ = l.Close()
}

func newProxyEnv(t *testing.T) *proxyEnv {
	t.Helper()
	// httptest upstreams live on 127.0.0.1
	st, err := store.OpenWithOptions(filepath.Join(t.TempDir(), "proxy.db"),
		store.OpenOptions{AllowPrivateEndpoints: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sink := &memSink{}
	h := &Handler{
		HTTPClient: NewHTTPClient(0, 0),
		Pool:       keypool.New(st, keypool.Config{}),
		Store:      st,
		Logs:       sink,
		MaxSwitch:  4,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return &proxyEnv{st: st, sink: sink, h: h}
}

// addKey imports secret at prio on the endpoint for baseURL (created if new).
// Distinct priorities keep candidate order deterministic (higher prio first).
func (e *proxyEnv) addKey(t *testing.T, baseURL, secret string, prio int) {
	t.Helper()
	ctx := context.Background()
	norm := strings.TrimRight(baseURL, "/")
	var epID int64
	eps, err := e.st.ListEndpoints(ctx)
	if err != nil {
		t.Fatalf("list endpoints: %v", err)
	}
	for _, ep := range eps {
		if ep.BaseURL == norm {
			epID = ep.ID
			break
		}
	}
	if epID == 0 {
		ep, err := e.st.CreateEndpoint(ctx, norm, baseURL)
		if err != nil {
			t.Fatalf("create endpoint: %v", err)
		}
		epID = ep.ID
	}
	res, err := e.st.ImportKeys(ctx, store.ImportOpts{
		Keys: []string{secret}, EndpointID: epID, Priority: prio,
	})
	if err != nil || res.Inserted != 1 {
		t.Fatalf("import key: res=%+v err=%v", res, err)
	}
}

func keyByPriority(t *testing.T, st *store.Store, prio int) store.APIKey {
	t.Helper()
	keys, _, err := st.ListKeys(context.Background(), store.KeyFilter{Limit: 100})
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	for _, k := range keys {
		if k.Priority == prio {
			return k
		}
	}
	t.Fatalf("no key with priority %d", prio)
	return store.APIKey{}
}

func chatReq(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func responsesReq(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

// TestResponsesAPIRotationUsageMapping exercises /v1/responses end-to-end through
// forward(): 401 on key A rotates to key B, the model map rewrites the upstream
// model, and usage is read from the Responses field scheme (input/output_tokens).
func TestResponsesAPIRotationUsageMapping(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	keyA := "sk-test-key-aaaa0001"
	keyB := "sk-test-key-bbbb0002"
	var gotModel, gotPath string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+keyA {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid api key","type":"invalid_request_error"}}`)
			return
		}
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if v, ok := m["model"].(string); ok {
			gotModel = v
		}
		// Responses API request must not carry chat-only stream_options.
		if _, bad := m["stream_options"]; bad {
			t.Errorf("upstream received stream_options on /v1/responses")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_ok","object":"response","usage":{"input_tokens":40,"output_tokens":60,"total_tokens":100}}`)
	}))
	defer up.Close()
	// Production endpoints are base_url.../v1; forward() strips the client
	// /v1 prefix and appends the remainder to base, so the upstream sees
	// /v1/responses. A bare httptest root would yield /responses instead.
	base := up.URL + "/v1"
	env.addKey(t, base, keyA, 200)
	env.addKey(t, base, keyB, 100)
	if _, err := env.st.CreateModelMap(context.Background(), "client-model", "upstream-model", 0, ""); err != nil {
		t.Fatalf("create model map: %v", err)
	}

	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, responsesReq(`{"model":"client-model","input":"hi"}`))

	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"resp_ok"`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotPath != "/v1/responses" {
		t.Fatalf("upstream path=%q want /v1/responses", gotPath)
	}
	if gotModel != "upstream-model" {
		t.Fatalf("upstream model=%q want upstream-model (map not applied)", gotModel)
	}
	lr, ok := env.sink.lastReq()
	if !ok || !lr.Success || lr.PromptTokens != 40 || lr.CompletionTokens != 60 || lr.TotalTokens != 100 || lr.Attempts != 2 {
		t.Fatalf("request log %+v ok=%v", lr, ok)
	}
}

func TestKeyRotation401Then200(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	keyA := "sk-test-key-aaaa0001"
	keyB := "sk-test-key-bbbb0002"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+keyA {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"ok","usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`)
	}))
	defer up.Close()
	env.addKey(t, up.URL, keyA, 200)
	env.addKey(t, up.URL, keyB, 100)

	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m"}`))

	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"ok"`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !env.sink.hasAction("fail_switch") || !env.sink.hasAction("success") {
		t.Fatalf("actions=%v", env.sink.actions())
	}
	if k := keyByPriority(t, env.st, 200); k.FailCount != 1 {
		t.Fatalf("key A fail_count=%d want 1", k.FailCount)
	}
	if k := keyByPriority(t, env.st, 100); k.SuccessCount != 1 {
		t.Fatalf("key B success_count=%d want 1", k.SuccessCount)
	}
	lr, ok := env.sink.lastReq()
	if !ok || !lr.Success || lr.TotalTokens != 3 || lr.Attempts != 2 {
		t.Fatalf("request log %+v ok=%v", lr, ok)
	}
}

func TestRetryAfterPropagatedOn429Final(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"rate limit exceeded"}}`)
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 200)
	env.addKey(t, up.URL, "sk-test-key-bbbb0002", 100)

	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m"}`))

	if rec.Code != 429 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "7" {
		t.Fatalf("Retry-After=%q want 7", got)
	}
	if got := rec.Header().Get("X-Gateway-Key-Switches"); got != "2" {
		t.Fatalf("key switches=%q want 2", got)
	}
	if !env.sink.hasAction("fail_switch") || !env.sink.hasAction("fail_final") {
		t.Fatalf("actions=%v", env.sink.actions())
	}
	if a, b := keyByPriority(t, env.st, 200), keyByPriority(t, env.st, 100); a.FailCount != 1 || b.FailCount != 1 {
		t.Fatalf("fail counts a=%d b=%d want 1/1", a.FailCount, b.FailCount)
	}
}

func TestSSEPassThroughByteExact(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	frames := []string{
		"data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n",
		"data: {\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4,\"total_tokens\":7}}\n\n",
		"data: [DONE]\n\n",
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		f, _ := w.(http.Flusher)
		for _, fr := range frames {
			_, _ = io.WriteString(w, fr)
			if f != nil {
				f.Flush()
			}
		}
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m","stream":true}`))

	if rec.Code != 200 {
		t.Fatalf("code=%d", rec.Code)
	}
	if got, want := rec.Body.String(), strings.Join(frames, ""); got != want {
		t.Fatalf("stream not byte-exact:\ngot:  %q\nwant: %q", got, want)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type=%q", ct)
	}
	lr, ok := env.sink.lastReq()
	if !ok || !lr.Success || lr.PromptTokens != 3 || lr.CompletionTokens != 4 || lr.TotalTokens != 7 {
		t.Fatalf("usage capture %+v ok=%v", lr, ok)
	}
	if k := keyByPriority(t, env.st, 100); k.SuccessCount != 1 {
		t.Fatalf("success_count=%d want 1", k.SuccessCount)
	}
}

func TestClientCancelNotBlamedOnKey(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	started := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // drain so the server detects client disconnect
		close(started)
		<-r.Context().Done()
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-cancel01", 100)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m"}`).WithContext(ctx))

	if k := keyByPriority(t, env.st, 100); k.FailCount != 0 {
		t.Fatalf("client cancel must not blame key, fail_count=%d", k.FailCount)
	}
	if !env.sink.hasAction("client_cancel") {
		t.Fatalf("want client_cancel, actions=%v", env.sink.actions())
	}
	if env.sink.hasAction("fail_switch") || env.sink.hasAction("fail_final") {
		t.Fatalf("no failure actions expected, actions=%v", env.sink.actions())
	}
	lr, ok := env.sink.lastReq()
	if !ok || lr.StatusCode != 499 {
		t.Fatalf("request log %+v ok=%v want status 499", lr, ok)
	}
}

func TestStreamAcquiresInflightLimiter(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	env.h.EndpointModelMaxInflight = 1 // wait=0 → fail fast when full
	gate := make(chan struct{})
	started := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		started <- struct{}{}
		<-gate
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	body := `{"model":"m","stream":true}`
	rec1 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.h.ServeHTTP(rec1, chatReq(body))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("stream 1 never reached upstream")
	}

	// Stream 1 holds the endpoint+model slot; a second stream must be rejected.
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(body))
	if rec2.Code != 503 {
		t.Fatalf("second stream code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if got := rec2.Header().Get("Retry-After"); got != "2" {
		t.Fatalf("Retry-After=%q want 2", got)
	}
	if !strings.Contains(rec2.Body.String(), "capacity_queued") {
		t.Fatalf("body=%s", rec2.Body.String())
	}

	close(gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream 1 did not finish")
	}
	if rec1.Code != 200 || !strings.Contains(rec1.Body.String(), "[DONE]") {
		t.Fatalf("stream 1 code=%d body=%q", rec1.Code, rec1.Body.String())
	}
}

func TestInflightFullSwitchesToOtherEndpoint(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	env.h.EndpointModelMaxInflight = 1
	gate := make(chan struct{})
	started := make(chan struct{})
	up1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-gate
		_, _ = io.WriteString(w, `{"id":"one"}`)
	}))
	defer up1.Close()
	up2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"two"}`)
	}))
	defer up2.Close()
	env.addKey(t, up1.URL, "sk-test-key-aaaa0001", 200)
	env.addKey(t, up2.URL, "sk-test-key-bbbb0002", 100)

	rec1 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.h.ServeHTTP(rec1, chatReq(`{"model":"m"}`))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request 1 never reached upstream 1")
	}

	// Endpoint 1 slot is held; request 2 must skip to endpoint 2 instead of 503ing.
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(`{"model":"m"}`))
	if rec2.Code != 200 || !strings.Contains(rec2.Body.String(), `"id":"two"`) {
		t.Fatalf("request 2 code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if !env.sink.hasAction("fail_switch_endpoint") {
		t.Fatalf("want fail_switch_endpoint, actions=%v", env.sink.actions())
	}

	close(gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("request 1 did not finish")
	}
	if rec1.Code != 200 {
		t.Fatalf("request 1 code=%d", rec1.Code)
	}
}

func TestNonStreamTimeout(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	env.h.NonStreamTimeout = 100 * time.Millisecond
	env.h.MaxSwitch = 1
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // drain so the server detects client disconnect
		<-r.Context().Done()               // stall until the proxy gives up
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	start := time.Now()
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m"}`))
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Fatalf("request hung for %v", elapsed)
	}
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "upstream timeout") {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	fails := env.sink.findActions("fail_switch")
	if len(fails) != 1 || !strings.Contains(fails[0].Message, "upstream timeout") {
		t.Fatalf("schedule fails=%+v", fails)
	}
	if k := keyByPriority(t, env.st, 100); k.FailCount != 1 {
		t.Fatalf("fail_count=%d want 1", k.FailCount)
	}
}

func TestStreamIdleTimeout(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	env.h.StreamIdleTimeout = 120 * time.Millisecond
	env.h.MaxSwitch = 1
	first := "data: {\"choices\":[]}\n\n"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // drain so the server detects client disconnect
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, first)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done() // stall mid-stream until the watchdog cancels us
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	start := time.Now()
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, chatReq(`{"model":"m","stream":true}`))
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Fatalf("stream hung for %v", elapsed)
	}
	if rec.Code != 200 || rec.Body.String() != first {
		t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
	}
	lr, ok := env.sink.lastReq()
	if !ok || !strings.Contains(lr.ErrorMessage, "idle timeout") {
		t.Fatalf("request log %+v ok=%v", lr, ok)
	}
	if k := keyByPriority(t, env.st, 100); k.FailCount != 1 {
		t.Fatalf("fail_count=%d want 1", k.FailCount)
	}
}

func TestBodyRewritePreservesNumbers(t *testing.T) {
	out, ok := rewriteModelInBody([]byte(`{"model":"a","seed":9007199254740993,"temperature":0.10}`), "b")
	if !ok {
		t.Fatal("expected rewrite")
	}
	if !strings.Contains(string(out), "9007199254740993") || !strings.Contains(string(out), "0.10") {
		t.Fatalf("numbers corrupted: %s", out)
	}
	out2, ok2 := injectStreamIncludeUsage([]byte(`{"stream":true,"seed":9007199254740993}`))
	if !ok2 || !strings.Contains(string(out2), "9007199254740993") {
		t.Fatalf("inject corrupted numbers: %s", out2)
	}
}

func TestNewHTTPClientTimeoutParam(t *testing.T) {
	c := NewHTTPClient(5*time.Second, 0)
	if got := c.Transport.(*http.Transport).ResponseHeaderTimeout; got != 5*time.Second {
		t.Fatalf("ResponseHeaderTimeout=%v want 5s", got)
	}
	if c.Timeout != 0 {
		t.Fatalf("client Timeout=%v want 0", c.Timeout)
	}
	c0 := NewHTTPClient(0, 0)
	if got := c0.Transport.(*http.Transport).ResponseHeaderTimeout; got != 120*time.Second {
		t.Fatalf("default ResponseHeaderTimeout=%v want 120s", got)
	}
}

func TestGuardedClientDialGuard(t *testing.T) {
	requireSockets(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer up.Close()

	var mu sync.Mutex
	var dialed []string
	allow := NewGuardedHTTPClient(0, 0, func(network, address string) error {
		mu.Lock()
		dialed = append(dialed, address)
		mu.Unlock()
		return nil
	})
	resp, err := allow.Get(up.URL)
	if err != nil {
		t.Fatalf("allowed get: %v", err)
	}
	_ = resp.Body.Close()
	mu.Lock()
	sawDial := len(dialed) > 0 && strings.HasPrefix(dialed[0], "127.0.0.1:")
	mu.Unlock()
	if !sawDial {
		t.Fatalf("guard did not see resolved dial address: %v", dialed)
	}

	deny := NewGuardedHTTPClient(0, 0, func(network, address string) error {
		return errors.New("blocked by guard")
	})
	if _, err := deny.Get(up.URL); err == nil || !strings.Contains(err.Error(), "blocked by guard") {
		t.Fatalf("want guard block, got %v", err)
	}
}

func TestGuardedClientRedirects(t *testing.T) {
	requireSockets(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	tu, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redir.Close()

	// Guard runs on DialContext after DNS (ip:port). Denying the target port
	// must still refuse the redirect hop.
	c := NewGuardedHTTPClient(0, 0, func(network, address string) error {
		if strings.HasSuffix(address, ":"+tu.Port()) {
			return errors.New("target denied")
		}
		return nil
	})
	if _, err := c.Get(redir.URL); err == nil || !strings.Contains(err.Error(), "target denied") {
		t.Fatalf("want redirect refusal, got %v", err)
	}

	// Production-style guard rejects unresolved hostnames. Redirect Location
	// hosts are hostnames before dial — CheckRedirect must not call the guard
	// with them, or every public redirect would fail.
	prodStyle := NewGuardedHTTPClient(0, 0, func(network, address string) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			host = address
		}
		if net.ParseIP(host) == nil {
			return errors.New("unresolved address")
		}
		return nil
	})
	resp, err := prodStyle.Get(redir.URL)
	if err != nil {
		t.Fatalf("hostname redirect must succeed under ip-only guard: %v", err)
	}
	_ = resp.Body.Close()

	loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer loop.Close()
	allowAll := NewGuardedHTTPClient(0, 0, func(network, address string) error { return nil })
	if _, err := allowAll.Get(loop.URL); err == nil || !strings.Contains(err.Error(), "stopped after 5 redirects") {
		t.Fatalf("want redirect cap, got %v", err)
	}
}

// withAccessKey attaches AccessKeyAuth to the request context the way
// auth.RequireBearerMulti does in production.
func withAccessKey(r *http.Request, a *store.AccessKeyAuth) *http.Request {
	return r.WithContext(auth.WithAccessKeyAuth(r.Context(), a))
}

func TestModelAllowlistBlocksWithoutUpstreamCall(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	var upstreamCalls atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		_, _ = io.WriteString(w, `{"id":"ok"}`)
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	ak := &store.AccessKeyAuth{ID: 7, AllowedModels: []string{"allowed-model"}}
	cases := []struct {
		name  string
		model string
	}{
		{"unlisted model", `{"model":"forbidden-model"}`},
		{"empty model with allowlist", `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			env.h.ServeHTTP(rec, withAccessKey(chatReq(tc.model), ak))

			if rec.Code != http.StatusForbidden {
				t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
			}
			body := rec.Body.String()
			if !strings.Contains(body, `"code":"model_not_allowed"`) || !strings.Contains(body, `"message"`) {
				t.Fatalf("403 body=%s, want an OpenAI-style model_not_allowed error", body)
			}
			if n := upstreamCalls.Load(); n != 0 {
				t.Fatalf("upstream called %d times; a disallowed model must not reach any key", n)
			}
			lr, ok := env.sink.lastReq()
			if !ok || lr.Success || lr.StatusCode != 403 {
				t.Fatalf("request log %+v ok=%v want success=false status=403", lr, ok)
			}
			if lr.AccessKeyID == nil || *lr.AccessKeyID != 7 {
				t.Fatalf("request log access_key_id=%v want 7", lr.AccessKeyID)
			}
			if lr.KeyID != nil {
				t.Fatalf("blocked request must not be attributed to an upstream key: %+v", lr)
			}
		})
	}
	// No key blame either.
	if k := keyByPriority(t, env.st, 100); k.FailCount != 0 || k.SuccessCount != 0 {
		t.Fatalf("upstream key counters moved: fail=%d success=%d", k.FailCount, k.SuccessCount)
	}
}

func TestServeModelsHonorsAllowlist(t *testing.T) {
	env := newProxyEnv(t)
	ctx := context.Background()
	if _, err := env.st.CreateModelMap(ctx, "allowed-model", "up-a", 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.CreateModelMap(ctx, "secret-model", "up-b", 0, ""); err != nil {
		t.Fatal(err)
	}

	// Restricted key: only allowed-model is listed.
	ak := &store.AccessKeyAuth{ID: 9, AllowedModels: []string{"allowed-model"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	env.h.ServeHTTP(rec, withAccessKey(req, ak))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Data[0].ID != "allowed-model" {
		t.Fatalf("filtered models=%+v want only allowed-model", body.Data)
	}
	lr, ok := env.sink.lastReq()
	if !ok || lr.AccessKeyID == nil || *lr.AccessKeyID != 9 {
		t.Fatalf("attribution: %+v ok=%v", lr, ok)
	}

	// Empty allowlist (or no access-key context) still returns the full catalog.
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if rec2.Code != 200 {
		t.Fatalf("code=%d", rec2.Code)
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) < 2 {
		t.Fatalf("unfiltered catalog size=%d want >=2", len(body.Data))
	}
}

func TestModelAllowlistPassAndAttribution(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"ok","usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`)
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	ak := &store.AccessKeyAuth{ID: 42, AllowedModels: []string{"allowed-model"}}
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, withAccessKey(chatReq(`{"model":"allowed-model"}`), ak))

	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	lr, ok := env.sink.lastReq()
	if !ok || !lr.Success || lr.TotalTokens != 3 {
		t.Fatalf("request log %+v ok=%v", lr, ok)
	}
	if lr.AccessKeyID == nil || *lr.AccessKeyID != 42 {
		t.Fatalf("attribution lost: access_key_id=%v want 42", lr.AccessKeyID)
	}

	// Without an access key on the context (legacy gateway token), no attribution.
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(`{"model":"any-model"}`))
	if rec2.Code != 200 {
		t.Fatalf("legacy call code=%d", rec2.Code)
	}
	lr2, _ := env.sink.lastReq()
	if lr2.AccessKeyID != nil {
		t.Fatalf("legacy call must have nil access_key_id: %+v", lr2)
	}
}

func TestEmptyAllowlistAdmitsAllModels(t *testing.T) {
	requireSockets(t)
	env := newProxyEnv(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"ok"}`)
	}))
	defer up.Close()
	env.addKey(t, up.URL, "sk-test-key-aaaa0001", 100)

	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, withAccessKey(chatReq(`{"model":"whatever"}`), &store.AccessKeyAuth{ID: 5}))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	lr, ok := env.sink.lastReq()
	if !ok || lr.AccessKeyID == nil || *lr.AccessKeyID != 5 {
		t.Fatalf("request log %+v ok=%v want access_key_id=5", lr, ok)
	}
}
