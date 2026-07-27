package proxy

import (
	"testing"
)

func TestExtractUsage(t *testing.T) {
	body := []byte(`{"id":"x","usage":{"prompt_tokens":11,"completion_tokens":22,"total_tokens":33}}`)
	p, c, tot := extractUsage(body)
	if p != 11 || c != 22 || tot != 33 {
		t.Fatalf("got %d %d %d", p, c, tot)
	}
	p, c, tot = extractUsage([]byte(`{"usage":{"prompt_tokens":5,"completion_tokens":7}}`))
	if p != 5 || c != 7 || tot != 12 {
		t.Fatalf("sum total got %d %d %d", p, c, tot)
	}
}

func TestExtractUsageFromSSE(t *testing.T) {
	sse := []byte("data: {\"choices\":[]}\n\ndata: {\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4,\"total_tokens\":7}}\n\ndata: [DONE]\n")
	p, c, tot := extractUsageFromSSE(sse)
	if p != 3 || c != 4 || tot != 7 {
		t.Fatalf("got %d %d %d", p, c, tot)
	}
}

// TestExtractUsageResponsesAPI covers the Responses API field scheme
// (input_tokens/output_tokens) for a non-stream body.
func TestExtractUsageResponsesAPI(t *testing.T) {
	body := []byte(`{"id":"resp_1","object":"response","usage":{"input_tokens":40,"output_tokens":60,"total_tokens":100}}`)
	p, c, tot := extractUsage(body)
	if p != 40 || c != 60 || tot != 100 {
		t.Fatalf("responses usage got %d %d %d", p, c, tot)
	}
	// total derived when absent
	p, c, tot = extractUsage([]byte(`{"usage":{"input_tokens":8,"output_tokens":9}}`))
	if p != 8 || c != 9 || tot != 17 {
		t.Fatalf("responses derived total got %d %d %d", p, c, tot)
	}
}

// TestExtractUsageResponsesCompleted covers the streaming Responses API where
// usage rides on the response.completed event nested under "response".
func TestExtractUsageResponsesCompleted(t *testing.T) {
	event := []byte(`{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":12,"output_tokens":34,"total_tokens":46}}}`)
	p, c, tot := extractUsage(event)
	if p != 12 || c != 34 || tot != 46 {
		t.Fatalf("nested response.usage got %d %d %d", p, c, tot)
	}
	// and through the SSE scanner, mixed with earlier delta events that carry no usage
	sse := []byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":12,\"output_tokens\":34,\"total_tokens\":46}}}\n\n")
	p, c, tot = extractUsageFromSSE(sse)
	if p != 12 || c != 34 || tot != 46 {
		t.Fatalf("sse responses.completed got %d %d %d", p, c, tot)
	}
}

// TestIsResponsesPath pins the path predicate that gates chat-only rewrites.
func TestIsResponsesPath(t *testing.T) {
	cases := map[string]bool{
		"/v1/responses":          true,
		"/v1/responses/":         true,
		"/v1/responses/resp_123": true,
		"/v1/chat/completions":   false,
		"/v1/responsesX":         false,
		"/v1/embeddings":         false,
	}
	for path, want := range cases {
		if got := isResponsesPath(path); got != want {
			t.Fatalf("isResponsesPath(%q)=%v want %v", path, got, want)
		}
	}
}

func TestIsResponsesResourceOp(t *testing.T) {
	cases := map[string]bool{
		"/v1/responses":                 false, // create
		"/v1/responses/":                false,
		"/v1/responses/resp_123":        true,
		"/v1/responses/resp_123/cancel": true,
		"/v1/chat/completions":          false,
	}
	for path, want := range cases {
		if got := isResponsesResourceOp(path); got != want {
			t.Fatalf("isResponsesResourceOp(%q)=%v want %v", path, got, want)
		}
	}
}

func TestInjectStreamIncludeUsage(t *testing.T) {
	in := []byte(`{"model":"m","stream":true,"messages":[]}`)
	out, ok := injectStreamIncludeUsage(in)
	if !ok {
		t.Fatal("expected inject")
	}
	if !containsAll(string(out), "stream_options", "include_usage", "true") {
		t.Fatalf("out=%s", out)
	}
	// idempotent when already true
	out2, ok2 := injectStreamIncludeUsage(out)
	if ok2 {
		t.Fatalf("should not re-inject: %s", out2)
	}
}

func TestByteRingTail(t *testing.T) {
	r := newByteRing(8)
	r.Write([]byte("abcdefghij")) // 10 bytes, keep last 8
	if string(r.Bytes()) != "cdefghij" {
		t.Fatalf("got %q", r.Bytes())
	}
	r2 := newByteRing(16)
	r2.Write([]byte("hello "))
	r2.Write([]byte("world"))
	if string(r2.Bytes()) != "hello world" {
		t.Fatalf("got %q", r2.Bytes())
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !contains(s, p) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
