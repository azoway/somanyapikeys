package probe

import (
	"testing"

	"github.com/azaslaq/somanyapikeys/internal/store"
)

func TestInterpretProbeResponse(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		body   string
		ok     bool
		status string
	}{
		{"chat_ok", 200, `{"id":"x","choices":[]}`, true, store.StatusValid},
		{"models_like_public_200_still_ok", 200, `{"object":"list","data":[]}`, true, store.StatusValid},
		{"forbidden_auth", 403, `{"status":403,"title":"Forbidden","detail":"Authorization failed"}`, false, store.StatusInvalid},
		{"unauthorized", 401, `{"error":"invalid api key"}`, false, store.StatusInvalid},
		{"rate", 429, `rate limit exceeded`, false, store.StatusRateLimited},
		{"unknown_model_but_auth_ok", 400, `{"error":{"message":"model not found"}}`, true, store.StatusValid},
		{"quota", 403, `insufficient quota`, false, store.StatusExhausted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, cr := InterpretProbeResponse(tc.code, tc.body)
			if ok != tc.ok {
				t.Fatalf("ok want %v got %v (cr=%+v)", tc.ok, ok, cr)
			}
			if cr.Status != tc.status {
				t.Fatalf("status want %s got %s", tc.status, cr.Status)
			}
		})
	}
}
