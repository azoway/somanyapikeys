package keypool

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// webhookCapture stubs the webhook endpoint at the Transport layer (the test
// sandbox cannot bind listen sockets).
type webhookCapture struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (c *webhookCapture) client() *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, b)
		c.mu.Unlock()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
}

func (c *webhookCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

func (c *webhookCapture) waitCount(t *testing.T, want int) []byte {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		if len(c.bodies) >= want {
			b := c.bodies[len(c.bodies)-1]
			c.mu.Unlock()
			return b
		}
		c.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("webhook posts: want >=%d got %d", want, c.count())
	return nil
}

// TestRecordFailureNotifiesOnAutoDisable is the end-to-end trigger test: a
// classified invalid response with auto-disable on must disable the key in
// the store AND emit exactly one deduped webhook event.
func TestRecordFailureNotifiesOnAutoDisable(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	res, err := st.ImportKeys(ctx, store.ImportOpts{Keys: []string{"sk-test-notify-0001"}})
	if err != nil || res.Inserted != 1 {
		t.Fatalf("import: res=%+v err=%v", res, err)
	}
	keys, _, err := st.ListKeys(ctx, store.KeyFilter{Limit: 10})
	if err != nil || len(keys) != 1 {
		t.Fatalf("list: %v (%d keys)", err, len(keys))
	}
	id := keys[0].ID

	c := &webhookCapture{}
	nt := notify.New(c.client(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	nt.SetURL("https://hooks.example.com/x")
	nt.SetFormat(notify.FormatGeneric)
	nt.SetEnabled(true)

	p := New(st, Config{AutoDisableInvalid: true, InvalidCooldown: time.Hour})
	p.SetNotifier(nt)

	cr := Classify(401, `{"error":"invalid api key"}`)
	if !cr.Disable {
		t.Fatalf("classify should disable: %+v", cr)
	}
	if err := p.RecordFailure(ctx, id, cr); err != nil {
		t.Fatalf("record failure: %v", err)
	}

	body := c.waitCount(t, 1)
	var m struct {
		Event  string            `json:"event"`
		Fields map[string]string `json:"fields"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("payload: %v body=%s", err, body)
	}
	if m.Event != notify.EventKeyDisabled {
		t.Fatalf("event = %q", m.Event)
	}
	if m.Fields["status"] != store.StatusInvalid {
		t.Fatalf("fields = %v", m.Fields)
	}

	k, err := st.GetKey(ctx, id)
	if err != nil || k == nil {
		t.Fatalf("get key: %v", err)
	}
	if k.Enabled {
		t.Fatal("key should be disabled")
	}

	// Second failure for the same key within the cooldown window: no new post.
	if err := p.RecordFailure(ctx, id, cr); err != nil {
		t.Fatalf("record failure 2: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if c.count() != 1 {
		t.Fatalf("dedupe failed: %d posts", c.count())
	}
}

// TestRecordFailureNoNotifyWithoutAutoDisable pins that a mere classification
// (auto-disable off) or a nil notifier never posts.
func TestRecordFailureNoNotifyWithoutAutoDisable(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	if _, err := st.ImportKeys(ctx, store.ImportOpts{Keys: []string{"sk-test-notify-0002"}}); err != nil {
		t.Fatalf("import: %v", err)
	}
	keys, _, _ := st.ListKeys(ctx, store.KeyFilter{Limit: 10})
	id := keys[0].ID

	c := &webhookCapture{}
	nt := notify.New(c.client(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	nt.SetURL("https://hooks.example.com/x")
	nt.SetEnabled(true)

	cr := Classify(401, `{"error":"invalid api key"}`)

	// Auto-disable off: no event.
	p := New(st, Config{AutoDisableInvalid: false, InvalidCooldown: time.Hour})
	p.SetNotifier(nt)
	if err := p.RecordFailure(ctx, id, cr); err != nil {
		t.Fatalf("record failure: %v", err)
	}

	// Nil notifier with auto-disable on: must not panic.
	p2 := New(st, Config{AutoDisableInvalid: true, InvalidCooldown: time.Hour})
	if err := p2.RecordProbe(ctx, id, cr, false); err != nil {
		t.Fatalf("record probe: %v", err)
	}

	time.Sleep(50 * time.Millisecond)
	if c.count() != 0 {
		t.Fatalf("expected no posts, got %d", c.count())
	}
}
