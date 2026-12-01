package usecase

import (
	"context"
	"crypto/sha256"
	"fmt"
	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"strings"
)

type MovieService struct {
	provider domain.MovieProvider
	cache    domain.Cache
	group    singleflight.Group
}

func NewMovieService(p domain.MovieProvider, c domain.Cache) *MovieService {
	return &MovieService{provider: p, cache: c}
}

func (s *MovieService) List(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error) {
	if !validPage(q.Page, q.Limit) || len(q.Keyword) > 200 || strings.ContainsAny(q.Keyword, "\x00\r\n") || (q.Sort != "" && q.Sort != "trending" && q.Sort != "recent") {
		return domain.Page[domain.Movie]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	var out domain.Page[domain.Movie]
	k := fmt.Sprintf("micro_anime:v1:movie_list:%x", sha256.Sum256([]byte(fmt.Sprintf("%+v", q))))
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (domain.Page[domain.Movie], error) {
		res, err := s.provider.List(c, q)
		if err == nil && s.cache != nil {
			s.cache.Set(c, k, res)
		}
		return res, err
	})
}

func (s *MovieService) Detail(ctx context.Context, id string) (*domain.Movie, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	var out domain.Movie
	k := fmt.Sprintf("micro_anime:v1:movie_detail:%s", id)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return &out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.Movie, error) {
		res, err := s.provider.Detail(c, id)
		if err == nil && res != nil && s.cache != nil {
			s.cache.Set(c, k, *res)
		}
		return res, err
	})
}

type cachedMoviePlayback struct {
	Stream    *domain.Stream    `json:"stream"`
	Qualities []string          `json:"qualities"`
	Subtitles []domain.Subtitle `json:"subtitles"`
}

func (s *MovieService) playbackCached(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	req.Episode = 1
	k := key("movie_playback", req)
	var cached cachedMoviePlayback
	if s.cache != nil && s.cache.Get(ctx, k, &cached) && cached.Stream != nil {
		return cached.Stream, cached.Qualities, cached.Subtitles, nil
	}
	bundle, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (*cachedMoviePlayback, error) {
		stream, qualities, subs, err := s.provider.Playback(c, req)
		if err != nil {
			return nil, err
		}
		payload := &cachedMoviePlayback{Stream: stream, Qualities: qualities, Subtitles: subs}
		if stream != nil && s.cache != nil {
			if tc, ok := s.cache.(ttlCache); ok {
				tc.SetWithTTL(c, k, *payload, streamCacheTTL)
			} else {
				s.cache.Set(c, k, *payload)
			}
		}
		return payload, nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return bundle.Stream, bundle.Qualities, bundle.Subtitles, nil
}

func (s *MovieService) Stream(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, error) {
	if !ValidID(req.AnimeID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	stream, _, _, err := s.playbackCached(ctx, req)
	return stream, err
}

func (s *MovieService) Qualities(ctx context.Context, req domain.PlaybackRequest) ([]string, error) {
	if !ValidID(req.AnimeID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	_, qualities, _, err := s.playbackCached(ctx, req)
	return qualities, err
}

func (s *MovieService) Subtitles(ctx context.Context, req domain.PlaybackRequest) ([]domain.Subtitle, error) {
	if !ValidID(req.AnimeID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	_, _, subs, err := s.playbackCached(ctx, req)
	return subs, err
}
