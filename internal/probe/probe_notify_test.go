package probe

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azoway/somanyapikeys/internal/notify"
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

func notifierWithCapture(c *webhookCapture) *notify.Notifier {
	n := notify.New(c.client(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(notify.FormatGeneric)
	n.SetEnabled(true)
	return n
}

func TestNotifyFailRate(t *testing.T) {
	cases := []struct {
		name string
		res  RunResult
		want bool
	}{
		{"all failed", RunResult{Total: 4, Valid: 0, Invalid: 4}, true},
		{"exactly threshold", RunResult{Total: 4, Valid: 2, Invalid: 2}, true},
		{"below threshold", RunResult{Total: 4, Valid: 3, Invalid: 1}, false},
		{"tiny batch ignored", RunResult{Total: 2, Valid: 0, Invalid: 2}, false},
		{"empty batch", RunResult{Total: 0}, false},
		{"other counts as failed", RunResult{Total: 4, Valid: 1, Other: 3}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &webhookCapture{}
			w := &Worker{Notify: notifierWithCapture(c)}
			res := tc.res
			w.notifyFailRate(&res)
			if tc.want {
				body := c.waitCount(t, 1)
				var m struct {
					Event string `json:"event"`
				}
				if err := json.Unmarshal(body, &m); err != nil || m.Event != notify.EventProbeFailRate {
					t.Fatalf("payload = %s err=%v", body, err)
				}
				return
			}
			time.Sleep(30 * time.Millisecond)
			if c.count() != 0 {
				t.Fatalf("unexpected posts: %d", c.count())
			}
		})
	}
}

func TestNotifyFailRateNilNotifier(t *testing.T) {
	w := &Worker{}
	res := RunResult{Total: 10, Invalid: 10}
	w.notifyFailRate(&res) // must not panic
}
