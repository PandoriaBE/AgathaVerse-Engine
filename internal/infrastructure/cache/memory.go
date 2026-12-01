package cache

import (
	"container/list"
	"context"
	"encoding/json"
	"sync"
	"time"
)

const (
	defaultMaxMemoryEntries = 4000
	defaultMaxMemoryBytes   = 64 << 20 // 64 MB budget
)

type memoryEntry struct {
	key       string
	data      []byte
	expiresAt time.Time
}

type Memory struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	lru        *list.List
	ttl        time.Duration
	maxEntries int
	maxBytes   int64
	totalBytes int64
	stopCh     chan struct{}
	closeOnce  sync.Once
}

func NewMemory(ttl time.Duration) *Memory {
	m := &Memory{
		entries:    make(map[string]*list.Element),
		lru:        list.New(),
		ttl:        ttl,
		maxEntries: defaultMaxMemoryEntries,
		maxBytes:   defaultMaxMemoryBytes,
		stopCh:     make(chan struct{}),
	}
	go m.cleanupLoop()
	return m
}

func (m *Memory) Close() error {
	m.closeOnce.Do(func() {
		close(m.stopCh)
	})
	return nil
}

func (m *Memory) cleanupLoop() {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.cleanup()
		case <-m.stopCh:
			return
		}
	}
}

func (m *Memory) removeElementLocked(el *list.Element) {
	entry := el.Value.(*memoryEntry)
	m.totalBytes -= int64(len(entry.data))
	delete(m.entries, entry.key)
	m.lru.Remove(el)
}

func (m *Memory) cleanup() {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for el := m.lru.Back(); el != nil; {
		prev := el.Prev()
		if now.After(el.Value.(*memoryEntry).expiresAt) {
			m.removeElementLocked(el)
		}
		el = prev
	}
}

func (m *Memory) Get(ctx context.Context, key string, out any) bool {
	data, ok := m.GetRaw(ctx, key)
	if !ok {
		return false
	}
	return json.Unmarshal(data, out) == nil
}

func (m *Memory) GetRaw(_ context.Context, key string) ([]byte, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	el, ok := m.entries[key]
	if !ok {
		return nil, false
	}
	entry := el.Value.(*memoryEntry)
	if now.After(entry.expiresAt) {
		m.removeElementLocked(el)
		return nil, false
	}
	m.lru.MoveToFront(el)
	return entry.data, true
}

func (m *Memory) Delete(_ context.Context, key string) {
	m.mu.Lock()
	if el, ok := m.entries[key]; ok {
		m.removeElementLocked(el)
	}
	m.mu.Unlock()
}

func (m *Memory) Set(ctx context.Context, key string, value any) {
	m.SetWithTTL(ctx, key, value, m.ttl)
}

func (m *Memory) SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration) {
	data, err := json.Marshal(value)
	if err != nil || len(data) > 2<<20 {
		return
	}
	m.SetRawWithTTL(ctx, key, data, ttl)
}

func (m *Memory) SetRawWithTTL(_ context.Context, key string, data []byte, ttl time.Duration) {
	if len(data) == 0 || len(data) > 2<<20 {
		return
	}
	if ttl <= 0 {
		ttl = m.ttl
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()
	if el, exists := m.entries[key]; exists {
		entry := el.Value.(*memoryEntry)
		m.totalBytes -= int64(len(entry.data))
		entry.data = cp
		entry.expiresAt = now.Add(ttl)
		m.totalBytes += int64(len(cp))
		m.lru.MoveToFront(el)
	} else {
		entry := &memoryEntry{
			key:       key,
			data:      cp,
			expiresAt: now.Add(ttl),
		}
		el := m.lru.PushFront(entry)
		m.entries[key] = el
		m.totalBytes += int64(len(cp))
	}

	if len(m.entries) > m.maxEntries || (m.maxBytes > 0 && m.totalBytes > m.maxBytes) {
		for el := m.lru.Back(); el != nil; {
			prev := el.Prev()
			if now.After(el.Value.(*memoryEntry).expiresAt) {
				m.removeElementLocked(el)
			}
			el = prev
		}
		for (len(m.entries) > m.maxEntries || (m.maxBytes > 0 && m.totalBytes > m.maxBytes)) && m.lru.Len() > 1 {
			tail := m.lru.Back()
			if tail == nil {
				break
			}
			m.removeElementLocked(tail)
		}
	}
}
