package cache

import (
	"context"
	"testing"
	"time"
)

func TestMemoryCache(t *testing.T) {
	c := NewMemory(100 * time.Millisecond)
	ctx := context.Background()

	type data struct {
		Name string
	}

	c.Set(ctx, "k1", data{Name: "anime"})

	var out data
	if !c.Get(ctx, "k1", &out) {
		t.Fatal("expected get to succeed")
	}
	if out.Name != "anime" {
		t.Fatalf("expected anime, got %s", out.Name)
	}

	time.Sleep(150 * time.Millisecond)
	var expired data
	if c.Get(ctx, "k1", &expired) {
		t.Fatal("expected key to expire")
	}
}

func TestTieredCache(t *testing.T) {
	mem := NewMemory(time.Minute)
	tiered := NewTiered(mem, nil)
	ctx := context.Background()

	tiered.Set(ctx, "t1", map[string]string{"foo": "bar"})

	var out map[string]string
	if !tiered.Get(ctx, "t1", &out) {
		t.Fatal("expected tiered get to succeed from memory")
	}
	if out["foo"] != "bar" {
		t.Fatalf("unexpected value: %v", out)
	}
}

func TestMemoryCache_LRUEviction(t *testing.T) {
	c := NewMemory(time.Minute)
	defer c.Close()
	c.maxEntries = 2
	ctx := context.Background()

	c.Set(ctx, "k1", "v1")
	c.Set(ctx, "k2", "v2")

	// Touch k1 so k2 becomes least-recently used.
	var got string
	if !c.Get(ctx, "k1", &got) || got != "v1" {
		t.Fatalf("expected k1 hit, got %q", got)
	}

	// Inserting k3 must evict k2 (LRU), keeping k1 and k3.
	c.Set(ctx, "k3", "v3")
	if c.Get(ctx, "k2", &got) {
		t.Fatal("expected k2 to be evicted as LRU")
	}
	if !c.Get(ctx, "k1", &got) || got != "v1" {
		t.Fatal("expected hot key k1 to remain in cache")
	}
	if !c.Get(ctx, "k3", &got) || got != "v3" {
		t.Fatal("expected newly inserted key k3 to remain in cache")
	}
}

type spyRawCache struct {
	rawWrites int
	lastData  []byte
}

func (s *spyRawCache) Get(_ context.Context, _ string, _ any) bool { return false }
func (s *spyRawCache) Set(_ context.Context, _ string, _ any)      { panic("unexpected Set") }
func (s *spyRawCache) SetRawWithTTL(_ context.Context, _ string, data []byte, _ time.Duration) {
	s.rawWrites++
	s.lastData = append([]byte(nil), data...)
}

func TestTieredCache_SingleMarshalRawWrite(t *testing.T) {
	l1 := NewMemory(time.Minute)
	defer l1.Close()
	l2 := &spyRawCache{}
	tiered := NewTiered(l1, l2)
	ctx := context.Background()

	tiered.SetWithTTL(ctx, "k", map[string]string{"hello": "world"}, 5*time.Minute)
	if l2.rawWrites != 1 {
		t.Fatalf("expected l2 SetRawWithTTL to be called once, got %d", l2.rawWrites)
	}
	var out map[string]string
	if !l1.Get(ctx, "k", &out) || out["hello"] != "world" {
		t.Fatalf("expected l1 to contain raw-written value, got %v", out)
	}
}
