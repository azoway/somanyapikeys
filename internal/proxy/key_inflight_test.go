package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubClient intercepts upstream calls at the Transport layer (no sockets: the
// sandbox running these tests cannot bind ports, and a Transport stub exercises
// the same forward() path).
func stubClient(rt roundTripFunc) *http.Client {
	return &http.Client{Transport: rt}
}

func jsonResp(status int, body string) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestKeyInflightLimiterCounts(t *testing.T) {
	var l keyInflightLimiter
	for i := 0; i < 2; i++ {
		if !l.tryAcquire(1, 2) {
			t.Fatalf("slot %d under max=2 must acquire", i+1)
		}
	}
	if l.tryAcquire(1, 2) {
		t.Fatal("third acquire must fail at max=2")
	}
	// Independent key ids.
	if !l.tryAcquire(2, 1) {
		t.Fatal("other key must be independent")
	}
	l.release(1)
	if !l.tryAcquire(1, 2) {
		t.Fatal("released slot must be reusable")
	}
	l.release(1)
	l.release(1)
	l.release(2)
	if len(l.n) != 0 {
		t.Fatalf("drained limiter must not retain entries: %v", l.n)
	}
}

// setMaxInflight sets the cap on the key with the given priority.
func setMaxInflight(t *testing.T, env *proxyEnv, prio, n int) {
	t.Helper()
	k := keyByPriority(t, env.st, prio)
	if err := env.st.SetKeyMaxInflight(context.Background(), k.ID, n); err != nil {
		t.Fatalf("SetKeyMaxInflight: %v", err)
	}
}

func TestKeyInflightFullSkipsToNextKey(t *testing.T) {
	env := newProxyEnv(t)
	keyA := "sk-test-key-aaaa0001"
	keyB := "sk-test-key-bbbb0002"
	gate := make(chan struct{})
	started := make(chan struct{})
	env.h.HTTPClient = stubClient(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") == "Bearer "+keyA {
			started <- struct{}{}
			<-gate
			return jsonResp(200, `{"id":"a"}`), nil
		}
		return jsonResp(200, `{"id":"b"}`), nil
	})
	env.addKey(t, "https://up-key-inflight.example/v1", keyA, 200)
	env.addKey(t, "https://up-key-inflight.example/v1", keyB, 100)
	setMaxInflight(t, env, 200, 1)

	// Request 1 occupies key A's only slot.
	rec1 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.h.ServeHTTP(rec1, chatReq(`{"model":"m"}`))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request 1 never reached upstream")
	}

	// Request 2 must skip key A immediately (no wait) and succeed on key B.
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(`{"model":"m"}`))
	if rec2.Code != 200 || !strings.Contains(rec2.Body.String(), `"id":"b"`) {
		t.Fatalf("request 2 code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if !env.sink.hasAction("skip_key_inflight") {
		t.Fatalf("want skip_key_inflight, actions=%v", env.sink.actions())
	}
	// Skipping is not a key failure.
	if k := keyByPriority(t, env.st, 200); k.FailCount != 0 {
		t.Fatalf("skipped key must not be blamed, fail_count=%d", k.FailCount)
	}

	close(gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("request 1 did not finish")
	}
	if rec1.Code != 200 || !strings.Contains(rec1.Body.String(), `"id":"a"`) {
		t.Fatalf("request 1 code=%d body=%s", rec1.Code, rec1.Body.String())
	}
}

func TestKeyInflightAllFullReturns503(t *testing.T) {
	env := newProxyEnv(t)
	gate := make(chan struct{})
	started := make(chan struct{})
	env.h.HTTPClient = stubClient(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-gate
		return jsonResp(200, `{"id":"ok"}`), nil
	})
	env.addKey(t, "https://up-key-503.example/v1", "sk-test-key-aaaa0001", 100)
	setMaxInflight(t, env, 100, 1)

	rec1 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.h.ServeHTTP(rec1, chatReq(`{"model":"m"}`))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request 1 never reached upstream")
	}

	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(`{"model":"m"}`))
	if rec2.Code != 503 || !strings.Contains(rec2.Body.String(), "key_inflight_full") {
		t.Fatalf("code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if got := rec2.Header().Get("Retry-After"); got != "2" {
		t.Fatalf("Retry-After=%q want 2", got)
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

func TestKeyInflightStreamHoldsSlotUntilBodyDone(t *testing.T) {
	env := newProxyEnv(t)
	gate := make(chan struct{})
	started := make(chan struct{})
	env.h.HTTPClient = stubClient(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"stream":true`) {
			return jsonResp(200, `{"id":"ok"}`), nil
		}
		// Stream whose body stays open until gate closes: headers return
		// immediately, [DONE] only arrives later — like a live SSE response.
		pr, pw := io.Pipe()
		go func() {
			_, _ = io.WriteString(pw, "data: {\"choices\":[]}\n\n")
			started <- struct{}{}
			<-gate
			_, _ = io.WriteString(pw, "data: [DONE]\n\n")
			_ = pw.Close()
		}()
		h := http.Header{}
		h.Set("Content-Type", "text/event-stream")
		return &http.Response{StatusCode: 200, Header: h, Body: pr}, nil
	})
	env.addKey(t, "https://up-key-stream.example/v1", "sk-test-key-aaaa0001", 100)
	setMaxInflight(t, env, 100, 1)

	// Stream holds the key slot for its whole body lifetime (headers already sent).
	rec1 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.h.ServeHTTP(rec1, chatReq(`{"model":"m","stream":true}`))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("stream never reached upstream")
	}

	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, chatReq(`{"model":"m"}`))
	if rec2.Code != 503 || !strings.Contains(rec2.Body.String(), "key_inflight_full") {
		t.Fatalf("mid-stream request code=%d body=%s", rec2.Code, rec2.Body.String())
	}

	close(gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not finish")
	}
	if rec1.Code != 200 || !strings.Contains(rec1.Body.String(), "[DONE]") {
		t.Fatalf("stream code=%d body=%q", rec1.Code, rec1.Body.String())
	}

	// Stream body closed → slot released → next request goes through.
	rec3 := httptest.NewRecorder()
	env.h.ServeHTTP(rec3, chatReq(`{"model":"m"}`))
	if rec3.Code != 200 || !strings.Contains(rec3.Body.String(), `"id":"ok"`) {
		t.Fatalf("post-stream request code=%d body=%s", rec3.Code, rec3.Body.String())
	}
}
