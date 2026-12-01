package cache

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const redisBreakerCooldown = 15 * time.Second

type Redis struct {
	client         *redis.Client
	ttl            time.Duration
	unhealthyUntil atomic.Int64
}

func New(address, password string, ttl time.Duration) *Redis {
	return &Redis{
		client: redis.NewClient(&redis.Options{
			Addr:                  address,
			Password:              password,
			DialTimeout:           500 * time.Millisecond,
			ReadTimeout:           400 * time.Millisecond,
			WriteTimeout:          400 * time.Millisecond,
			MaxRetries:            -1,
			PoolSize:              20,
			MinIdleConns:          2,
			ContextTimeoutEnabled: true,
		}),
		ttl: ttl,
	}
}

func (r *Redis) Ping(ctx context.Context) error {
	if r == nil || r.client == nil {
		return errors.New("redis client nil")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	err := r.client.Ping(ctx).Err()
	if err != nil {
		r.tripBreaker(err)
	}
	return err
}

func (r *Redis) isOpen() bool {
	if r == nil || r.client == nil {
		return true
	}
	until := r.unhealthyUntil.Load()
	return until > 0 && time.Now().UnixNano() < until
}

func (r *Redis) tripBreaker(err error) {
	if err == nil || errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) {
		return
	}
	now := time.Now()
	prev := r.unhealthyUntil.Swap(now.Add(redisBreakerCooldown).UnixNano())
	if prev < now.UnixNano() {
		slog.Warn("redis cache temporarily bypassed (circuit breaker open)", "cooldown", redisBreakerCooldown.String(), "error", err)
	}
}

func (r *Redis) Get(ctx context.Context, key string, out any) bool {
	ok, _ := r.GetWithTTL(ctx, key, out)
	return ok
}

func (r *Redis) GetWithTTL(ctx context.Context, key string, out any) (bool, time.Duration) {
	data, rem, ok := r.GetRawWithTTL(ctx, key)
	if !ok {
		return false, 0
	}
	if json.Unmarshal(data, out) != nil {
		return false, 0
	}
	return true, rem
}

func (r *Redis) GetRawWithTTL(ctx context.Context, key string) ([]byte, time.Duration, bool) {
	if r.isOpen() {
		return nil, 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	pipe := r.client.Pipeline()
	getCmd := pipe.Get(ctx, key)
	ttlCmd := pipe.PTTL(ctx, key)
	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		r.tripBreaker(err)
		return nil, 0, false
	}
	data, err := getCmd.Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			r.tripBreaker(err)
		}
		return nil, 0, false
	}
	if len(data) == 0 || len(data) > 2<<20 {
		return nil, 0, false
	}
	rem := ttlCmd.Val()
	if rem <= 0 {
		rem = r.ttl
	}
	return data, rem, true
}

func (r *Redis) Delete(ctx context.Context, key string) {
	if r.isOpen() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := r.client.Del(ctx, key).Err(); err != nil {
		r.tripBreaker(err)
	}
}

func (r *Redis) Set(ctx context.Context, key string, value any) {
	r.SetWithTTL(ctx, key, value, r.ttl)
}

func (r *Redis) SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration) {
	if r.isOpen() {
		return
	}
	data, err := json.Marshal(value)
	if err != nil || len(data) > 2<<20 {
		return
	}
	r.SetRawWithTTL(ctx, key, data, ttl)
}

func (r *Redis) SetRawWithTTL(ctx context.Context, key string, data []byte, ttl time.Duration) {
	if r.isOpen() || len(data) == 0 || len(data) > 2<<20 {
		return
	}
	if ttl <= 0 {
		ttl = r.ttl
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := r.client.Set(ctx, key, data, ttl).Err(); err != nil {
		r.tripBreaker(err)
	}
}

func (r *Redis) PFAddWithTTL(ctx context.Context, key string, ttl time.Duration, elements ...any) {
	if r == nil || r.client == nil || r.isOpen() || len(elements) == 0 {
		return
	}
	c, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	pipe := r.client.Pipeline()
	pipe.PFAdd(c, key, elements...)
	if ttl > 0 {
		pipe.Expire(c, key, ttl)
	}
	if _, err := pipe.Exec(c); err != nil {
		r.tripBreaker(err)
	}
}

func (r *Redis) PFCount(ctx context.Context, keys ...string) int64 {
	if r == nil || r.client == nil || r.isOpen() || len(keys) == 0 {
		return 0
	}
	c, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	n, err := r.client.PFCount(c, keys...).Result()
	if err != nil {
		r.tripBreaker(err)
		return 0
	}
	return n
}

func (r *Redis) Close() error {
	if r == nil || r.client == nil {
		return nil
	}
	return r.client.Close()
}
