package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/azaslaq/somanyapikeys/internal/store"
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
func RequireBearerMulti(legacy string, v AccessKeyValidator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if tok == "" {
			unauthorized(w)
			return
		}
		if legacy != "" && Equal(tok, legacy) {
			next.ServeHTTP(w, r)
			return
		}
		if v != nil {
			if authn, ok := v.(AccessKeyAuthenticator); ok {
				a, err := authn.AuthenticateAccessKey(r.Context(), tok)
				if err == nil && a != nil {
					next.ServeHTTP(w, r.WithContext(WithAccessKeyAuth(r.Context(), a)))
					return
				}
			} else {
				ok, err := v.ValidateAccessKey(r.Context(), tok)
				if err == nil && ok {
					next.ServeHTTP(w, r)
					return
				}
			}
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

// AdminAuth accepts Authorization Bearer or X-Admin-Token header.
func RequireAdmin(expected string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if tok == "" {
			tok = r.Header.Get("X-Admin-Token")
		}
		if !equal(tok, expected) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "unauthorized",
			})
			return
		}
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
