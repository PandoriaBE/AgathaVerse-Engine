package hybrid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/apperror"
)

const (
	episodeResolveTimeout = 30 * time.Second
	episodeRetryDelay     = 30 * time.Second
	maxEpisodeBackoffs    = 256
)

var errMovieRefresh = errors.New("movie streams use their own playback flow")

type playbackStore interface {
	GetStreamWithQualities(context.Context, string, int) (*domain.Stream, []domain.Subtitle, map[string]repository.QualitySource, string, error)
	SaveStreamWithQualities(context.Context, string, int, *domain.Stream, []domain.Subtitle, map[string]repository.QualitySource, string) error
	HasAnySubtitle(context.Context, string, int) (bool, error)
}

type episodeSource struct {
	stream    *domain.Stream
	subtitles []domain.Subtitle
	qualities map[string]repository.QualitySource
	referer   string
	movie     bool
}

type episodeBackoff struct {
	until time.Time
	code  apperror.Code
}

type episodeResolver struct {
	group         singleflight.Group
	refreshing    atomic.Bool
	mu            sync.Mutex
	backoffs      map[string]episodeBackoff
	overflowUntil time.Time
}

func (r *episodeResolver) backoff(key string) (apperror.Code, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	backoff, ok := r.backoffs[key]
	now := time.Now()
	if ok && !now.Before(backoff.until) {
		delete(r.backoffs, key)
		ok = false
	}
	if !ok && now.Before(r.overflowUntil) {
		return apperror.ExtractorUnavailable, true
	}
	return backoff.code, ok
}

func (r *episodeResolver) delay(key string, code apperror.Code) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.backoffs == nil {
		r.backoffs = make(map[string]episodeBackoff)
	}
	now := time.Now()
	if len(r.backoffs) >= maxEpisodeBackoffs {
		for id, backoff := range r.backoffs {
			if !now.Before(backoff.until) {
				delete(r.backoffs, id)
			}
		}
		if _, exists := r.backoffs[key]; !exists && len(r.backoffs) >= maxEpisodeBackoffs {
			r.overflowUntil = now.Add(episodeRetryDelay)
			return
		}
	}
	r.backoffs[key] = episodeBackoff{until: now.Add(episodeRetryDelay), code: code}
}

func episodeResolveKey(req domain.PlaybackRequest) string {
	return fmt.Sprintf("%s:%d", req.AnimeID, req.Episode)
}

func (p *PlaybackProvider) refreshDue(expiresAt string) bool {
	if p.extractor == nil || p.legacyMovie {
		return false
	}
	expiry, err := time.Parse(time.RFC3339, expiresAt)
	remaining := time.Until(expiry)
	return err == nil && remaining > 0 && remaining <= domain.PlaybackRefreshWindow
}

func (p *PlaybackProvider) refreshEpisode(ctx context.Context, req domain.PlaybackRequest, expiresAt string) {
	if !p.refreshDue(expiresAt) {
		return
	}
	if _, coolingDown := p.episodes.backoff(episodeResolveKey(req)); coolingDown {
		return
	}
	if !p.episodes.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer p.episodes.refreshing.Store(false)
		_, _ = p.loadEpisode(context.WithoutCancel(ctx), req, expiresAt)
	}()
}

func playbackExtractionError(err error) error {
	code := apperror.Map(err).Code
	switch code {
	case apperror.ExtractorTimeout, apperror.ExtractorUnavailable, apperror.ExtractorInvalidResponse, apperror.ExtractorFailed:
		return apperror.New(code, nil)
	default:
		if errors.Is(err, context.DeadlineExceeded) {
			return apperror.New(apperror.ExtractorTimeout, nil)
		}
		return apperror.New(apperror.ExtractorFailed, nil)
	}
}

func (p *PlaybackProvider) loadEpisode(ctx context.Context, req domain.PlaybackRequest, replaceExpiry string) (*episodeSource, error) {
	key := episodeResolveKey(req)
	cacheState := "miss"
	if replaceExpiry != "" {
		cacheState = "refresh"
	}
	work := p.episodes.group.DoChan(key, func() (result any, err error) {
		stage := "extract"
		defer func() {
			if recover() != nil {
				err = apperror.New(apperror.ExtractorFailed, nil)
				stage = "panic"
			}
			if err != nil && stage != "backoff" {
				code := apperror.Map(err).Code
				if code != apperror.EpisodeNotFound || replaceExpiry != "" {
					p.episodes.delay(key, code)
				}
				slog.Warn("anime stream resolution failed", "animeId", req.AnimeID, "episode", req.Episode,
					"cache", cacheState, "stage", stage, "responseCode", code)
			}
		}()
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), episodeResolveTimeout)
		defer cancel()
		var previous *episodeSource
		if p.repo != nil {
			stream, subs, qualities, referer, readErr := p.repo.GetStreamWithQualities(shared, req.AnimeID, req.Episode)
			if readErr == nil && stream != nil {
				previous = &episodeSource{stream: stream, subtitles: subs, qualities: qualities, referer: referer}
				if replaceExpiry == "" || stream.ExpiresAt != replaceExpiry {
					return previous, nil
				}
			}
		}
		if code, delayed := p.episodes.backoff(key); delayed {
			stage = "backoff"
			return nil, apperror.New(code, nil)
		}
		record, err := p.extractEpisode(shared, req, replaceExpiry != "")
		if errors.Is(err, errMovieRefresh) {
			p.episodes.delay(key, apperror.ExtractorUnavailable)
			if previous != nil && p.refreshDue(previous.stream.ExpiresAt) {
				return previous, nil
			}
			stage = "backoff"
			return nil, apperror.New(apperror.ExtractorUnavailable, nil)
		}
		if err != nil {
			return nil, err
		}
		if p.repo == nil || record.movie {
			return record, nil
		}
		stage = "expiry"
		expiry, parseErr := time.Parse(time.RFC3339, record.stream.ExpiresAt)
		previousExpiry, _ := time.Parse(time.RFC3339, replaceExpiry)
		if parseErr != nil || !expiry.After(time.Now()) || !expiry.After(previousExpiry) {
			return nil, apperror.New(apperror.ExtractorUnavailable, nil)
		}
		stage = "probe"
		if !p.verifyEpisodeSource(shared, record) {
			return nil, apperror.New(apperror.ExtractorUnavailable, nil)
		}
		if err := p.repo.SaveStreamWithQualities(shared, req.AnimeID, req.Episode, record.stream, record.subtitles, record.qualities, record.referer); err != nil {
			if replaceExpiry != "" {
				p.episodes.delay(key, apperror.ExtractorUnavailable)
			}
			slog.Warn("anime stream cache write failed", "animeId", req.AnimeID, "episode", req.Episode, "cache", cacheState)
		}
		return record, nil
	})
	select {
	case <-ctx.Done():
		return nil, playbackExtractionError(ctx.Err())
	case result := <-work:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*episodeSource), nil
	}
}
