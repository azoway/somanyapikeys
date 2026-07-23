package proxy

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

func TestEndpointModelLimiterQueues(t *testing.T) {
	lim := newEndpointModelLimiter(1, 2*time.Second)
	rel1, err := lim.acquire(context.Background(), "1|m")
	if err != nil {
		t.Fatal(err)
	}

	var got atomic.Bool
	done := make(chan struct{})
	go func() {
		rel2, err := lim.acquire(context.Background(), "1|m")
		if err != nil {
			t.Errorf("second acquire: %v", err)
			close(done)
			return
		}
		got.Store(true)
		rel2()
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	if got.Load() {
		t.Fatal("second acquire should block while first holds slot")
	}
	rel1()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("second acquire did not unblock")
	}
	if !got.Load() {
		t.Fatal("expected second acquire success")
	}
}

func TestEndpointModelLimiterTimeout(t *testing.T) {
	lim := newEndpointModelLimiter(1, 80*time.Millisecond)
	rel, err := lim.acquire(context.Background(), "ep|model")
	if err != nil {
		t.Fatal(err)
	}
	defer rel()

	_, err = lim.acquire(context.Background(), "ep|model")
	if !errors.Is(err, errInflightTimeout) {
		t.Fatalf("want timeout, got %v", err)
	}
}

func TestEndpointModelLimiterDifferentKeysIndependent(t *testing.T) {
	lim := newEndpointModelLimiter(1, 0)
	r1, err := lim.acquire(context.Background(), "1|a")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := lim.acquire(context.Background(), "1|b")
	if err != nil {
		t.Fatal(err)
	}
	r1()
	r2()
}

func TestEndpointModelLimiterFullNoWait(t *testing.T) {
	lim := newEndpointModelLimiter(1, 0)
	r, err := lim.acquire(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	defer r()
	_, err = lim.acquire(context.Background(), "k")
	if !errors.Is(err, errInflightFull) {
		t.Fatalf("want full, got %v", err)
	}
}

func TestInflightKey(t *testing.T) {
	if inflightKey(3, "m") != "3|m" {
		t.Fatal(inflightKey(3, "m"))
	}
	if inflightKey(0, "") != "0|_" {
		t.Fatal(inflightKey(0, ""))
	}
}

func TestSetRetryAfterCapacity(t *testing.T) {
	rr := httptest.NewRecorder()
	setRetryAfter(rr, 503, nil, keypool.ClassifyResult{
		Status:   store.StatusRateLimited,
		Capacity: true,
	})
	if rr.Header().Get("Retry-After") != "2" {
		t.Fatalf("Retry-After=%q", rr.Header().Get("Retry-After"))
	}
}

func TestLimiterConcurrency(t *testing.T) {
	const max = 4
	const n = 20
	lim := newEndpointModelLimiter(max, 3*time.Second)
	var inflight atomic.Int32
	var peak atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := lim.acquire(context.Background(), "shared")
			if err != nil {
				t.Errorf("acquire: %v", err)
				return
			}
			cur := inflight.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			inflight.Add(-1)
			rel()
		}()
	}
	wg.Wait()
	if peak.Load() > int32(max) {
		t.Fatalf("peak inflight %d > max %d", peak.Load(), max)
	}
}
