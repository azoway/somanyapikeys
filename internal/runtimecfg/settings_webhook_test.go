package runtimecfg

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/store"
)

func newWebhookFixture(t *testing.T, cfg *config.Config) (*Manager, *store.Store, *notify.Notifier) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "wh.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	nt := notify.New(nil, nil)
	if cfg == nil {
		cfg = &config.Config{}
	}
	return &Manager{Store: st, Notify: nt, Cfg: cfg}, st, nt
}

func TestApplyWebhookSettings(t *testing.T) {
	// AllowPrivateEndpoints skips URL validation's DNS lookup, which the test
	// sandbox cannot perform for arbitrary hosts.
	m, st, nt := newWebhookFixture(t, &config.Config{AllowPrivateEndpoints: true})
	ctx := context.Background()

	err := m.Apply(ctx, Patch{
		WebhookEnabled: ptr(true),
		WebhookURL:     ptr("https://hooks.example.com/alert"),
		WebhookFormat:  ptr("feishu"),
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !nt.Enabled() || nt.URL() != "https://hooks.example.com/alert" || nt.Format() != notify.FormatFeishu {
		t.Fatalf("live state: enabled=%v url=%q format=%q", nt.Enabled(), nt.URL(), nt.Format())
	}
	if v, _ := st.GetMeta(ctx, KeyWebhookEnabled); v != "true" {
		t.Fatalf("persisted enabled = %q", v)
	}
	if v, _ := st.GetMeta(ctx, KeyWebhookURL); v != "https://hooks.example.com/alert" {
		t.Fatalf("persisted url = %q", v)
	}
	if v, _ := st.GetMeta(ctx, KeyWebhookFormat); v != "feishu" {
		t.Fatalf("persisted format = %q", v)
	}

	// Empty URL clears the webhook.
	if err := m.Apply(ctx, Patch{WebhookURL: ptr("")}); err != nil {
		t.Fatalf("clear url: %v", err)
	}
	if nt.URL() != "" {
		t.Fatalf("url not cleared: %q", nt.URL())
	}
}

func TestApplyWebhookValidation(t *testing.T) {
	cases := []struct {
		name  string
		patch Patch
	}{
		{"bad format", Patch{WebhookFormat: ptr("smoke-signal")}},
		{"bad scheme", Patch{WebhookURL: ptr("ftp://example.com/x")}},
		// SSRF policy: private targets rejected when AllowPrivateEndpoints=false.
		{"private url blocked", Patch{WebhookURL: ptr("http://127.0.0.1:9999/hook")}},
		{"metadata ip blocked", Patch{WebhookURL: ptr("http://169.254.169.254/hook")}},
		// Telegram format requires chat_id in the URL query.
		{"telegram missing chat_id", Patch{
			WebhookURL:    ptr("https://api.telegram.org/botTOKEN/sendMessage"),
			WebhookFormat: ptr("telegram"),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, st, nt := newWebhookFixture(t, nil)
			ctx := context.Background()

			err := m.Apply(ctx, tc.patch)
			assertValidation(t, err)
			if nt.URL() != "" || nt.Format() != notify.FormatGeneric || nt.Enabled() {
				t.Fatalf("live state mutated on rejected patch: url=%q format=%q enabled=%v",
					nt.URL(), nt.Format(), nt.Enabled())
			}
			for _, k := range []string{KeyWebhookEnabled, KeyWebhookURL, KeyWebhookFormat} {
				if v, _ := st.GetMeta(ctx, k); v != "" {
					t.Fatalf("meta %s persisted on rejected patch: %q", k, v)
				}
			}
		})
	}
}

func TestApplyWebhookPrivateURLAllowed(t *testing.T) {
	m, _, nt := newWebhookFixture(t, &config.Config{AllowPrivateEndpoints: true})
	ctx := context.Background()
	if err := m.Apply(ctx, Patch{WebhookURL: ptr("http://127.0.0.1:9999/hook")}); err != nil {
		t.Fatalf("allow-private apply: %v", err)
	}
	if nt.URL() != "http://127.0.0.1:9999/hook" {
		t.Fatalf("url = %q", nt.URL())
	}
}

func TestApplyTelegramFormatChecksExistingURL(t *testing.T) {
	// AllowPrivateEndpoints skips the DNS resolution step of URL validation so
	// the test does not depend on the sandbox resolver.
	m, _, _ := newWebhookFixture(t, &config.Config{AllowPrivateEndpoints: true})
	ctx := context.Background()
	// URL without chat_id saved first under generic format...
	if err := m.Apply(ctx, Patch{WebhookURL: ptr("https://api.telegram.org/botT/sendMessage")}); err != nil {
		t.Fatalf("apply url: %v", err)
	}
	// ...then switching format to telegram must be rejected (URL lacks chat_id).
	err := m.Apply(ctx, Patch{WebhookFormat: ptr("telegram")})
	assertValidation(t, err)
}

func TestRestoreWebhookPrecedence(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{
		WebhookEnabled: true,
		WebhookURL:     "https://env.example.com/hook",
		WebhookFormat:  "wecom",
	}
	m, st, nt := newWebhookFixture(t, cfg)

	// Env defaults only.
	m.Restore(ctx)
	if !nt.Enabled() || nt.URL() != "https://env.example.com/hook" || nt.Format() != notify.FormatWeCom {
		t.Fatalf("env restore: enabled=%v url=%q format=%q", nt.Enabled(), nt.URL(), nt.Format())
	}

	// Stored settings override env.
	if err := st.SetMetaMulti(ctx, map[string]string{
		KeyWebhookEnabled: "false",
		KeyWebhookURL:     "https://db.example.com/hook",
		KeyWebhookFormat:  "telegram",
	}); err != nil {
		t.Fatalf("seed meta: %v", err)
	}
	m.Restore(ctx)
	if nt.Enabled() || nt.URL() != "https://db.example.com/hook" || nt.Format() != notify.FormatTelegram {
		t.Fatalf("db restore: enabled=%v url=%q format=%q", nt.Enabled(), nt.URL(), nt.Format())
	}
}

func TestRestoreWebhookBadEnvFormatFallsBack(t *testing.T) {
	ctx := context.Background()
	m, _, nt := newWebhookFixture(t, &config.Config{WebhookFormat: "morse-code"})
	m.Restore(ctx)
	if nt.Format() != notify.FormatGeneric {
		t.Fatalf("format = %q, want generic fallback", nt.Format())
	}
}
