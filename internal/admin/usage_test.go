package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/store"
)

func newUsageAPI(t *testing.T) *API {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &API{Store: st}
}

func TestUsageSeriesEndpoint(t *testing.T) {
	a := newUsageAPI(t)
	ctx := context.Background()
	if err := a.Store.InsertRequestLog(ctx, store.RequestLog{
		RequestID: "r1", Model: "m", Success: true, TotalTokens: 9,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/api/usage/series?days=7", nil)
	a.usageSeries(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []store.DailyUsageSeries `json:"items"`
		Days  int                      `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Days != 7 || len(out.Items) != 7 {
		t.Fatalf("days=%d items=%d, want 7/7", out.Days, len(out.Items))
	}
	last := out.Items[len(out.Items)-1]
	if last.Requests != 1 || last.TotalTokens != 9 {
		t.Fatalf("today's bucket = %+v", last)
	}

	// days clamps: 0 → default 30, huge → 366
	for _, tc := range []struct {
		q    string
		want int
	}{{"days=0", 30}, {"days=99999", 366}, {"", 30}} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/admin/api/usage/series?"+tc.q, nil)
		a.usageSeries(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%q code=%d", tc.q, rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Items) != tc.want {
			t.Fatalf("%q items=%d, want %d", tc.q, len(out.Items), tc.want)
		}
	}
}

func TestUsageDailyEndpoint(t *testing.T) {
	a := newUsageAPI(t)
	ctx := context.Background()
	ep1, ep2 := int64(1), int64(2)
	ak := int64(5)
	seed := []store.RequestLog{
		{RequestID: "a", Model: "m1", EndpointID: &ep1, AccessKeyID: &ak, Success: true, TotalTokens: 4, CreatedAt: time.Now().UTC()},
		{RequestID: "b", Model: "m2", EndpointID: &ep2, Success: false, CreatedAt: time.Now().UTC()},
	}
	for _, l := range seed {
		if err := a.Store.InsertRequestLog(ctx, l); err != nil {
			t.Fatal(err)
		}
	}

	get := func(query string) []store.DailyUsage {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/admin/api/usage/daily?"+query, nil)
		a.usageDaily(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%q code=%d body=%s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []store.DailyUsage `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Items
	}

	if items := get("days=7"); len(items) != 2 {
		t.Fatalf("unfiltered = %d rows, want 2", len(items))
	}
	if items := get("days=7&model=m1"); len(items) != 1 || items[0].TotalTokens != 4 {
		t.Fatalf("model filter = %+v", items)
	}
	if items := get("days=7&endpoint_id=2"); len(items) != 1 || items[0].Model != "m2" {
		t.Fatalf("endpoint filter = %+v", items)
	}
	if items := get("days=7&access_key_id=5"); len(items) != 1 || items[0].Model != "m1" {
		t.Fatalf("access key filter = %+v", items)
	}
	// Unparseable ids are ignored, not 400 (matches parseLogFilter).
	if items := get("days=7&endpoint_id=zzz"); len(items) != 2 {
		t.Fatalf("bad endpoint_id should be ignored, got %d rows", len(items))
	}
}
