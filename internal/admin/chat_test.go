package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChatCompletionsValidation(t *testing.T) {
	a := &API{}
	// missing model
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/chat/completions", bytes.NewReader(body))
	a.chatCompletions(rec, req)
	if rec.Code != 400 {
		t.Fatalf("model required code=%d body=%s", rec.Code, rec.Body.String())
	}

	// bad mode
	body, _ = json.Marshal(map[string]any{
		"mode":     "nope",
		"model":    "m",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/admin/api/chat/completions", bytes.NewReader(body))
	a.chatCompletions(rec, req)
	if rec.Code != 400 {
		t.Fatalf("bad mode code=%d", rec.Code)
	}

	// gateway without access key
	body, _ = json.Marshal(map[string]any{
		"mode":     "gateway",
		"model":    "m",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/admin/api/chat/completions", bytes.NewReader(body))
	a.chatCompletions(rec, req)
	if rec.Code != 400 && rec.Code != 503 {
		t.Fatalf("gateway validation code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestChatGatewayProxyNil(t *testing.T) {
	a := &API{Proxy: nil}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	a.chatGateway(rec, req, chatCompletionsReq{AccessKeyID: 1}, "m",
		[]map[string]string{{"role": "user", "content": "x"}}, 16)
	if rec.Code != 503 {
		t.Fatalf("proxy nil want 503 got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestChatUpstreamRequiresKey(t *testing.T) {
	a := &API{}
	body, _ := json.Marshal(map[string]any{
		"mode":     "upstream",
		"model":    "m",
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/chat/completions", bytes.NewReader(body))
	a.chatCompletions(rec, req)
	if rec.Code != 400 {
		t.Fatalf("code=%d %s", rec.Code, rec.Body.String())
	}
}

func TestChatUpstreamStreamRejected(t *testing.T) {
	a := &API{}
	body, _ := json.Marshal(map[string]any{
		"mode":            "upstream",
		"upstream_key_id": 1,
		"model":           "m",
		"stream":          true,
		"messages":        []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/chat/completions", bytes.NewReader(body))
	a.chatCompletions(rec, req)
	if rec.Code != 400 {
		t.Fatalf("stream upstream code=%d %s", rec.Code, rec.Body.String())
	}
}
