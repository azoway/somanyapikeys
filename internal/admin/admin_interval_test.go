package admin

import (
	"testing"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/config"
)

func TestParseProbeInterval(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"30m", 30 * time.Minute},
		{"24h", 24 * time.Hour},
		{"7d", 7 * 24 * time.Hour},
		{"365d", 365 * 24 * time.Hour},
		{"1d12h", 36 * time.Hour},
		{"1.5d", time.Duration(1.5 * 24 * float64(time.Hour))},
	}
	for _, tc := range cases {
		got, err := config.ParseFlexibleDuration(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("%q: got %v want %v", tc.in, got, tc.want)
		}
	}
	if _, err := config.ParseFlexibleDuration(""); err == nil {
		t.Fatal("empty should error")
	}
	if _, err := config.ParseFlexibleDuration("not-a-duration"); err == nil {
		t.Fatal("invalid should error")
	}
}
