package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func discardLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// capture is an in-process webhook endpoint (no sockets: the sandbox running
// these tests cannot bind ports, and a Transport stub exercises the same
// client path).
type capture struct {
	mu     sync.Mutex
	bodies [][]byte
	status int
}

func (c *capture) client() *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, b)
		status := c.status
		c.mu.Unlock()
		if status == 0 {
			status = 200
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     http.Header{},
			Request:    r,
		}, nil
	})}
}

func (c *capture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

func (c *capture) last() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bodies) == 0 {
		return nil
	}
	return c.bodies[len(c.bodies)-1]
}

// waitCount polls until the async send lands or the deadline passes.
func waitCount(t *testing.T, c *capture, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if c.count() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("webhook posts: want >=%d got %d", want, c.count())
}

func newTestNotifier(c *capture) *Notifier {
	n := New(c.client(), discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	n.SetEnabled(true)
	return n
}

func testEvent() Event {
	return Event{
		Type:    EventKeyDisabled,
		Title:   "API key auto-disabled",
		Message: "key #7 was auto-disabled (invalid)",
		Fields: []Field{
			{Name: "key_id", Value: "7"},
			{Name: "status", Value: "invalid"},
		},
		At: time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC),
	}
}

func TestPayloadGeneric(t *testing.T) {
	b, err := BuildPayload(FormatGeneric, "https://example.com/hook", testEvent())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var m struct {
		Source  string            `json:"source"`
		Event   string            `json:"event"`
		Title   string            `json:"title"`
		Message string            `json:"message"`
		At      string            `json:"at"`
		Fields  map[string]string `json:"fields"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("json: %v body=%s", err, b)
	}
	if m.Source != "somanyapikeys" || m.Event != EventKeyDisabled || m.Title == "" || m.Message == "" {
		t.Fatalf("payload = %+v", m)
	}
	if m.At != "2026-07-26T12:00:00Z" {
		t.Fatalf("at = %q", m.At)
	}
	if m.Fields["key_id"] != "7" || m.Fields["status"] != "invalid" {
		t.Fatalf("fields = %v", m.Fields)
	}
}

func TestPayloadFeishu(t *testing.T) {
	b, err := BuildPayload(FormatFeishu, "https://open.feishu.cn/open-apis/bot/v2/hook/x", testEvent())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var m struct {
		MsgType string `json:"msg_type"`
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("json: %v body=%s", err, b)
	}
	if m.MsgType != "text" {
		t.Fatalf("msg_type = %q", m.MsgType)
	}
	if !strings.Contains(m.Content.Text, "API key auto-disabled") || !strings.Contains(m.Content.Text, "key_id: 7") {
		t.Fatalf("text = %q", m.Content.Text)
	}
}

func TestPayloadWeCom(t *testing.T) {
	b, err := BuildPayload(FormatWeCom, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x", testEvent())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var m struct {
		MsgType string `json:"msgtype"`
		Text    struct {
			Content string `json:"content"`
		} `json:"text"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("json: %v body=%s", err, b)
	}
	if m.MsgType != "text" || !strings.Contains(m.Text.Content, "API key auto-disabled") {
		t.Fatalf("payload = %+v", m)
	}
}

func TestPayloadTelegram(t *testing.T) {
	b, err := BuildPayload(FormatTelegram,
		"https://api.telegram.org/botTOKEN/sendMessage?chat_id=-100123", testEvent())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var m struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("json: %v body=%s", err, b)
	}
	if m.ChatID != "-100123" {
		t.Fatalf("chat_id = %q", m.ChatID)
	}
	if !strings.Contains(m.Text, "API key auto-disabled") {
		t.Fatalf("text = %q", m.Text)
	}

	// Missing chat_id must fail at build time (and at settings validation).
	if _, err := BuildPayload(FormatTelegram, "https://api.telegram.org/botTOKEN/sendMessage", testEvent()); err == nil {
		t.Fatal("telegram without chat_id should error")
	}
	if err := ValidateTelegramURL("https://api.telegram.org/botTOKEN/sendMessage"); err == nil {
		t.Fatal("ValidateTelegramURL should reject missing chat_id")
	}
	if err := ValidateTelegramURL("https://api.telegram.org/botTOKEN/sendMessage?chat_id=42"); err != nil {
		t.Fatalf("ValidateTelegramURL: %v", err)
	}
}

func TestPayloadUnknownFormat(t *testing.T) {
	if _, err := BuildPayload("smoke-signal", "https://example.com", testEvent()); err == nil {
		t.Fatal("unknown format should error")
	}
}

func TestNotifySendsAndDedupes(t *testing.T) {
	c := &capture{}
	n := newTestNotifier(c)

	n.Notify(testEvent())
	waitCount(t, c, 1)

	// Same type+dedupe key inside the window: suppressed.
	n.Notify(testEvent())
	time.Sleep(50 * time.Millisecond)
	if c.count() != 1 {
		t.Fatalf("dedupe failed: %d posts", c.count())
	}

	// Different dedupe key: separate window.
	ev := testEvent()
	ev.DedupeKey = "key:8"
	n.Notify(ev)
	waitCount(t, c, 2)

	// Window expiry re-arms the same key.
	n.mu.Lock()
	for k := range n.last {
		n.last[k] = time.Now().Add(-DefaultCooldown - time.Second)
	}
	n.mu.Unlock()
	n.Notify(testEvent())
	waitCount(t, c, 3)
}

func TestNotifyInflightCapDrops(t *testing.T) {
	// Slow transport holds posts open so the inflight counter stays high.
	var started, finished sync.WaitGroup
	block := make(chan struct{})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		started.Done()
		<-block
		finished.Done()
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     http.Header{},
			Request:    r,
		}, nil
	})}
	n := New(client, discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	n.SetEnabled(true)
	n.Cooldown = time.Nanosecond // no dedupe between distinct keys

	started.Add(maxInflightPosts)
	finished.Add(maxInflightPosts)
	for i := 0; i < maxInflightPosts; i++ {
		ev := testEvent()
		ev.DedupeKey = fmt.Sprintf("hold:%d", i)
		n.Notify(ev)
	}
	// Wait until all cap slots are in flight.
	done := make(chan struct{})
	go func() {
		started.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("inflight posts did not start")
	}

	// One more distinct event must be dropped (cap full).
	extra := testEvent()
	extra.DedupeKey = "overflow"
	n.Notify(extra)
	time.Sleep(30 * time.Millisecond)
	n.mu.Lock()
	inflight := n.inflight
	n.mu.Unlock()
	if inflight != maxInflightPosts {
		t.Fatalf("inflight=%d want %d", inflight, maxInflightPosts)
	}

	close(block)
	finished.Wait()
}

func TestNotifyDedupeMapEvictsOldest(t *testing.T) {
	c := &capture{}
	n := newTestNotifier(c)
	n.Cooldown = time.Hour
	base := time.Date(2026, 7, 27, 12, 0, 0, 0, time.UTC)
	n.now = func() time.Time { return base }

	// Pre-fill the dedupe map to the hard cap (bypass Notify so the inflight
	// post cap does not interfere with cardinality testing).
	n.mu.Lock()
	for i := 0; i < maxDedupeEntries; i++ {
		n.last[fmt.Sprintf("%s:k:%d", EventKeyDisabled, i)] = base.Add(time.Duration(i) * time.Millisecond)
	}
	if len(n.last) != maxDedupeEntries {
		n.mu.Unlock()
		t.Fatalf("prefill size=%d", len(n.last))
	}
	n.mu.Unlock()

	// One more distinct event must accept and keep the map at the cap.
	ev := testEvent()
	ev.DedupeKey = "k:new"
	n.Notify(ev)
	waitCount(t, c, 1)
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.last) > maxDedupeEntries {
		t.Fatalf("map grew to %d, cap is %d", len(n.last), maxDedupeEntries)
	}
	if _, ok := n.last[EventKeyDisabled+":k:new"]; !ok {
		t.Fatal("new key missing after eviction")
	}
	// Oldest prefill entry (k:0) should have been the eviction victim.
	if _, ok := n.last[EventKeyDisabled+":k:0"]; ok {
		t.Fatal("oldest key k:0 should have been evicted")
	}
}

func TestNotifyDisabledOrUnconfigured(t *testing.T) {
	c := &capture{}
	n := New(c.client(), discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	// enabled=false → drop
	n.Notify(testEvent())

	n.SetEnabled(true)
	n.SetURL("")
	// url empty → drop
	n.Notify(testEvent())

	time.Sleep(50 * time.Millisecond)
	if c.count() != 0 {
		t.Fatalf("expected no posts, got %d", c.count())
	}

	// nil receiver must be a no-op everywhere.
	var nn *Notifier
	nn.Notify(testEvent())
	nn.SetEnabled(true)
	nn.SetURL("x")
	nn.SetFormat(FormatGeneric)
	if nn.Enabled() || nn.URL() != "" || nn.Format() != FormatGeneric {
		t.Fatal("nil receiver accessors")
	}
	if err := nn.Test(context.Background()); err == nil {
		t.Fatal("nil Test should error")
	}
}

func TestNotifyDoesNotBlockCaller(t *testing.T) {
	release := make(chan struct{})
	done := make(chan struct{})
	hung := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		defer close(done)
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	defer close(release)

	n := New(hung, discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	n.SetEnabled(true)
	n.SendTimeout = 100 * time.Millisecond

	start := time.Now()
	n.Notify(testEvent())
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("Notify blocked for %v", d)
	}
	// The hung send must be cut off by SendTimeout, not linger forever.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("send goroutine not released by timeout")
	}
}

func TestTestSendsSynchronouslyBypassingEnabled(t *testing.T) {
	c := &capture{}
	n := New(c.client(), discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	// enabled stays false: Test must still deliver.
	if err := n.Test(context.Background()); err != nil {
		t.Fatalf("test: %v", err)
	}
	if c.count() != 1 {
		t.Fatalf("posts = %d", c.count())
	}
	var m struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal(c.last(), &m); err != nil || m.Event != EventTest {
		t.Fatalf("test payload = %s err=%v", c.last(), err)
	}

	n.SetURL("")
	if err := n.Test(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Test without URL: %v", err)
	}
}

func TestTestReportsNon2xx(t *testing.T) {
	c := &capture{status: 500}
	n := New(c.client(), discardLog())
	n.SetURL("https://hooks.example.com/x")
	n.SetFormat(FormatGeneric)
	if err := n.Test(context.Background()); err == nil {
		t.Fatal("500 upstream should surface as error")
	}
}
