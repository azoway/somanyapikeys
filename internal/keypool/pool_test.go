package keypool

import (
	"testing"

	"github.com/azaslaq/somanyapikeys/internal/store"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		body   string
		status string
		retry  bool
	}{
		{"ok", 200, `{"id":"1"}`, store.StatusValid, false},
		{"unauth", 401, `{"error":"invalid api key"}`, store.StatusInvalid, true},
		{"forbid", 403, `forbidden`, store.StatusInvalid, true},
		{"quota_on_401", 401, `insufficient quota`, store.StatusExhausted, true},
		{"rate", 429, `rate limit exceeded`, store.StatusRateLimited, true},
		{"quota_429", 429, `quota exceeded`, store.StatusExhausted, true},
		{"payment", 402, `payment required`, store.StatusExhausted, true},
		{"server", 503, `unavailable`, store.StatusError, true},
		{"nvidia_capacity", 503, `ResourceExhausted: Worker local total request limit reached (48/48)`, store.StatusRateLimited, true},
		{"capacity_429", 429, `worker local total request limit reached`, store.StatusRateLimited, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cr := Classify(tc.code, tc.body)
			if cr.Status != tc.status {
				t.Fatalf("status want %s got %s", tc.status, cr.Status)
			}
			if cr.Retryable != tc.retry {
				t.Fatalf("retry want %v got %v", tc.retry, cr.Retryable)
			}
		})
	}
}

func TestClassifyCapacityFlag(t *testing.T) {
	cr := Classify(503, `{"error":{"message":"ResourceExhausted: Worker local total request limit reached (48/48)","type":"Service Unavailable","code":503}}`)
	if !cr.Capacity {
		t.Fatal("expected Capacity=true for NVIDIA worker limit")
	}
	if cr.Status != store.StatusRateLimited {
		t.Fatalf("status want rate_limited got %s", cr.Status)
	}
	// Generic 503 must not be capacity.
	cr2 := Classify(503, `service unavailable`)
	if cr2.Capacity {
		t.Fatal("generic 503 should not set Capacity")
	}
}
