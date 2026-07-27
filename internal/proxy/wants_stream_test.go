package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/store"
)

func TestWantsStreamBodyWinsOverAccept(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	r.Header.Set("Accept", "text/event-stream")
	if wantsStream([]byte(`{"stream":false,"model":"x"}`), r) {
		t.Fatal("explicit stream:false must win over Accept: text/event-stream")
	}
	if !wantsStream([]byte(`{"stream":true,"model":"x"}`), r) {
		t.Fatal("stream:true must stream")
	}
	// No stream field: Accept is the fallback.
	if !wantsStream([]byte(`{"model":"x"}`), r) {
		t.Fatal("Accept fallback when body has no stream field")
	}
	r2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	if wantsStream([]byte(`{"model":"x"}`), r2) {
		t.Fatal("no stream field and no Accept must be non-stream")
	}
}

func TestBlameKeyForClientError(t *testing.T) {
	// Pure client 404 / 400 must not blame the key.
	if blameKeyForClientError(404, keypool.ClassifyResult{Status: store.StatusError, Retryable: true}) {
		t.Fatal("404 resource miss must not blame key")
	}
	if blameKeyForClientError(400, keypool.ClassifyResult{Status: store.StatusError, Retryable: true}) {
		t.Fatal("generic 400 must not blame key")
	}
	// Auth / rate / capacity still blame.
	if !blameKeyForClientError(401, keypool.ClassifyResult{Status: store.StatusInvalid, Disable: true, Retryable: true}) {
		t.Fatal("401 must blame key")
	}
	if !blameKeyForClientError(429, keypool.ClassifyResult{Status: store.StatusRateLimited, Retryable: true}) {
		t.Fatal("429 must blame key")
	}
	if !blameKeyForClientError(503, keypool.ClassifyResult{Status: store.StatusRateLimited, Capacity: true, Retryable: true}) {
		t.Fatal("capacity must blame path still record (with SkipFailCount)")
	}
	if !blameKeyForClientError(502, keypool.ClassifyResult{Status: store.StatusError, Retryable: true}) {
		t.Fatal("5xx must blame key")
	}
}
