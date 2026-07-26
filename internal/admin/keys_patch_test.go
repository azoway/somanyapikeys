package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/azoway/somanyapikeys/internal/store"
)

func newKeysAPI(t *testing.T) *API {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &API{Store: st}
}

func TestPatchKeyMaxInflight(t *testing.T) {
	a := newKeysAPI(t)
	ctx := context.Background()
	eps, err := a.Store.ListEndpoints(ctx)
	if err != nil || len(eps) == 0 {
		t.Fatalf("endpoints: %v", err)
	}
	if _, err := a.Store.ImportKeys(ctx, store.ImportOpts{
		Keys: []string{"sk-patch-max-inflight-aa"}, EndpointID: eps[0].ID, Priority: 100,
	}); err != nil {
		t.Fatal(err)
	}
	keys, _, err := a.Store.ListKeys(ctx, store.KeyFilter{Limit: 1})
	if err != nil || len(keys) != 1 {
		t.Fatalf("list keys: %v", err)
	}
	id := keys[0].ID

	patch := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/admin/api/keys/"+strconv.FormatInt(id, 10),
			strings.NewReader(body))
		req.SetPathValue("id", strconv.FormatInt(id, 10))
		a.patchKey(rec, req)
		return rec
	}

	rec := patch(`{"max_inflight":5}`)
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var got store.APIKey
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.MaxInflight != 5 {
		t.Fatalf("response max_inflight=%d want 5", got.MaxInflight)
	}
	k, err := a.Store.GetKey(ctx, id)
	if err != nil || k == nil || k.MaxInflight != 5 {
		t.Fatalf("persisted: key=%+v err=%v want 5", k, err)
	}

	// Combined patch: priority and max_inflight in one request.
	rec = patch(`{"priority":7,"max_inflight":0}`)
	if rec.Code != 200 {
		t.Fatalf("combined code=%d body=%s", rec.Code, rec.Body.String())
	}
	k, _ = a.Store.GetKey(ctx, id)
	if k.Priority != 7 || k.MaxInflight != 0 {
		t.Fatalf("combined patch: priority=%d max_inflight=%d want 7/0", k.Priority, k.MaxInflight)
	}

	// Invalid value → 400, no change.
	rec = patch(`{"max_inflight":-2}`)
	if rec.Code != 400 {
		t.Fatalf("negative code=%d body=%s", rec.Code, rec.Body.String())
	}
	k, _ = a.Store.GetKey(ctx, id)
	if k.MaxInflight != 0 {
		t.Fatalf("rejected patch must not change value, got %d", k.MaxInflight)
	}
}
