package proxy

import (
	"testing"
	"time"
)

func TestCapacityBackoffDelay(t *testing.T) {
	d1 := capacityBackoffDelay(time.Second, 1, 1)
	if d1 < time.Second || d1 > 2*time.Second {
		t.Fatalf("hit1 %v", d1)
	}
	d6 := capacityBackoffDelay(time.Second, 6, 6)
	if d6 > 8*time.Second+2*time.Second {
		t.Fatalf("should cap near 8s, got %v", d6)
	}
	// base 1s * 6 = 6s + jitter <= 8s
	if d6 < 6*time.Second {
		t.Fatalf("expected at least 6s, got %v", d6)
	}
	zero := capacityBackoffDelay(0, 1, 1)
	if zero < time.Second {
		t.Fatalf("zero base fallback %v", zero)
	}
}
