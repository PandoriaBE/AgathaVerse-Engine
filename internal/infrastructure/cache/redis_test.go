package cache

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestRedisUnavailableIsCacheMiss(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	cache := New(address, "", time.Minute)
	defer cache.Close()
	var out map[string]any
	start := time.Now()
	if cache.Get(context.Background(), "micro_anime:v1:test", &out) {
		t.Fatal("unavailable was a hit")
	}
	cache.Set(context.Background(), "micro_anime:v1:test", map[string]int{"x": 1})
	if time.Since(start) > 2*time.Second {
		t.Fatal("fallback exceeded budget")
	}
	// Second call while circuit breaker is open must return near-instantly
	breakerStart := time.Now()
	if cache.Get(context.Background(), "micro_anime:v1:test", &out) {
		t.Fatal("expected cache miss while breaker open")
	}
	if time.Since(breakerStart) > 50*time.Millisecond {
		t.Fatalf("expected instant circuit breaker bypass, took %v", time.Since(breakerStart))
	}
}
