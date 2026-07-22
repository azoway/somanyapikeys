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
