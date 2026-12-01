package usecase

import (
	"context"
	"testing"
	"time"

	"micro_anime/internal/domain"
)

type playbackTTLRecorder struct {
	domain.Cache
	ttl time.Duration
}

func (c *playbackTTLRecorder) SetWithTTL(_ context.Context, _ string, _ any, ttl time.Duration) {
	c.ttl = ttl
}

func TestPlaybackBundleCacheDoesNotHideRefreshWindow(t *testing.T) {
	for _, tc := range []struct {
		remaining time.Duration
		minimum   time.Duration
		maximum   time.Duration
	}{
		{domain.PlaybackRefreshWindow + 30*time.Second, 28 * time.Second, 30 * time.Second},
		{5 * time.Minute, time.Minute, time.Minute},
		{20 * time.Second, 0, 0},
	} {
		cache := &playbackTTLRecorder{}
		s := &StreamingService{cache: cache}
		expiry := time.Now().Add(tc.remaining).Format(time.RFC3339)
		s.setCacheWithExpiry(context.Background(), "episode", struct{}{}, expiry)
		if cache.ttl < tc.minimum || cache.ttl > tc.maximum {
			t.Errorf("for time remaining %v, cached for %v, want %v-%v", tc.remaining, cache.ttl, tc.minimum, tc.maximum)
		}
	}
}
