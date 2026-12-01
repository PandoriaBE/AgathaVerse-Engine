package cache

import (
	"context"
	"encoding/json"
	"micro_anime/internal/domain"
	"time"
)

type ttlGetter interface {
	GetWithTTL(ctx context.Context, key string, out any) (bool, time.Duration)
}

type rawTTLGetter interface {
	GetRawWithTTL(ctx context.Context, key string) ([]byte, time.Duration, bool)
}

type rawTTLSetter interface {
	SetRawWithTTL(ctx context.Context, key string, data []byte, ttl time.Duration)
}

type ttlSetter interface {
	SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration)
}

type cacheDeleter interface {
	Delete(ctx context.Context, key string)
}

type Tiered struct {
	l1 domain.Cache
	l2 domain.Cache
}

func NewTiered(l1, l2 domain.Cache) *Tiered {
	return &Tiered{l1: l1, l2: l2}
}

func (t *Tiered) Get(ctx context.Context, key string, out any) bool {
	if t.l1 != nil && t.l1.Get(ctx, key, out) {
		return true
	}
	if t.l2 != nil {
		// Fast path: avoid double JSON marshal/unmarshal when promoting L2 bytes into L1.
		if rg, ok := t.l2.(rawTTLGetter); ok {
			if raw, rem, hit := rg.GetRawWithTTL(ctx, key); hit {
				if json.Unmarshal(raw, out) != nil {
					return false
				}
				if t.l1 != nil {
					if rs, ok := t.l1.(rawTTLSetter); ok {
						rs.SetRawWithTTL(ctx, key, raw, rem)
					} else if s, ok := t.l1.(ttlSetter); ok && rem > 0 {
						s.SetWithTTL(ctx, key, out, rem)
					} else {
						t.l1.Set(ctx, key, out)
					}
				}
				return true
			}
			return false
		}
		var hit bool
		var rem time.Duration
		if g, ok := t.l2.(ttlGetter); ok {
			hit, rem = g.GetWithTTL(ctx, key, out)
		} else {
			hit = t.l2.Get(ctx, key, out)
		}
		if hit {
			if t.l1 != nil {
				if s, ok := t.l1.(ttlSetter); ok && rem > 0 {
					s.SetWithTTL(ctx, key, out, rem)
				} else {
					t.l1.Set(ctx, key, out)
				}
			}
			return true
		}
	}
	return false
}

func (t *Tiered) Set(ctx context.Context, key string, value any) {
	t.setWithOptionalTTL(ctx, key, value, 0)
}

func (t *Tiered) SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration) {
	t.setWithOptionalTTL(ctx, key, value, ttl)
}

func (t *Tiered) setWithOptionalTTL(ctx context.Context, key string, value any, ttl time.Duration) {
	// Fast path: marshal once when both configured tiers accept raw JSON bytes.
	rs1, ok1 := t.l1.(rawTTLSetter)
	rs2, ok2 := t.l2.(rawTTLSetter)
	if (t.l1 == nil || ok1) && (t.l2 == nil || ok2) {
		data, err := json.Marshal(value)
		if err != nil || len(data) == 0 || len(data) > 2<<20 {
			return
		}
		if ok1 {
			rs1.SetRawWithTTL(ctx, key, data, ttl)
		}
		if ok2 {
			rs2.SetRawWithTTL(ctx, key, data, ttl)
		}
		return
	}
	if t.l1 != nil {
		if ttl > 0 {
			if s, ok := t.l1.(ttlSetter); ok {
				s.SetWithTTL(ctx, key, value, ttl)
			} else {
				t.l1.Set(ctx, key, value)
			}
		} else {
			t.l1.Set(ctx, key, value)
		}
	}
	if t.l2 != nil {
		if ttl > 0 {
			if s, ok := t.l2.(ttlSetter); ok {
				s.SetWithTTL(ctx, key, value, ttl)
			} else {
				t.l2.Set(ctx, key, value)
			}
		} else {
			t.l2.Set(ctx, key, value)
		}
	}
}

func (t *Tiered) Delete(ctx context.Context, key string) {
	if d, ok := t.l1.(cacheDeleter); ok {
		d.Delete(ctx, key)
	}
	if d, ok := t.l2.(cacheDeleter); ok {
		d.Delete(ctx, key)
	}
}
