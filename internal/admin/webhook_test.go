package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/azoway/somanyapikeys/internal/notify"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebhookTestHandler(t *testing.T) {
	// nil notifier → 503
	a := &API{}
	rec := httptest.NewRecorder()
	a.testWebhook(rec, httptest.NewRequest(http.MethodPost, "/admin/api/webhook/test", nil))
	if rec.Code != 503 {
		t.Fatalf("nil notifier code=%d", rec.Code)
	}

	// no URL configured → 400
	a = &API{Notify: notify.New(nil, nil)}
	rec = httptest.NewRecorder()
	a.testWebhook(rec, httptest.NewRequest(http.MethodPost, "/admin/api/webhook/test", nil))
	if rec.Code != 400 {
		t.Fatalf("unconfigured code=%d body=%s", rec.Code, rec.Body.String())
	}

	// configured → posts synchronously, 200 (Transport stub; sandbox cannot bind ports)
	var posts atomic.Int64
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		posts.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	nt := notify.New(client, nil)
	nt.SetURL("https://hooks.example.com/x")
	nt.SetFormat(notify.FormatGeneric)
	a = &API{Notify: nt}
	rec = httptest.NewRecorder()
	a.testWebhook(rec, httptest.NewRequest(http.MethodPost, "/admin/api/webhook/test", nil))
	if rec.Code != 200 {
		t.Fatalf("ok code=%d body=%s", rec.Code, rec.Body.String())
	}
	if posts.Load() != 1 {
		t.Fatalf("posts=%d", posts.Load())
	}

	// upstream failure → 502
	failing := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	nt2 := notify.New(failing, nil)
	nt2.SetURL("https://hooks.example.com/x")
	a = &API{Notify: nt2}
	rec = httptest.NewRecorder()
	a.testWebhook(rec, httptest.NewRequest(http.MethodPost, "/admin/api/webhook/test", nil))
	if rec.Code != 502 {
		t.Fatalf("fail code=%d body=%s", rec.Code, rec.Body.String())
	}
}
