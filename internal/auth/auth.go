package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/azoway/somanyapikeys/internal/ratelimit"
	"github.com/azoway/somanyapikeys/internal/store"
)

// contextKey is unexported to avoid collisions.
type contextKey int

const accessKeyAuthKey contextKey = 1

// AccessKeyValidator validates client Bearer tokens for /v1.
type AccessKeyValidator interface {
	ValidateAccessKey(ctx context.Context, plain string) (bool, error)
}

// AccessKeyAuthenticator returns auth metadata on success (preferred over bool-only validator).
type AccessKeyAuthenticator interface {
	AuthenticateAccessKey(ctx context.Context, plain string) (*store.AccessKeyAuth, error)
}

// WithAccessKeyAuth stores successful client-key auth on the request context.
func WithAccessKeyAuth(ctx context.Context, a *store.AccessKeyAuth) context.Context {
	return context.WithValue(ctx, accessKeyAuthKey, a)
}

// AccessKeyAuthFromContext returns client-key auth if present.
func AccessKeyAuthFromContext(ctx context.Context) *store.AccessKeyAuth {
	v, _ := ctx.Value(accessKeyAuthKey).(*store.AccessKeyAuth)
	return v
}

func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h == "" {
		return ""
	}
	const p = "Bearer "
	if len(h) < len(p) || !strings.EqualFold(h[:len(p)], p) {
		// also accept raw token
		return strings.TrimSpace(h)
	}
	return strings.TrimSpace(h[len(p):])
}

func Equal(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func RequireBearer(expected string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if !Equal(tok, expected) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": map[string]any{
					"message": "Invalid authentication credentials",
					"type":    "invalid_request_error",
					"code":    "invalid_api_key",
				},
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireBearerMulti accepts either a legacy single expected token, or any enabled access key via validator.
// If v implements AccessKeyAuthenticator, successful auth is attached to the request context.
//
// Access-key auth is tried first so a GATEWAY_TOKEN that was also seeded as an
// access_keys row still carries expiry / quota / allowlist / log attribution.
// Pure legacy (token only in env, no DB row) remains a tenancy-blind fallback.
//
// If the secret matches a known access key that is disabled or expired,
// authentication fails closed — legacy GATEWAY_TOKEN must not revive it.
func RequireBearerMulti(legacy string, v AccessKeyValidator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if tok == "" {
			unauthorized(w)
			return
		}
		if v != nil {
			if authn, ok := v.(AccessKeyAuthenticator); ok {
				a, err := authn.AuthenticateAccessKey(r.Context(), tok)
				if err != nil {
					// Known-but-rejected (disabled/expired) or store failure:
					// do not fall through to legacy for the same secret.
					unauthorized(w)
					return
				}
				if a != nil {
					next.ServeHTTP(w, r.WithContext(WithAccessKeyAuth(r.Context(), a)))
					return
				}
			} else {
				ok, err := v.ValidateAccessKey(r.Context(), tok)
				if err != nil {
					unauthorized(w)
					return
				}
				if ok {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		if legacy != "" && Equal(tok, legacy) {
			next.ServeHTTP(w, r)
			return
		}
		unauthorized(w)
	})
}

func unauthorized(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, map[string]any{
		"error": map[string]any{
			"message": "Invalid authentication credentials",
			"type":    "invalid_request_error",
			"code":    "invalid_api_key",
		},
	})
}

// AdminTokenFunc returns the current admin token (may change after rotate).
type AdminTokenFunc func() string

// RequireAdmin accepts Authorization Bearer or X-Admin-Token header.
// token may be a static string or AdminTokenFunc for runtime rotation.
func RequireAdmin(token any, next http.Handler) http.Handler {
	return RequireAdminWithBrake(token, nil, next)
}

// RequireAdminWithBrake is RequireAdmin plus a per-IP failed-attempt brake:
// blocked callers get 429 before the token compare, failed attempts are
// recorded, and a successful auth resets the caller's counter.
func RequireAdminWithBrake(token any, brake *ratelimit.FailLimiter, next http.Handler) http.Handler {
	get := func() string {
		switch t := token.(type) {
		case string:
			return t
		case AdminTokenFunc:
			if t != nil {
				return t()
			}
		case func() string:
			if t != nil {
				return t()
			}
		}
		return ""
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ratelimit.ClientIP(r)
		if brake.Blocked(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error": "too_many_failed_attempts",
			})
			return
		}
		tok := BearerToken(r)
		if tok == "" {
			tok = r.Header.Get("X-Admin-Token")
		}
		if !Equal(tok, get()) {
			brake.RecordFailure(ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "unauthorized",
			})
			return
		}
		brake.Reset(ip)
		next.ServeHTTP(w, r)
	})
}

func equal(a, b string) bool { return Equal(a, b) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(mustJSON(v))
}

func mustJSON(v any) []byte {
	// tiny local encoder to avoid import cycle; admin uses encoding/json
	b, err := jsonMarshal(v)
	if err != nil {
		return []byte(`{"error":"encode_failed"}`)
	}
	return b
}
