package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type AnimeService struct {
	metadata domain.MetadataProvider
	episodes domain.EpisodeProvider
	cache    domain.Cache
	group    singleflight.Group
}

func NewAnimeService(m domain.MetadataProvider, e domain.EpisodeProvider, c domain.Cache) *AnimeService {
	return &AnimeService{metadata: m, episodes: e, cache: c}
}

type singleflightPanicError struct {
	val any
}

func (e singleflightPanicError) Error() string {
	return fmt.Sprintf("panic: %v", e.val)
}

func doSingleflight[T any](ctx context.Context, g *singleflight.Group, k string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	ch := g.DoChan(k, func() (res any, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = singleflightPanicError{val: r}
			}
		}()
		sharedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return fn(sharedCtx)
	})
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			if pe, ok := res.Err.(singleflightPanicError); ok {
				panic(pe.val)
			}
			return zero, res.Err
		}
		return res.Val.(T), nil
	}
}

var idPattern = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

func ValidID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 32)
	return err == nil && n > 0 && idPattern.MatchString(id)
}
func validPage(page, limit int) bool {
	return page >= 1 && page <= 100000 && limit >= 1 && limit <= 100
}
func key(kind string, v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("micro_anime:v1:%s:%x", kind, sha256.Sum256(b))
}
const (
	animeMetadataCacheTTL = 6 * time.Hour
	animeStaleCacheTTL    = 24 * time.Hour
)

func (s *AnimeService) setMetadataCache(ctx context.Context, k string, val any) {
	if s.cache == nil {
		return
	}
	if tc, ok := s.cache.(ttlCache); ok {
		tc.SetWithTTL(ctx, k, val, animeMetadataCacheTTL)
		tc.SetWithTTL(ctx, k+":stale", val, animeStaleCacheTTL)
		return
	}
	s.cache.Set(ctx, k, val)
	s.cache.Set(ctx, k+":stale", val)
}

func (s *AnimeService) List(ctx context.Context, q domain.ListQuery) (domain.Page[domain.Anime], error) {
	validSort := q.Sort == "" || q.Sort == "trending" || q.Sort == "recent" || q.Sort == "popularity" || q.Sort == "score"
	if !validPage(q.Page, q.Limit) || len(q.Keyword) > 200 || strings.ContainsAny(q.Keyword, "\x00\r\n") || !validSort {
		return domain.Page[domain.Anime]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	var out domain.Page[domain.Anime]
	k := key("list", q)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return out, nil
	}
	out, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (domain.Page[domain.Anime], error) {
		res, err := s.metadata.List(c, q)
		if err == nil {
			s.setMetadataCache(c, k, res)
			return res, nil
		}
		var stale domain.Page[domain.Anime]
		if s.cache != nil && s.cache.Get(c, k+":stale", &stale) {
			return stale, nil
		}
		return res, err
	})
	return out, err
}

func (s *AnimeService) Detail(ctx context.Context, id string) (*domain.Anime, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	var out domain.Anime
	k := key("detail", id)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return &out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.Anime, error) {
		result, err := s.metadata.Detail(c, id)
		if err == nil && result != nil {
			s.setMetadataCache(c, k, result)
			return result, nil
		}
		var stale domain.Anime
		if s.cache != nil && s.cache.Get(c, k+":stale", &stale) {
			return &stale, nil
		}
		return result, err
	})
}
func (s *AnimeService) allEpisodes(ctx context.Context, id string) ([]domain.Episode, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	var out []domain.Episode
	k := key("episodes", id)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) ([]domain.Episode, error) {
		eps, err := s.episodes.Episodes(c, id)
		if err == nil {
			s.setMetadataCache(c, k, eps)
			return eps, nil
		}
		var stale []domain.Episode
		if s.cache != nil && s.cache.Get(c, k+":stale", &stale) {
			return stale, nil
		}
		return eps, err
	})
}
func (s *AnimeService) Episodes(ctx context.Context, id string, page, limit int, order string) (domain.Page[domain.Episode], error) {
	out := domain.Page[domain.Episode]{Items: []domain.Episode{}, Page: page, Limit: limit}
	if !validPage(page, limit) || (order != "" && order != "asc" && order != "desc") {
		return out, apperror.New(apperror.InvalidParameter, nil)
	}
	all, err := s.allEpisodes(ctx, id)
	if err != nil {
		return out, err
	}
	sorted := make([]domain.Episode, len(all))
	copy(sorted, all)
	if order == "asc" {
		sort.Slice(sorted, func(i, j int) bool {
			return sorted[i].Episode < sorted[j].Episode
		})
	} else {
		sort.Slice(sorted, func(i, j int) bool {
			return sorted[i].Episode > sorted[j].Episode
		})
	}
	start := (page - 1) * limit
	if start >= len(sorted) {
		return out, nil
	}
	end := start + limit
	if end > len(sorted) {
		end = len(sorted)
	}
	out.Items = sorted[start:end]
	out.HasNextPage = end < len(sorted)
	return out, nil
}
func (s *AnimeService) Episode(ctx context.Context, id string, number int) (*domain.Episode, error) {
	if number < 1 {
		return nil, apperror.New(apperror.InvalidParameter, nil)
	}
	all, err := s.allEpisodes(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, ep := range all {
		if ep.Episode == number {
			return &ep, nil
		}
	}
	return nil, apperror.New(apperror.EpisodeNotFound, nil)
}

func (s *AnimeService) Studios(ctx context.Context, q domain.StudioQuery) (domain.Page[domain.Studio], error) {
	if !validPage(q.Page, q.Limit) || len(q.Keyword) > 100 || strings.ContainsAny(q.Keyword, "\x00\r\n") {
		return domain.Page[domain.Studio]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	var out domain.Page[domain.Studio]
	k := key("studios", q)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (domain.Page[domain.Studio], error) {
		res, err := s.metadata.Studios(c, q)
		if err == nil && s.cache != nil {
			s.cache.Set(c, k, res)
		}
		return res, err
	})
}
