package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
)

// AccessKeyValidator validates client Bearer tokens for /v1.
type AccessKeyValidator interface {
	ValidateAccessKey(ctx context.Context, plain string) (bool, error)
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
func RequireBearerMulti(legacy string, v AccessKeyValidator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if tok == "" {
			unauthorized(w)
			return
		}
		if legacy != "" && equal(tok, legacy) {
			next.ServeHTTP(w, r)
			return
		}
		if v != nil {
			ok, err := v.ValidateAccessKey(r.Context(), tok)
			if err == nil && ok {
				next.ServeHTTP(w, r)
				return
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
