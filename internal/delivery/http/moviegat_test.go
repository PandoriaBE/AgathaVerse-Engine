package http

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"micro_anime/internal/delivery/http/handler"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/platform/streamtoken"
	"micro_anime/internal/usecase"
)

type fakeMoviegatCatalog struct{}

func (fakeMoviegatCatalog) List(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	return domain.Page[domain.Moviegat]{
		Items: []domain.Moviegat{{
			MovieID:    "94329",
			Title:      "Serbuan Maut",
			CoverImage: "https://image.tmdb.org/t/p/w500/raid.jpg",
			Banner:     "https://image.tmdb.org/t/p/w1280/raid-bg.jpg",
			Country:    "ID",
			Year:       2012,
		}},
		Page:        q.Page,
		Limit:       q.Limit,
		Total:       1,
		TotalPages:  1,
		HasNextPage: false,
	}, nil
}
func (fakeMoviegatCatalog) Detail(ctx context.Context, id string) (*domain.Moviegat, error) {
	return &domain.Moviegat{
		MovieID:    id,
		MediaType:  "movie",
		IMDBID:     "tt1899353",
		Title:      "Serbuan Maut",
		CoverImage: "https://image.tmdb.org/t/p/w500/raid.jpg",
		Banner:     "https://image.tmdb.org/t/p/w1280/raid-bg.jpg",
		Country:    "ID",
		Countries:  []string{"ID"},
		TrailerURL: "https://www.youtube.com/watch?v=m6Q7GGrTuUM",
	}, nil
}
func (fakeMoviegatCatalog) DetailTV(ctx context.Context, id string) (*domain.Moviegat, error) {
	return &domain.Moviegat{
		MovieID:       id,
		MediaType:     "tv",
		IMDBID:        "tt9999999",
		Title:         "The Remarried Empress",
		CoverImage:    "https://image.tmdb.org/t/p/w500/empress.jpg",
		Banner:        "https://image.tmdb.org/t/p/w1280/empress-bg.jpg",
		Country:       "KR",
		Countries:     []string{"KR"},
		TotalSeasons:  1,
		TotalEpisodes: 10,
	}, nil
}
func (fakeMoviegatCatalog) TVEpisodes(ctx context.Context, seriesID string, season int) ([]domain.MoviegatEpisode, error) {
	return []domain.MoviegatEpisode{{
		MovieID:   seriesID,
		Season:    season,
		Episode:   1,
		Title:     "Episode 1",
		Thumbnail: "https://image.tmdb.org/t/p/w500/ep1.jpg",
	}}, nil
}
func (fakeMoviegatCatalog) Genres(ctx context.Context) ([]string, error) {
	return []string{"Aksi", "Drama"}, nil
}

type fakeMoviegatRepo struct {
	rows       map[string]*domain.MoviegatStreamRecord
	seriesRows map[string]*domain.MoviegatStreamRecord
}

func (f *fakeMoviegatRepo) GetMoviegatStream(ctx context.Context, movieID string) (*domain.MoviegatStreamRecord, error) {
	return f.rows[movieID], nil
}
func (f *fakeMoviegatRepo) HasMoviegatStream(ctx context.Context, movieID string) (bool, error) {
	_, ok := f.rows[movieID]
	return ok, nil
}
func (f *fakeMoviegatRepo) ListMoviegatStreamIDs(ctx context.Context, movieIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	for _, id := range movieIDs {
		if _, ok := f.rows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}
func (f *fakeMoviegatRepo) SaveMoviegatStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if f.rows == nil {
		f.rows = make(map[string]*domain.MoviegatStreamRecord)
	}
	f.rows[rec.MovieID] = rec
	return nil
}
func (f *fakeMoviegatRepo) GetMoviegatSeriesStream(ctx context.Context, seriesID string, season, episode int) (*domain.MoviegatStreamRecord, error) {
	return f.seriesRows[seriesID], nil
}
func (f *fakeMoviegatRepo) HasMoviegatSeriesStream(ctx context.Context, seriesID string) (bool, error) {
	_, ok := f.seriesRows[seriesID]
	return ok, nil
}
func (f *fakeMoviegatRepo) ListMoviegatSeriesStreamIDs(ctx context.Context, seriesIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	for _, id := range seriesIDs {
		if _, ok := f.seriesRows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}
func (f *fakeMoviegatRepo) ListMoviegatSeriesStreamEpisodes(ctx context.Context, seriesID string, season int) (map[int]bool, error) {
	out := make(map[int]bool)
	if r, ok := f.seriesRows[seriesID]; ok && r.Season == season {
		out[r.Episode] = true
	}
	return out, nil
}
func (f *fakeMoviegatRepo) SaveMoviegatSeriesStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if f.seriesRows == nil {
		f.seriesRows = make(map[string]*domain.MoviegatStreamRecord)
	}
	f.seriesRows[rec.MovieID] = rec
	return nil
}

type fakeMoviegatExtSub struct{}

func (fakeMoviegatExtSub) LookupMovieByIMDB(ctx context.Context, imdbID string) []domain.Subtitle {
	return []domain.Subtitle{{Language: "Indonesian", URL: "https://subs.example.com/raid-id.srt"}}
}
func (fakeMoviegatExtSub) LookupSeriesByIMDB(ctx context.Context, imdbID string, season, episode int) []domain.Subtitle {
	return []domain.Subtitle{{Language: "Indonesian", URL: "https://subs.example.com/empress-s1e1-id.srt"}}
}

func TestMoviegatRoutesAndSecurity(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	adminKey := "super-secret-admin-key"
	sealer := streamtoken.New(secret)
	repo := &fakeMoviegatRepo{}
	mgSvc := usecase.NewMoviegatService(fakeMoviegatCatalog{}, repo, nil, fakeMoviegatExtSub{}, sealer, "https://pandoria.web.id", nil)

	h := handler.New(nil, nil, nil, nil, nil, nil)
	h.SetTokenSealer(sealer)
	h.SetMoviegatService(mgSvc)
	defer h.Close()

	r := NewRouter(h, Options{
		Logger:        slog.Default(),
		Metrics:       observability.New(),
		Environment:   "test",
		AuthSecret:    secret,
		AdminAPIKey:   adminKey,
		Timeout:       10 * time.Second,
		BodyLimit:     65536,
		RatePerMinute: 1000,
	})

	post := func(path, body string, headers map[string]string) map[string]any {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s returned HTTP %d: %s", path, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s invalid JSON: %v", path, err)
		}
		return out
	}

	// 1. /indonesia wraps TMDB images into /images/moviegat/:id/cover.jpg (no image.tmdb.org leak)
	res := post("/api/v1/moviegat/indonesia", `{"page":1,"limit":10}`, nil)
	if res["responseCode"] != "00" {
		t.Fatalf("expected 00, got %+v", res)
	}
	rawJSON, _ := json.Marshal(res)
	if strings.Contains(string(rawJSON), "image.tmdb.org") {
		t.Fatalf("TMDB image URL leaked in response: %s", string(rawJSON))
	}
	if !strings.Contains(string(rawJSON), "/images/moviegat/94329/cover.jpg") {
		t.Fatalf("expected wrapped moviegat cover URL, got %s", string(rawJSON))
	}

	// 2. /stream/save without admin auth must fail (AUT)
	unauth := post("/api/v1/moviegat/stream/save", `{"movieId":"94329","streamUrl":"https://cdn.example.com/raid.m3u8"}`, nil)
	if unauth["responseCode"] != "AUT" {
		t.Fatalf("expected AUT without Bearer token, got %+v", unauth)
	}

	// 3. /stream/save with Bearer + X-Admin-Key succeeds
	tok := auth.Sign(secret, "11111111-1111-4111-8111-111111111111", time.Now().Add(time.Hour))
	saved := post("/api/v1/moviegat/stream/save", `{"movieId":"94329","streamUrl":"https://cdn.example.com/raid-1080.m3u8","quality":"1080p"}`, map[string]string{
		"Authorization": "Bearer " + tok,
		"X-Admin-Key":   adminKey,
	})
	if saved["responseCode"] != "00" {
		t.Fatalf("expected 00 on admin stream save, got %+v", saved)
	}

	// 4. /stream now returns opaque /stream/proxy?t=...
	streamRes := post("/api/v1/moviegat/stream", `{"movieId":"94329","quality":"auto"}`, nil)
	if streamRes["responseCode"] != "00" {
		t.Fatalf("expected 00 on stream, got %+v", streamRes)
	}
	streamData := streamRes["responseData"].(map[string]any)
	streamURL := streamData["url"].(string)
	if !strings.Contains(streamURL, "/stream/proxy") || !strings.Contains(streamURL, "?t=") || strings.Contains(streamURL, "cdn.example.com") {
		t.Fatalf("unexpected stream URL: %s", streamURL)
	}
	if streamData["format"] != "hls" && streamData["format"] != "mp4" {
		t.Fatalf("expected format hls or mp4, got %v", streamData["format"])
	}

	// 5. /subtitles returns both Indonesian and English opaque /stream/subtitle?t=...
	subRes := post("/api/v1/moviegat/subtitles", `{"movieId":"94329"}`, nil)
	if subRes["responseCode"] != "00" {
		t.Fatalf("expected 00 on subtitles, got %+v", subRes)
	}
	subItems := subRes["responseData"].([]any)
	if len(subItems) != 2 {
		t.Fatalf("expected 2 subtitles (Indonesian and English), got %+v", subItems)
	}
	sub0 := subItems[0].(map[string]any)
	sub1 := subItems[1].(map[string]any)
	if sub0["language"] != "Indonesian" || !strings.Contains(sub0["url"].(string), "/stream/subtitle?t=") {
		t.Fatalf("unexpected Indonesian subtitle item: %+v", sub0)
	}
	if sub1["language"] != "English" || !strings.Contains(sub1["url"].(string), "/stream/subtitle?t=") {
		t.Fatalf("unexpected English subtitle item: %+v", sub1)
	}

	// 6. K-Drama / TV Series: /kdrama, /episodes (no image.tmdb.org leak), /stream/save + /stream + /subtitles
	kdRes := post("/api/v1/moviegat/kdrama", `{"page":1,"limit":10}`, nil)
	if kdRes["responseCode"] != "00" {
		t.Fatalf("expected 00 on /kdrama, got %+v", kdRes)
	}
	epRes := post("/api/v1/moviegat/episodes", `{"movieId":"279246","season":1}`, nil)
	if epRes["responseCode"] != "00" {
		t.Fatalf("expected 00 on /episodes, got %+v", epRes)
	}
	epJSON, _ := json.Marshal(epRes)
	if strings.Contains(string(epJSON), "image.tmdb.org") || !strings.Contains(string(epJSON), "/images/moviegat-ep/279246/1/1.jpg") {
		t.Fatalf("expected wrapped episode thumbnail without tmdb leak, got %s", string(epJSON))
	}
	savedTV := post("/api/v1/moviegat/stream/save", `{"movieId":"279246","mediaType":"tv","season":1,"episode":1,"streamUrl":"https://cdn.example.com/empress-s1e1.m3u8","quality":"1080p"}`, map[string]string{
		"Authorization": "Bearer " + tok,
		"X-Admin-Key":   adminKey,
	})
	if savedTV["responseCode"] != "00" {
		t.Fatalf("expected 00 on TV stream save, got %+v", savedTV)
	}
	tvStream := post("/api/v1/moviegat/stream", `{"movieId":"279246","mediaType":"tv","season":1,"episode":1}`, nil)
	if tvStream["responseCode"] != "00" {
		t.Fatalf("expected 00 on TV stream, got %+v", tvStream)
	}
	tvSub := post("/api/v1/moviegat/subtitles", `{"movieId":"279246","mediaType":"tv","season":1,"episode":1}`, nil)
	if tvSub["responseCode"] != "00" {
		t.Fatalf("expected 00 on TV subtitles, got %+v", tvSub)
	}
}

func TestStreamProxyByteRangeRewriteAndHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ep1.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:4\n" +
				"#EXTINF:7.007,\n#EXT-X-BYTERANGE:250792@0\n" + "http://" + r.Host + "/index0.ts\n" +
				"#EXTINF:10.218,\n#EXT-X-BYTERANGE:400381156@399284364\n" + "http://" + r.Host + "/index0.ts\n" +
				"#EXT-X-ENDLIST\n"))
		case "/index0.ts":
			// Mimic source A CDN returning non-video content-type for .ts
			w.Header().Set("Content-Type", "text/vnd.trolltech.linguist; charset=utf-8")
			w.Header().Set("Content-Range", "bytes 0-3/100")
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte{0x47, 0x40, 0x00, 0x10})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	secret := "0123456789abcdef0123456789abcdef"
	sealer := streamtoken.New(secret)
	h := handler.New(nil, nil, nil, nil, nil, nil)
	h.SetTokenSealer(sealer)
	h.SetAllowPrivateProxy(true)
	router := NewRouter(h, Options{
		Logger:        slog.Default(),
		Metrics:       observability.New(),
		AuthSecret:    secret,
		Timeout:       5 * time.Second,
		BodyLimit:     1 << 20,
		RatePerMinute: 120,
	})

	tok, err := sealer.Seal(streamtoken.Payload{
		URL: upstream.URL + "/ep1.m3u8",
		Exp: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("seal error: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/stream/proxy?t="+tok, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for m3u8, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "#EXT-X-BYTERANGE:1096792@399284364") {
		t.Fatalf("expected malformed end-offset byterange normalized to 1096792@399284364, got:\n%s", body)
	}
	var segURLs []string
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "/stream/proxy?t=") {
			segURLs = append(segURLs, strings.TrimSpace(line))
		}
	}
	if len(segURLs) != 2 || segURLs[0] != segURLs[1] {
		t.Fatalf("expected identical memoized proxy URLs for same .ts byterange file, got: %+v", segURLs)
	}

	// Fetch the proxied .ts segment with Range header and verify 206, video/mp2t, and exposed CORS headers.
	tsPath := segURLs[0][strings.Index(segURLs[0], "/stream/proxy"):]
	tsReq := httptest.NewRequest(http.MethodGet, tsPath, nil)
	tsReq.Header.Set("Range", "bytes=0-3")
	tsRec := httptest.NewRecorder()
	router.ServeHTTP(tsRec, tsReq)
	if tsRec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 for ranged .ts, got %d", tsRec.Code)
	}
	if ct := tsRec.Header().Get("Content-Type"); ct != "video/mp2t" {
		t.Fatalf("expected Content-Type video/mp2t for .ts, got %q", ct)
	}
	if expHdr := tsRec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(expHdr, "Content-Range") {
		t.Fatalf("expected Access-Control-Expose-Headers to include Content-Range, got %q", expHdr)
	}
}
