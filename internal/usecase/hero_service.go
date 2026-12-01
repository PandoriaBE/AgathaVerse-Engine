package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

const (
	defaultCutoutServiceURL = "http://172.24.0.1:8791"
	heroMaxCandidates       = 30
	heroMaxCutoutWorkers    = 4
	heroMinQualityScore     = 0.48
	heroCacheFreshTTL       = 3 * time.Hour
	heroCacheStaleTTL       = 6 * time.Hour
)

// CutoutScorer evaluates whether a cover/poster URL produces a clean 3D cutout.
type CutoutScorer interface {
	Score(ctx context.Context, imageURL, mode string) (*domain.HeroMeta, error)
}

type HTTPCutoutClient struct {
	baseURL string
	client  *http.Client
}

func NewHTTPCutoutClient(baseURL string) *HTTPCutoutClient {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultCutoutServiceURL
	}
	return &HTTPCutoutClient{
		baseURL: base,
		client: &http.Client{
			Timeout: 12 * time.Second,
		},
	}
}

func (c *HTTPCutoutClient) SetHTTPClient(client *http.Client) {
	if client != nil {
		c.client = client
	}
}

func (c *HTTPCutoutClient) Score(ctx context.Context, imageURL, mode string) (*domain.HeroMeta, error) {
	img := strings.TrimSpace(imageURL)
	if img == "" {
		return nil, errors.New("empty cover image url")
	}
	u := fmt.Sprintf("%s/cutout/score?url=%s&mode=%s&v=5",
		c.baseURL,
		url.QueryEscape(img),
		url.QueryEscape(mode),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("cutout service status %d", resp.StatusCode)
	}
	var body struct {
		Eligible      bool    `json:"eligible"`
		Score         float64 `json:"score"`
		Width         int     `json:"width"`
		Height        int     `json:"height"`
		DominantColor string  `json:"dominantColor"`
		CutoutURL     string  `json:"cutoutUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&body); err != nil {
		return nil, err
	}
	cutoutURL := strings.TrimSpace(body.CutoutURL)
	if !body.Eligible || body.Score < heroMinQualityScore || cutoutURL == "" {
		return nil, nil
	}
	return &domain.HeroMeta{
		CutoutURL:     cutoutURL,
		CutoutWidth:   body.Width,
		CutoutHeight:  body.Height,
		DominantColor: strings.TrimSpace(body.DominantColor),
		QualityScore:  body.Score,
	}, nil
}

type heroCacheEntry struct {
	result      domain.HeroFeaturedResult
	targetLimit int
	freshUntil  time.Time
	staleUntil  time.Time
}

type HeroService struct {
	anime      *AnimeService
	moviegat   *MoviegatService
	novel      *NovelService
	scorer     CutoutScorer
	cache      domain.Cache
	group      singleflight.Group
	mu         sync.RWMutex
	memCache   map[string]heroCacheEntry
	refreshing map[string]bool
	nowFn      func() time.Time
}

func NewHeroService(
	anime *AnimeService,
	moviegat *MoviegatService,
	novel *NovelService,
	scorer CutoutScorer,
	cache domain.Cache,
) *HeroService {
	return &HeroService{
		anime:      anime,
		moviegat:   moviegat,
		novel:      novel,
		scorer:     scorer,
		cache:      cache,
		memCache:   make(map[string]heroCacheEntry),
		refreshing: make(map[string]bool),
		nowFn:      time.Now,
	}
}

func validHeroCategory(cat string) bool {
	switch cat {
	case "anime", "movie", "kdrama", "novel":
		return true
	default:
		return false
	}
}

func heroCacheKey(category string) string {
	return fmt.Sprintf("micro_anime:v1:hero_featured:%s", category)
}

func sliceHeroResult(res domain.HeroFeaturedResult, limit int) domain.HeroFeaturedResult {
	out := domain.HeroFeaturedResult{Category: res.Category}
	if limit <= 0 {
		limit = 5
	}
	switch res.Category {
	case "anime":
		n := len(res.Anime)
		if n > limit {
			n = limit
		}
		out.Anime = append([]domain.HeroAnimeItem(nil), res.Anime[:n]...)
	case "movie", "kdrama":
		n := len(res.Moviegat)
		if n > limit {
			n = limit
		}
		out.Moviegat = append([]domain.HeroMoviegatItem(nil), res.Moviegat[:n]...)
	case "novel":
		n := len(res.Novel)
		if n > limit {
			n = limit
		}
		out.Novel = append([]domain.HeroNovelItem(nil), res.Novel[:n]...)
	}
	return out
}

func (s *HeroService) Featured(ctx context.Context, category string, limit int) (domain.HeroFeaturedResult, error) {
	cat := strings.ToLower(strings.TrimSpace(category))
	if !validHeroCategory(cat) {
		return domain.HeroFeaturedResult{}, apperror.New(apperror.InvalidParameter, nil)
	}
	if limit == 0 {
		limit = 5
	}
	if limit < 1 || limit > 20 {
		return domain.HeroFeaturedResult{}, apperror.New(apperror.InvalidParameter, nil)
	}

	now := s.nowFn()
	// 1. Check L1 in-memory cache first (< 1ms) with stale-while-revalidate background refresh.
	s.mu.RLock()
	entry, hasMem := s.memCache[cat]
	s.mu.RUnlock()
	if hasMem && entry.targetLimit >= limit && entry.result.Len() > 0 {
		if now.Before(entry.freshUntil) {
			return sliceHeroResult(entry.result, limit), nil
		}
		if now.Before(entry.staleUntil) {
			s.triggerBackgroundRefresh(cat, entry.targetLimit)
			return sliceHeroResult(entry.result, limit), nil
		}
	}

	// 2. Check L2 tiered Redis cache (< 5ms on cold start / container restart).
	cacheKey := heroCacheKey(cat)
	if s.cache != nil {
		var cached domain.HeroFeaturedResult
		if s.cache.Get(ctx, cacheKey, &cached) && cached.Category == cat && cached.Len() > 0 && (cached.Len() >= limit || limit <= 5) {
			s.storeMemCache(cat, cached, maxInt(limit, cached.Len()))
			return sliceHeroResult(cached, limit), nil
		}
	}

	// 3. Cold miss: compute once via singleflight (fail-open to empty items if cutout service is down).
	targetLimit := maxInt(limit, 5)
	res, _ := doSingleflight(ctx, &s.group, fmt.Sprintf("%s:%d", cat, targetLimit), func(c context.Context) (domain.HeroFeaturedResult, error) {
		computeCtx, cancel := context.WithTimeout(context.WithoutCancel(c), 40*time.Second)
		defer cancel()
		built := s.computeFeatured(computeCtx, cat, targetLimit)
		if built.Len() > 0 {
			s.saveCaches(computeCtx, cat, built, targetLimit)
		}
		return built, nil
	})
	if res.Category == "" {
		res.Category = cat
	}
	return sliceHeroResult(res, limit), nil
}

func (s *HeroService) storeMemCache(cat string, res domain.HeroFeaturedResult, targetLimit int) {
	now := s.nowFn()
	s.mu.Lock()
	s.memCache[cat] = heroCacheEntry{
		result:      res,
		targetLimit: targetLimit,
		freshUntil:  now.Add(heroCacheFreshTTL),
		staleUntil:  now.Add(heroCacheStaleTTL),
	}
	s.mu.Unlock()
}

func (s *HeroService) saveCaches(ctx context.Context, cat string, res domain.HeroFeaturedResult, targetLimit int) {
	s.storeMemCache(cat, res, targetLimit)
	if s.cache != nil {
		k := heroCacheKey(cat)
		if tc, ok := s.cache.(ttlCache); ok {
			tc.SetWithTTL(ctx, k, res, heroCacheFreshTTL)
		} else {
			s.cache.Set(ctx, k, res)
		}
	}
}

func (s *HeroService) triggerBackgroundRefresh(cat string, targetLimit int) {
	s.mu.Lock()
	if s.refreshing[cat] {
		s.mu.Unlock()
		return
	}
	s.refreshing[cat] = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.refreshing, cat)
			s.mu.Unlock()
		}()
		bgCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		built := s.computeFeatured(bgCtx, cat, targetLimit)
		if built.Len() > 0 {
			s.saveCaches(bgCtx, cat, built, targetLimit)
		}
	}()
}

func (s *HeroService) computeFeatured(ctx context.Context, cat string, targetLimit int) domain.HeroFeaturedResult {
	out := domain.HeroFeaturedResult{Category: cat}
	if s.scorer == nil {
		return out
	}

	switch cat {
	case "anime":
		candidates := s.collectAnimeCandidates(ctx)
		out.Anime = selectHeroCandidates(ctx, candidates, targetLimit, func(c context.Context, item domain.Anime) (*domain.HeroMeta, error) {
			return s.scorer.Score(c, item.CoverImage, "anime")
		}, func(item domain.Anime, meta domain.HeroMeta) domain.HeroAnimeItem {
			return domain.HeroAnimeItem{Anime: item, Hero: meta}
		})
	case "novel":
		candidates := s.collectNovelCandidates(ctx)
		out.Novel = selectHeroCandidates(ctx, candidates, targetLimit, func(c context.Context, item domain.Novel) (*domain.HeroMeta, error) {
			return s.scorer.Score(c, item.CoverImage, "anime")
		}, func(item domain.Novel, meta domain.HeroMeta) domain.HeroNovelItem {
			return domain.HeroNovelItem{Novel: item, Hero: meta}
		})
	case "movie", "kdrama":
		mediaType := "movie"
		region := ""
		if cat == "kdrama" {
			mediaType = "tv"
			region = "kdrama"
		}
		candidates := s.collectMoviegatCandidates(ctx, mediaType, region)
		out.Moviegat = selectHeroCandidates(ctx, candidates, targetLimit, func(c context.Context, item domain.Moviegat) (*domain.HeroMeta, error) {
			meta, err := s.scorer.Score(c, item.CoverImage, "photo")
			if err == nil && meta != nil {
				return meta, nil
			}
			// Optional TMDB textless poster fallback as cutout input ONLY; item.CoverImage remains untouched.
			if s.moviegat != nil {
				mt := item.MediaType
				if mt == "" {
					mt = mediaType
				}
				if textlessURL, tErr := s.moviegat.TextlessPosterURL(c, mt, item.MovieID); tErr == nil && textlessURL != "" && textlessURL != item.CoverImage {
					return s.scorer.Score(c, textlessURL, "photo")
				}
			}
			return nil, err
		}, func(item domain.Moviegat, meta domain.HeroMeta) domain.HeroMoviegatItem {
			return domain.HeroMoviegatItem{Moviegat: item, Hero: meta}
		})
	}
	return out
}

func (s *HeroService) collectAnimeCandidates(ctx context.Context) []domain.Anime {
	if s.anime == nil {
		return nil
	}
	var out []domain.Anime
	seen := make(map[string]struct{}, heroMaxCandidates)
	for _, sortKey := range []string{"trending", "popularity", "recent"} {
		if len(out) >= heroMaxCandidates {
			break
		}
		page, err := s.anime.List(ctx, domain.ListQuery{Page: 1, Limit: 15, Sort: sortKey})
		if err != nil {
			continue
		}
		for _, item := range page.Items {
			if len(out) >= heroMaxCandidates {
				break
			}
			if item.AnimeID == "" || strings.TrimSpace(item.CoverImage) == "" {
				continue
			}
			if _, ok := seen[item.AnimeID]; ok {
				continue
			}
			seen[item.AnimeID] = struct{}{}
			out = append(out, item)
		}
	}
	return out
}

func (s *HeroService) collectNovelCandidates(ctx context.Context) []domain.Novel {
	if s.novel == nil {
		return nil
	}
	var out []domain.Novel
	seen := make(map[string]struct{}, heroMaxCandidates)
	for _, sortKey := range []string{"trending", "popularity", "recent"} {
		for pageNum := 1; pageNum <= 3 && len(out) < heroMaxCandidates; pageNum++ {
			page, err := s.novel.List(ctx, domain.NovelQuery{Page: pageNum, Limit: 20, Sort: sortKey})
			if err != nil {
				break
			}
			for _, item := range page.Items {
				if len(out) >= heroMaxCandidates {
					break
				}
				cover := strings.TrimSpace(item.CoverImage)
				if item.NovelID == "" || cover == "" {
					continue
				}
				// Skip curated Unsplash placeholder covers that the cutout service allowlist rejects.
				if strings.Contains(strings.ToLower(cover), "unsplash.com") {
					continue
				}
				if _, ok := seen[item.NovelID]; ok {
					continue
				}
				seen[item.NovelID] = struct{}{}
				out = append(out, item)
			}
			if !page.HasNextPage {
				break
			}
		}
	}
	return out
}

func (s *HeroService) collectMoviegatCandidates(ctx context.Context, mediaType, region string) []domain.Moviegat {
	if s.moviegat == nil {
		return nil
	}
	var out []domain.Moviegat
	seen := make(map[string]struct{}, heroMaxCandidates)
	for _, sortKey := range []string{"trending", "popularity", "recent"} {
		if len(out) >= heroMaxCandidates {
			break
		}
		page, err := s.moviegat.List(ctx, domain.MoviegatQuery{
			Page:      1,
			Limit:     15,
			MediaType: mediaType,
			Region:    region,
			Sort:      sortKey,
		})
		if err != nil {
			continue
		}
		for _, item := range page.Items {
			if len(out) >= heroMaxCandidates {
				break
			}
			if item.MovieID == "" || strings.TrimSpace(item.CoverImage) == "" {
				continue
			}
			if _, ok := seen[item.MovieID]; ok {
				continue
			}
			seen[item.MovieID] = struct{}{}
			out = append(out, item)
		}
	}
	return out
}

// selectHeroCandidates evaluates candidates in priority-preserving parallel waves (max 4 goroutines),
// stopping immediately once targetLimit eligible 3D cutouts are selected.
func selectHeroCandidates[T any, R any](
	ctx context.Context,
	candidates []T,
	targetLimit int,
	scoreFn func(context.Context, T) (*domain.HeroMeta, error),
	wrapFn func(T, domain.HeroMeta) R,
) []R {
	if len(candidates) == 0 || targetLimit <= 0 {
		return nil
	}
	selected := make([]R, 0, targetLimit)
	for start := 0; start < len(candidates) && len(selected) < targetLimit; start += heroMaxCutoutWorkers {
		if ctx.Err() != nil {
			break
		}
		end := start + heroMaxCutoutWorkers
		if end > len(candidates) {
			end = len(candidates)
		}
		wave := candidates[start:end]
		metas := make([]*domain.HeroMeta, len(wave))
		var wg sync.WaitGroup
		for i, cand := range wave {
			wg.Add(1)
			go func(idx int, item T) {
				defer wg.Done()
				meta, err := scoreFn(ctx, item)
				if err == nil && meta != nil && meta.QualityScore >= heroMinQualityScore && meta.CutoutURL != "" {
					metas[idx] = meta
				}
			}(i, cand)
		}
		wg.Wait()

		for i, meta := range metas {
			if meta == nil {
				continue
			}
			selected = append(selected, wrapFn(wave[i], *meta))
			if len(selected) >= targetLimit {
				break
			}
		}
	}
	return selected
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
