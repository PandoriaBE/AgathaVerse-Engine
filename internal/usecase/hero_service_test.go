package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

type stubHeroAnimeMeta struct {
	bySort map[string][]domain.Anime
}

func (s *stubHeroAnimeMeta) List(ctx context.Context, q domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{Items: s.bySort[q.Sort], Page: q.Page, Limit: q.Limit}, nil
}
func (s *stubHeroAnimeMeta) Detail(ctx context.Context, id string) (*domain.Anime, error) {
	return nil, nil
}
func (s *stubHeroAnimeMeta) Studios(ctx context.Context, q domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, nil
}

type stubHeroMoviegatCatalog struct {
	bySort   map[string][]domain.Moviegat
	textless map[string]string
}

func (s *stubHeroMoviegatCatalog) List(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	return domain.Page[domain.Moviegat]{Items: s.bySort[q.Sort], Page: q.Page, Limit: q.Limit}, nil
}
func (s *stubHeroMoviegatCatalog) Detail(ctx context.Context, id string) (*domain.Moviegat, error) {
	return nil, nil
}
func (s *stubHeroMoviegatCatalog) DetailTV(ctx context.Context, id string) (*domain.Moviegat, error) {
	return nil, nil
}
func (s *stubHeroMoviegatCatalog) TVEpisodes(ctx context.Context, seriesID string, season int) ([]domain.MoviegatEpisode, error) {
	return nil, nil
}
func (s *stubHeroMoviegatCatalog) Genres(ctx context.Context) ([]string, error) { return nil, nil }
func (s *stubHeroMoviegatCatalog) TextlessPosterURL(ctx context.Context, mediaType, id string) (string, error) {
	return s.textless[id], nil
}

func TestHeroService_AnimeSelectionConcurrencyCacheAndRefresh(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var totalCalls atomic.Int32

	cutoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cutout/score" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("mode") != "anime" || r.URL.Query().Get("v") != "5" {
			t.Errorf("expected mode=anime&v=5, got %s", r.URL.RawQuery)
		}
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		totalCalls.Add(1)
		time.Sleep(15 * time.Millisecond)

		imgURL := r.URL.Query().Get("url")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(imgURL, "reject-collage"):
			_ = json.NewEncoder(w).Encode(map[string]any{"eligible": false, "score": 0.91, "cutoutUrl": ""})
		case strings.Contains(imgURL, "low-score"):
			_ = json.NewEncoder(w).Encode(map[string]any{"eligible": true, "score": 0.47, "cutoutUrl": "https://cutout/low.webp"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"eligible":      true,
				"score":         0.939,
				"width":         406,
				"height":        490,
				"dominantColor": "#7C5025",
				"cutoutUrl":     "https://cutout/ok/" + imgURL[strings.LastIndex(imgURL, "/")+1:],
			})
		}
	}))
	defer cutoutSrv.Close()

	animeMeta := &stubHeroAnimeMeta{
		bySort: map[string][]domain.Anime{
			"trending": {
				{AnimeID: "1", Title: "Anime 1", CoverImage: "https://cdn/1.jpg", Banner: "https://cdn/b1.jpg"},
				{AnimeID: "2", Title: "Collage", CoverImage: "https://cdn/reject-collage.jpg", Banner: "https://cdn/b2.jpg"},
				{AnimeID: "3", Title: "Low Score", CoverImage: "https://cdn/low-score.jpg", Banner: "https://cdn/b3.jpg"},
				{AnimeID: "4", Title: "Anime 4", CoverImage: "https://cdn/4.jpg", Banner: "https://cdn/b4.jpg"},
			},
			"popularity": {
				{AnimeID: "1", Title: "Anime 1 Dup", CoverImage: "https://cdn/1.jpg", Banner: "https://cdn/b1.jpg"},
				{AnimeID: "5", Title: "Anime 5", CoverImage: "https://cdn/5.jpg", Banner: "https://cdn/b5.jpg"},
				{AnimeID: "6", Title: "Anime 6", CoverImage: "https://cdn/6.jpg", Banner: "https://cdn/b6.jpg"},
			},
			"recent": {
				{AnimeID: "7", Title: "Anime 7", CoverImage: "https://cdn/7.jpg", Banner: "https://cdn/b7.jpg"},
				{AnimeID: "8", Title: "Anime 8", CoverImage: "https://cdn/8.jpg", Banner: "https://cdn/b8.jpg"},
			},
		},
	}

	animeSvc := NewAnimeService(animeMeta, nil, nil)
	client := NewHTTPCutoutClient(cutoutSrv.URL)
	client.SetHTTPClient(cutoutSrv.Client())
	heroSvc := NewHeroService(animeSvc, nil, nil, client, nil)

	fakeNow := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	heroSvc.nowFn = func() time.Time { return fakeNow }

	// 1. Selects exactly 5 items in priority order (1, 4, 5, 6, 7), preserving original cover & banner.
	res, err := heroSvc.Featured(context.Background(), "anime", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Category != "anime" || len(res.Anime) != 5 {
		t.Fatalf("expected 5 anime items, got len=%d: %+v", len(res.Anime), res)
	}
	gotIDs := []string{res.Anime[0].AnimeID, res.Anime[1].AnimeID, res.Anime[2].AnimeID, res.Anime[3].AnimeID, res.Anime[4].AnimeID}
	wantIDs := []string{"1", "4", "5", "6", "7"}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Fatalf("expected order %v, got %v", wantIDs, gotIDs)
		}
	}
	if res.Anime[0].CoverImage != "https://cdn/1.jpg" || res.Anime[0].Banner != "https://cdn/b1.jpg" {
		t.Fatalf("original cover/banner must not be mutated: %+v", res.Anime[0])
	}
	if res.Anime[0].Hero.CutoutWidth != 406 || res.Anime[0].Hero.CutoutHeight != 490 || res.Anime[0].Hero.DominantColor != "#7C5025" || res.Anime[0].Hero.QualityScore != 0.939 {
		t.Fatalf("unexpected hero meta: %+v", res.Anime[0].Hero)
	}
	if maxInFlight.Load() > 4 {
		t.Fatalf("expected max 4 concurrent cutout goroutines, got %d", maxInFlight.Load())
	}

	// 2. Second call within 3h hits L1 cache instantly with 0 new cutout calls.
	callsBefore := totalCalls.Load()
	start := time.Now()
	res2, err := heroSvc.Featured(context.Background(), "anime", 5)
	if err != nil || len(res2.Anime) != 5 {
		t.Fatalf("cache hit failed: %+v err=%v", res2, err)
	}
	if time.Since(start) > 30*time.Millisecond {
		t.Fatalf("expected instant cached response (<30ms), took %v", time.Since(start))
	}
	if totalCalls.Load() != callsBefore {
		t.Fatalf("expected 0 cutout calls on cache hit, got +%d", totalCalls.Load()-callsBefore)
	}

	// 3. Invalid category rejected with IVP.
	if _, err := heroSvc.Featured(context.Background(), "invalid", 5); apperror.Map(err).Code != apperror.InvalidParameter {
		t.Fatalf("expected IVP for invalid category, got %v", err)
	}
}

func TestHeroService_MovieTextlessFallbackAndFailOpen(t *testing.T) {
	var down atomic.Bool

	cutoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Query().Get("mode") != "photo" || r.URL.Query().Get("v") != "5" {
			t.Errorf("expected mode=photo&v=5, got %s", r.URL.RawQuery)
		}
		imgURL := r.URL.Query().Get("url")
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(imgURL, "textless-101") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"eligible":      true,
				"score":         0.82,
				"width":         420,
				"height":        500,
				"dominantColor": "#112233",
				"cutoutUrl":     "https://cutout/textless-101.webp",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"eligible": false, "score": 0.12, "cutoutUrl": ""})
	}))
	defer cutoutSrv.Close()

	mgCat := &stubHeroMoviegatCatalog{
		bySort: map[string][]domain.Moviegat{
			"trending": {
				{MovieID: "101", MediaType: "movie", Title: "Action Movie", CoverImage: "https://tmdb/orig-101.jpg", Banner: "https://tmdb/banner-101.jpg"},
			},
		},
		textless: map[string]string{
			"101": "https://tmdb/textless-101.jpg",
		},
	}
	mgSvc := NewMoviegatService(mgCat, nil, nil, nil, nil, "https://pandoria.web.id", nil)
	client := NewHTTPCutoutClient(cutoutSrv.URL)
	client.SetHTTPClient(cutoutSrv.Client())
	heroSvc := NewHeroService(nil, mgSvc, nil, client, nil)

	// 1. Primary cover rejected -> falls back to TMDB textless poster for cutout ONLY; original CoverImage stays intact!
	res, err := heroSvc.Featured(context.Background(), "movie", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Moviegat) != 1 {
		t.Fatalf("expected 1 movie via textless fallback, got %d", len(res.Moviegat))
	}
	if res.Moviegat[0].CoverImage != "https://tmdb/orig-101.jpg" {
		t.Fatalf("original CoverImage must remain untouched, got %q", res.Moviegat[0].CoverImage)
	}
	if res.Moviegat[0].Hero.CutoutURL != "https://cutout/textless-101.webp" {
		t.Fatalf("expected textless cutoutUrl, got %q", res.Moviegat[0].Hero.CutoutURL)
	}

	// 2. When cutout service is down & cache empty (kdrama), fail-open with empty items (no error).
	down.Store(true)
	kdRes, err := heroSvc.Featured(context.Background(), "kdrama", 5)
	if err != nil {
		t.Fatalf("expected fail-open with nil error when cutout down, got %v", err)
	}
	if kdRes.Category != "kdrama" || len(kdRes.Moviegat) != 0 {
		t.Fatalf("expected empty kdrama items when cutout down, got %+v", kdRes)
	}
	_ = fmt.Sprintf("verified")
}
