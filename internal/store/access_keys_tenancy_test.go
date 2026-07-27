package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTenancyStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAccessKeyTenancyColumnsPresent(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()

	akCols, err := st.tableColumns(ctx, "access_keys")
	if err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"expires_at", "token_quota", "tokens_used", "allowed_models"} {
		if !akCols[col] {
			t.Fatalf("access_keys missing column %q", col)
		}
	}
	logCols, err := st.tableColumns(ctx, "request_logs")
	if err != nil {
		t.Fatal(err)
	}
	if !logCols["access_key_id"] {
		t.Fatal("request_logs missing column access_key_id")
	}
}

func TestAccessKeyExpiryAuth(t *testing.T) {
	past := time.Now().UTC().Add(-time.Hour)
	future := time.Now().UTC().Add(time.Hour)
	cases := []struct {
		name    string
		expires *time.Time
		wantOK  bool
	}{
		{"no expiry", nil, true},
		{"future expiry", &future, true},
		{"past expiry", &past, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := openTenancyStore(t)
			ctx := context.Background()
			plain := "sk-gw-expiry-case-000000000000"
			ak, err := st.CreateAccessKey(ctx, "exp", plain)
			if err != nil {
				t.Fatal(err)
			}
			if tc.expires != nil {
				if err := st.SetAccessKeyExpiresAt(ctx, ak.ID, tc.expires); err != nil {
					t.Fatal(err)
				}
			}
			auth, err := st.AuthenticateAccessKey(ctx, plain)
			if tc.wantOK {
				if err != nil || auth == nil {
					t.Fatalf("auth ok expected: auth=%v err=%v", auth, err)
				}
				return
			}
			if auth != nil || !errors.Is(err, ErrAccessKeyRejected) {
				t.Fatalf("auth rejected expected: auth=%v err=%v", auth, err)
			}
		})
	}
}

// TestAccessKeyExpirySlowPath: an expired legacy (hashless) row must be
// rejected by the decrypt-scan path too.
func TestAccessKeyExpirySlowPath(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	plain := "sk-gw-legacy-expired-11111111111"
	insertLegacyAccessKey(t, st, plain)
	if _, err := st.db.Exec(`UPDATE access_keys SET expires_at = ? WHERE key_value = ?`,
		fmtTime(time.Now().UTC().Add(-time.Minute)), plain); err != nil {
		t.Fatal(err)
	}
	if err := st.refreshAccessKeyHashGap(ctx); err != nil {
		t.Fatal(err)
	}
	auth, err := st.AuthenticateAccessKey(ctx, plain)
	if auth != nil || !errors.Is(err, ErrAccessKeyRejected) {
		t.Fatalf("expired legacy key must reject: auth=%v err=%v", auth, err)
	}
}

func TestAccessKeyDisabledRejects(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	plain := "sk-gw-disabled-case-00000000000"
	ak, err := st.CreateAccessKey(ctx, "off", plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyEnabled(ctx, ak.ID, false); err != nil {
		t.Fatal(err)
	}
	auth, err := st.AuthenticateAccessKey(ctx, plain)
	if auth != nil || !errors.Is(err, ErrAccessKeyRejected) {
		t.Fatalf("disabled key must reject: auth=%v err=%v", auth, err)
	}
}

func TestCreateAccessKeyWithOptsAtomic(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	exp := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second)
	ak, err := st.CreateAccessKeyWithOpts(ctx, CreateAccessKeyOpts{
		Label:         "team",
		Plain:         "sk-gw-opts-atomic-000000000000",
		ExpiresAt:     &exp,
		TokenQuota:    500,
		AllowedModels: " gpt-4o , gpt-4o-mini ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ak.TokenQuota != 500 || ak.AllowedModels != "gpt-4o,gpt-4o-mini" {
		t.Fatalf("create opts not applied: %+v", ak)
	}
	if ak.ExpiresAt == nil || !ak.ExpiresAt.Equal(exp) {
		t.Fatalf("expires_at=%v want %v", ak.ExpiresAt, exp)
	}
	got, err := st.GetAccessKey(ctx, ak.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.TokenQuota != 500 || got.AllowedModels != "gpt-4o,gpt-4o-mini" {
		t.Fatalf("persisted %+v", got)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("persisted expires_at=%v want %v", got.ExpiresAt, exp)
	}
}

func TestAccessKeyQuotaSurfacedAndTokensUsedBump(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	plain := "sk-gw-quota-case-0000000000000"
	ak, err := st.CreateAccessKey(ctx, "quota", plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyTokenQuota(ctx, ak.ID, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyTokenQuota(ctx, ak.ID, -1); err == nil {
		t.Fatal("negative quota must be rejected")
	}

	auth, err := st.AuthenticateAccessKey(ctx, plain)
	if err != nil || auth == nil {
		t.Fatalf("auth: %v %v", auth, err)
	}
	if auth.TokenQuota != 100 || auth.TokensUsed != 0 || auth.QuotaExceeded() {
		t.Fatalf("fresh quota state %+v", auth)
	}

	// The log pipeline bumps tokens_used from attributed usage rows.
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "r1", Success: true, TotalTokens: 60, AccessKeyID: &ak.ID,
	}); err != nil {
		t.Fatal(err)
	}
	auth, _ = st.AuthenticateAccessKey(ctx, plain)
	if auth == nil || auth.TokensUsed != 60 || auth.QuotaExceeded() {
		t.Fatalf("after 60 tokens %+v", auth)
	}
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "r2", Success: true, TotalTokens: 50, AccessKeyID: &ak.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// Over budget: auth still succeeds (not a 401 condition), quota flagged.
	auth, _ = st.AuthenticateAccessKey(ctx, plain)
	if auth == nil {
		t.Fatal("over-quota key must still authenticate")
	}
	if auth.TokensUsed != 110 || !auth.QuotaExceeded() {
		t.Fatalf("after 110 tokens %+v", auth)
	}

	// Rows without an access key never bump any counter.
	if err := st.InsertRequestLog(ctx, RequestLog{RequestID: "r3", TotalTokens: 999}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAccessKey(ctx, ak.ID, false)
	if err != nil || got.TokensUsed != 110 {
		t.Fatalf("tokens_used=%d err=%v want 110", got.TokensUsed, err)
	}

	// Explicit reset zeroes the counter.
	if err := st.ResetAccessKeyTokensUsed(ctx, ak.ID); err != nil {
		t.Fatal(err)
	}
	auth, _ = st.AuthenticateAccessKey(ctx, plain)
	if auth == nil || auth.TokensUsed != 0 || auth.QuotaExceeded() {
		t.Fatalf("after reset %+v", auth)
	}
}

func TestListRequestLogsFilterByAccessKey(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	id1, id2 := int64(11), int64(22)
	for _, l := range []RequestLog{
		{RequestID: "a", AccessKeyID: &id1},
		{RequestID: "b", AccessKeyID: &id2},
		{RequestID: "c"},
	} {
		if err := st.InsertRequestLog(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := st.ListRequestLogs(ctx, LogFilter{AccessKeyID: &id1})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].RequestID != "a" {
		t.Fatalf("filtered total=%d items=%+v", total, items)
	}
	if items[0].AccessKeyID == nil || *items[0].AccessKeyID != id1 {
		t.Fatalf("access_key_id not scanned back: %+v", items[0])
	}
	// No filter still returns all rows, including the unattributed one.
	_, total, err = st.ListRequestLogs(ctx, LogFilter{})
	if err != nil || total != 3 {
		t.Fatalf("unfiltered total=%d err=%v", total, err)
	}
}

func TestNormalizeAllowedModelsAndMatch(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{" , ,", ""},
		{"gpt-4o", "gpt-4o"},
		{" a , b ,a, ,b,c ", "a,b,c"},
	}
	for _, tc := range cases {
		if got := NormalizeAllowedModels(tc.raw); got != tc.want {
			t.Fatalf("NormalizeAllowedModels(%q)=%q want %q", tc.raw, got, tc.want)
		}
	}

	matchCases := []struct {
		name    string
		allowed []string
		model   string
		want    bool
	}{
		{"empty allowlist admits all", nil, "anything", true},
		{"empty allowlist admits empty model", nil, "", true},
		{"listed model", []string{"a", "b"}, "b", true},
		{"unlisted model", []string{"a", "b"}, "c", false},
		{"non-empty allowlist rejects empty model", []string{"a"}, "", false},
		{"exact match only", []string{"gpt-4o"}, "gpt-4o-mini", false},
	}
	for _, tc := range matchCases {
		t.Run(tc.name, func(t *testing.T) {
			a := &AccessKeyAuth{AllowedModels: tc.allowed}
			if got := a.ModelAllowed(tc.model); got != tc.want {
				t.Fatalf("ModelAllowed(%q)=%v want %v", tc.model, got, tc.want)
			}
		})
	}
}

func TestSetAccessKeyAllowedModelsRoundTrip(t *testing.T) {
	st := openTenancyStore(t)
	ctx := context.Background()
	plain := "sk-gw-models-case-000000000000"
	ak, err := st.CreateAccessKey(ctx, "models", plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccessKeyAllowedModels(ctx, ak.ID, " m1 , m2 ,m1 "); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAccessKey(ctx, ak.ID, false)
	if err != nil || got.AllowedModels != "m1,m2" {
		t.Fatalf("allowed_models=%q err=%v", got.AllowedModels, err)
	}
	auth, err := st.AuthenticateAccessKey(ctx, plain)
	if err != nil || auth == nil {
		t.Fatalf("auth: %v %v", auth, err)
	}
	if len(auth.AllowedModels) != 2 || !auth.ModelAllowed("m1") || auth.ModelAllowed("m3") {
		t.Fatalf("auth allowlist %+v", auth.AllowedModels)
	}
	// Clearing restores allow-all.
	if err := st.SetAccessKeyAllowedModels(ctx, ak.ID, ""); err != nil {
		t.Fatal(err)
	}
	auth, _ = st.AuthenticateAccessKey(ctx, plain)
	if auth == nil || !auth.ModelAllowed("m3") {
		t.Fatalf("cleared allowlist should admit all: %+v", auth)
	}
}
