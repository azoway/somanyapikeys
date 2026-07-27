// Package notify posts operator alert events (key auto-disabled, pool
// exhausted, probe failure spike) to a single configured webhook. Delivery is
// best-effort: async, one attempt, hard timeout. Alerting is advisory, so a
// failed post is logged and dropped — a retry queue would add persistent state
// and could amplify an upstream outage for a best-effort signal.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Event types emitted by the gateway.
const (
	EventKeyDisabled   = "key_auto_disabled"
	EventPoolExhausted = "no_available_key"
	EventProbeFailRate = "probe_failure_rate"
	EventTest          = "webhook_test"
)

// Webhook payload formats.
const (
	FormatGeneric  = "generic"
	FormatFeishu   = "feishu"
	FormatWeCom    = "wecom"
	FormatTelegram = "telegram"
)

// Formats lists every accepted webhook_format value (settings validation).
var Formats = []string{FormatGeneric, FormatFeishu, FormatWeCom, FormatTelegram}

func ValidFormat(f string) bool {
	for _, v := range Formats {
		if v == f {
			return true
		}
	}
	return false
}

// DefaultCooldown suppresses repeats of the same (type, dedupe key) pair.
// The dedupe state is in-memory only: a restart clears it, so the first
// occurrence after boot always notifies again.
const DefaultCooldown = 10 * time.Minute

const defaultSendTimeout = 5 * time.Second

// maxDedupeEntries hard-caps the in-memory cooldown map. Beyond this, the
// oldest entries are evicted so unique model/key cardinality cannot grow
// unbounded or silently disable cooldown.
const maxDedupeEntries = 256

// maxInflightPosts caps concurrent webhook POSTs so a multi-key disable wave
// or unique-model pool-exhausted storm cannot pin the shared outbound client.
const maxInflightPosts = 8

// ErrNotConfigured is returned by Test when no webhook URL is set (maps to 400).
var ErrNotConfigured = errors.New("webhook_url is not set")

// Field is one ordered key/value detail line of an event.
type Field struct {
	Name  string
	Value string
}

// Event is one alert occurrence.
type Event struct {
	Type    string
	Title   string
	Message string
	Fields  []Field
	// DedupeKey scopes the cooldown window within Type (e.g. "ep:3" so each
	// endpoint alerts independently). Empty = one window for the whole Type.
	DedupeKey string
	At        time.Time
}

// Notifier holds the runtime webhook config and the dedupe state. All methods
// are safe on a nil receiver so call sites need no wiring guards (same
// convention as the metrics registry).
type Notifier struct {
	// Cooldown overrides the per-(type, dedupe key) suppression window (0 = DefaultCooldown).
	Cooldown time.Duration
	// SendTimeout bounds one webhook POST end-to-end (0 = 5s).
	SendTimeout time.Duration

	client *http.Client
	log    *slog.Logger

	mu       sync.Mutex
	enabled  bool
	url      string
	format   string
	last     map[string]time.Time
	inflight int
	now      func() time.Time
}

// New builds a Notifier. client should be the guarded outbound HTTP client so
// webhook posts obey the same private-network (SSRF) dial policy as upstream
// calls; nil falls back to http.DefaultClient (tests).
func New(client *http.Client, log *slog.Logger) *Notifier {
	return &Notifier{
		client: client,
		log:    log,
		last:   map[string]time.Time{},
		now:    time.Now,
	}
}

func (n *Notifier) SetEnabled(v bool) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.enabled = v
	n.mu.Unlock()
}

// SetURL stores the webhook URL. Validation (shape + private-network policy)
// happens in runtimecfg before this is called.
func (n *Notifier) SetURL(u string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.url = strings.TrimSpace(u)
	n.mu.Unlock()
}

func (n *Notifier) SetFormat(f string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.format = f
	n.mu.Unlock()
}

func (n *Notifier) Enabled() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.enabled
}

func (n *Notifier) URL() string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.url
}

func (n *Notifier) Format() string {
	if n == nil {
		return FormatGeneric
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.format == "" {
		return FormatGeneric
	}
	return n.format
}

// Notify queues one event for async delivery. It never blocks the caller: the
// cooldown check runs under a short mutex and the HTTP POST happens in its own
// goroutine with a hard timeout. Duplicate (type, dedupe key) pairs inside the
// cooldown window are dropped silently. Concurrent posts are hard-capped.
func (n *Notifier) Notify(ev Event) {
	if n == nil {
		return
	}
	n.mu.Lock()
	if !n.enabled || n.url == "" {
		n.mu.Unlock()
		return
	}
	key := ev.Type
	if ev.DedupeKey != "" {
		key += ":" + ev.DedupeKey
	}
	now := n.now()
	cd := n.Cooldown
	if cd <= 0 {
		cd = DefaultCooldown
	}
	if t, ok := n.last[key]; ok && now.Sub(t) < cd {
		n.mu.Unlock()
		return
	}
	if n.inflight >= maxInflightPosts {
		n.mu.Unlock()
		n.logger().Warn("webhook notify dropped: inflight cap",
			"event", ev.Type, "inflight", maxInflightPosts)
		return
	}
	// Bound the dedupe map: expire cooled entries first, then evict the oldest
	// live entries so unique model/key storms cannot grow the map forever or
	// disable cooldown for every new key.
	if len(n.last) >= maxDedupeEntries {
		for k, t := range n.last {
			if now.Sub(t) >= cd {
				delete(n.last, k)
			}
		}
	}
	for len(n.last) >= maxDedupeEntries {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, t := range n.last {
			if first || t.Before(oldestTime) {
				oldestKey, oldestTime, first = k, t, false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(n.last, oldestKey)
	}
	n.last[key] = now
	n.inflight++
	postURL, format := n.url, n.format
	n.mu.Unlock()

	if ev.At.IsZero() {
		ev.At = now.UTC()
	}
	go func() {
		defer func() {
			n.mu.Lock()
			if n.inflight > 0 {
				n.inflight--
			}
			n.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), n.sendTimeout())
		defer cancel()
		if err := n.post(ctx, postURL, format, ev); err != nil {
			n.logger().Warn("webhook notify failed", "event", ev.Type, "err", err)
		}
	}()
}

// Test sends a synchronous test event with the current URL/format, bypassing
// the enabled flag and the cooldown window so the dashboard "send test" button
// works while the operator is still configuring.
func (n *Notifier) Test(ctx context.Context) error {
	if n == nil {
		return ErrNotConfigured
	}
	n.mu.Lock()
	postURL, format := n.url, n.format
	n.mu.Unlock()
	if postURL == "" {
		return ErrNotConfigured
	}
	return n.post(ctx, postURL, format, Event{
		Type:    EventTest,
		Title:   "Webhook test",
		Message: "somanyapikeys webhook notifications are configured correctly",
		At:      n.now().UTC(),
	})
}

func (n *Notifier) post(ctx context.Context, postURL, format string, ev Event) error {
	payload, err := BuildPayload(format, postURL, ev)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "somanyapikeys-notify/1.0")
	resp, err := n.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook responded %d", resp.StatusCode)
	}
	return nil
}

// BuildPayload renders an event into the request body for the given format.
// rawURL is needed for the telegram format (chat_id lives in the URL query).
func BuildPayload(format, rawURL string, ev Event) ([]byte, error) {
	switch format {
	case FormatFeishu:
		// Feishu custom bot text message:
		// https://open.feishu.cn/open-apis/bot/v2/hook/<token>
		return json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": renderText(ev)},
		})
	case FormatWeCom:
		// WeCom (企业微信) group bot text message:
		// https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<key>
		return json.Marshal(map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": renderText(ev)},
		})
	case FormatTelegram:
		// Telegram convention: the operator supplies the FULL sendMessage URL
		// including bot token and chat_id, e.g.
		//   https://api.telegram.org/bot<token>/sendMessage?chat_id=<chat_id>
		// chat_id is lifted from the query into the JSON body because the Bot
		// API does not guarantee merging of query and body parameters.
		chatID, err := telegramChatID(rawURL)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{
			"chat_id": chatID,
			"text":    renderText(ev),
		})
	case FormatGeneric, "":
		fields := map[string]string{}
		for _, f := range ev.Fields {
			fields[f.Name] = f.Value
		}
		out := map[string]any{
			"source":  "somanyapikeys",
			"event":   ev.Type,
			"title":   ev.Title,
			"message": ev.Message,
			"at":      ev.At.UTC().Format(time.RFC3339),
		}
		if len(fields) > 0 {
			out["fields"] = fields
		}
		return json.Marshal(out)
	default:
		return nil, fmt.Errorf("unknown webhook format %q", format)
	}
}

// ValidateTelegramURL checks the telegram-format convention: the configured
// URL must carry a chat_id query parameter (see BuildPayload).
func ValidateTelegramURL(rawURL string) error {
	_, err := telegramChatID(rawURL)
	return err
}

func telegramChatID(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid telegram url: %w", err)
	}
	id := strings.TrimSpace(u.Query().Get("chat_id"))
	if id == "" {
		return "", fmt.Errorf("telegram format requires chat_id in the URL query, e.g. https://api.telegram.org/bot<token>/sendMessage?chat_id=<chat_id>")
	}
	return id, nil
}

func renderText(ev Event) string {
	var b strings.Builder
	b.WriteString("[somanyapikeys] ")
	b.WriteString(ev.Title)
	if ev.Message != "" {
		b.WriteString("\n")
		b.WriteString(ev.Message)
	}
	for _, f := range ev.Fields {
		b.WriteString("\n")
		b.WriteString(f.Name)
		b.WriteString(": ")
		b.WriteString(f.Value)
	}
	if !ev.At.IsZero() {
		b.WriteString("\ntime: ")
		b.WriteString(ev.At.UTC().Format(time.RFC3339))
	}
	return b.String()
}

func (n *Notifier) httpClient() *http.Client {
	if n.client != nil {
		return n.client
	}
	return http.DefaultClient
}

func (n *Notifier) sendTimeout() time.Duration {
	if n.SendTimeout > 0 {
		return n.SendTimeout
	}
	return defaultSendTimeout
}

func (n *Notifier) logger() *slog.Logger {
	if n.log != nil {
		return n.log
	}
	return slog.Default()
}
