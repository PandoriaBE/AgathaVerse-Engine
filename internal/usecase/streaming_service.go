package usecase

import (
	"context"
	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"time"
)

const streamCacheTTL = 10 * time.Minute

// noSubtitleCacheTTL keeps a bundle without subtitles only briefly, so the next request retries the
// external subtitle fallback instead of serving "no subtitles" for the whole stream cache window.
const noSubtitleCacheTTL = time.Minute

type playbackAllResolver interface {
	ResolveAll(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error)
}

type cachedPlaybackBundle struct {
	Stream    *domain.Stream    `json:"stream"`
	Qualities []string          `json:"qualities"`
	Subtitles []domain.Subtitle `json:"subtitles"`
}

type StreamingService struct {
	playback  domain.PlaybackProvider
	downloads domain.DownloadProvider
	cache     domain.Cache
	group     singleflight.Group
}

func NewStreamingService(p domain.PlaybackProvider, d domain.DownloadProvider) *StreamingService {
	return &StreamingService{playback: p, downloads: d}
}

func (s *StreamingService) SetCache(c domain.Cache) {
	s.cache = c
}

func (s *StreamingService) setCache(ctx context.Context, k string, val any) {
	if s.cache == nil {
		return
	}
	if tc, ok := s.cache.(ttlCache); ok {
		tc.SetWithTTL(ctx, k, val, streamCacheTTL)
		return
	}
	s.cache.Set(ctx, k, val)
}

func (s *StreamingService) setCacheWithExpiry(ctx context.Context, k string, val any, expiresAt string) {
	if s.cache == nil {
		return
	}
	ttl := streamCacheTTL
	if expiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, expiresAt); err == nil {
			remaining := time.Until(exp)
			if remaining <= 30*time.Second {
				return
			}
			if remaining > domain.PlaybackRefreshWindow {
				// Allow the next request near expiry to reach the refresh check.
				ttl = min(ttl, remaining-domain.PlaybackRefreshWindow)
			} else {
				ttl = min(time.Minute, remaining-30*time.Second)
			}
		}
	}
	if tc, ok := s.cache.(ttlCache); ok {
		tc.SetWithTTL(ctx, k, val, ttl)
		return
	}
	s.cache.Set(ctx, k, val)
}

func normalizedPlaybackKey(prefix string, r domain.PlaybackRequest) string {
	q := r.Quality
	if q == "" {
		q = "auto"
	}
	return key(prefix, domain.PlaybackRequest{AnimeID: r.AnimeID, Episode: r.Episode, Quality: q})
}

func isStreamExpired(s *domain.Stream) bool {
	if s == nil || s.ExpiresAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, s.ExpiresAt)
	return err == nil && time.Now().UTC().After(exp.Add(-15*time.Second))
}

func validatePlayback(r domain.PlaybackRequest) error {
	if !ValidID(r.AnimeID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if r.Episode < 1 || r.Episode > 100000 || len(r.Quality) > 16 || len(r.Subtitle) > 16 {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	return nil
}

func (s *StreamingService) resolveBundle(ctx context.Context, r domain.PlaybackRequest) (*cachedPlaybackBundle, bool, error) {
	resolver, ok := s.playback.(playbackAllResolver)
	if !ok {
		return nil, false, nil
	}
	k := normalizedPlaybackKey("playback_bundle", r)
	var cached cachedPlaybackBundle
	if s.cache != nil && s.cache.Get(ctx, k, &cached) && cached.Stream != nil && !isStreamExpired(cached.Stream) {
		return &cached, true, nil
	}
	bundle, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (*cachedPlaybackBundle, error) {
		stream, qualities, subs, err := resolver.ResolveAll(c, r)
		if err != nil {
			return nil, err
		}
		b := &cachedPlaybackBundle{Stream: stream, Qualities: qualities, Subtitles: subs}
		if stream != nil {
			if len(subs) == 0 {
				if tc, ok := s.cache.(ttlCache); ok {
					tc.SetWithTTL(c, k, *b, noSubtitleCacheTTL)
				}
			} else {
				s.setCacheWithExpiry(c, k, *b, stream.ExpiresAt)
			}
		}
		return b, nil
	})
	if err != nil {
		return nil, true, err
	}
	return bundle, true, nil
}

func (s *StreamingService) Stream(ctx context.Context, r domain.PlaybackRequest) (*domain.Stream, error) {
	if err := validatePlayback(r); err != nil {
		return nil, err
	}
	if bundle, handled, err := s.resolveBundle(ctx, r); handled {
		if err != nil {
			return nil, err
		}
		return bundle.Stream, nil
	}
	k := key("stream", r)
	var cached domain.Stream
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		return &cached, nil
	}
	out, err := s.playback.Stream(ctx, r)
	if err == nil && out != nil {
		s.setCache(ctx, k, *out)
	}
	return out, err
}
func (s *StreamingService) Qualities(ctx context.Context, r domain.PlaybackRequest) ([]string, error) {
	if err := validatePlayback(r); err != nil {
		return nil, err
	}
	if bundle, handled, err := s.resolveBundle(ctx, r); handled {
		if err != nil {
			return nil, err
		}
		return bundle.Qualities, nil
	}
	k := key("qualities", r)
	var cached []string
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		return cached, nil
	}
	out, err := s.playback.Qualities(ctx, r)
	if err == nil && len(out) > 0 {
		s.setCache(ctx, k, out)
	}
	return out, err
}
func (s *StreamingService) Subtitles(ctx context.Context, r domain.PlaybackRequest) ([]domain.Subtitle, error) {
	if err := validatePlayback(r); err != nil {
		return nil, err
	}
	if bundle, handled, err := s.resolveBundle(ctx, r); handled {
		if err != nil {
			return nil, err
		}
		return bundle.Subtitles, nil
	}
	k := key("subtitles", r)
	var cached []domain.Subtitle
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		return cached, nil
	}
	out, err := s.playback.Subtitles(ctx, r)
	if err == nil && len(out) > 0 {
		s.setCache(ctx, k, out)
	}
	return out, err
}
func (s *StreamingService) Download(ctx context.Context, user string, r domain.PlaybackRequest) (*domain.DownloadJob, error) {
	if err := validatePlayback(r); err != nil {
		return nil, err
	}
	return s.downloads.Start(ctx, user, r)
}
