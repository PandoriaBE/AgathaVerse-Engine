package usecase

import (
	"context"
	"testing"
	"time"

	"micro_anime/internal/domain"
)

type scriptedPlayback struct {
	subs []domain.Subtitle
}

func (p *scriptedPlayback) ResolveAll(context.Context, domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	exp := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	return &domain.Stream{URL: "https://stream.test/x.m3u8", Quality: "1080p", ExpiresAt: exp}, []string{"1080p"}, p.subs, nil
}
func (p *scriptedPlayback) Stream(context.Context, domain.PlaybackRequest) (*domain.Stream, error) {
	return nil, nil
}
func (p *scriptedPlayback) Qualities(context.Context, domain.PlaybackRequest) ([]string, error) {
	return nil, nil
}
func (p *scriptedPlayback) Subtitles(context.Context, domain.PlaybackRequest) ([]domain.Subtitle, error) {
	return nil, nil
}

var subtitleReq = domain.PlaybackRequest{AnimeID: "97940", Episode: 50}

func TestBundleWithoutSubtitlesIsCachedBriefly(t *testing.T) {
	for _, tc := range []struct {
		name    string
		subs    []domain.Subtitle
		wantMax time.Duration
		wantMin time.Duration
	}{
		{"no subtitles", nil, noSubtitleCacheTTL, noSubtitleCacheTTL},
		{"with subtitles", []domain.Subtitle{{Language: "English", URL: "https://stream.test/en.vtt"}}, streamCacheTTL, 2 * time.Minute},
	} {
		cache := &playbackTTLRecorder{Cache: missCache{}}
		s := NewStreamingService(&scriptedPlayback{subs: tc.subs}, nil)
		s.SetCache(cache)
		if _, err := s.Subtitles(context.Background(), subtitleReq); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if cache.ttl < tc.wantMin || cache.ttl > tc.wantMax {
			t.Errorf("%s: cached for %v, want %v-%v", tc.name, cache.ttl, tc.wantMin, tc.wantMax)
		}
	}
}

type missCache struct{}

func (missCache) Get(context.Context, string, any) bool { return false }
func (missCache) Set(context.Context, string, any)      {}
