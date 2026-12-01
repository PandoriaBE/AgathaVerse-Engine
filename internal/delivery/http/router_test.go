package http

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"io"
	"log/slog"
	"micro_anime/api"
	"micro_anime/internal/delivery/http/handler"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/infrastructure/provider"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/platform/streamtoken"
	"micro_anime/internal/usecase"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type testProvider struct {
	panicNow bool
	code     apperror.Code
}

func (p testProvider) List(context.Context, domain.ListQuery) (domain.Page[domain.Anime], error) {
	if p.panicNow {
		panic("private")
	}
	return domain.Page[domain.Anime]{Items: []domain.Anime{{AnimeID: "20"}}}, nil
}
func (p testProvider) Detail(context.Context, string) (*domain.Anime, error) {
	if p.code != "" {
		return nil, apperror.New(p.code, nil)
	}
	return &domain.Anime{AnimeID: "20"}, nil
}
func (p testProvider) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{Items: []domain.Studio{{ID: 569, Name: "MAPPA"}}}, nil
}
func (p testProvider) Episodes(context.Context, string) ([]domain.Episode, error) {
	return []domain.Episode{}, nil
}

const testSecret = "12345678901234567890123456789012"

func testRouter(p testProvider) *gin.Engine {
	gin.SetMode(gin.TestMode)
	u := provider.Unavailable{}
	repo := repository.New(nil)
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	return NewRouter(h, Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: observability.New(), AuthSecret: testSecret, Timeout: time.Second, BodyLimit: 1024, RatePerMinute: 1000, CORSOrigins: []string{"https://frontend.test"}})
}
func check(t *testing.T, r *gin.Engine, method, path, body, token string, wantStatus int, wantCode string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(w.Body.String())
	}
	if len(out) != 3 || out["responseCode"] != wantCode || w.Code != wantStatus {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	if _, ok := out["responseData"]; !ok {
		t.Fatal("missing data")
	}
}
func TestHTTPContract(t *testing.T) {
	r := testRouter(testProvider{})
	token := auth.Sign(testSecret, "11111111-1111-4111-8111-111111111111", time.Now().Add(time.Hour))
	cases := []struct{ path, body, token, code string }{
		{"search", `{"keyword":"naruto"}`, "", "00"}, {"detail", `{"animeId":"20"}`, "", "00"},
		{"detail", `{}`, "", "MFP"}, {"detail", `{"animeId":"0"}`, "", "AID"}, {"search", `{"keyword":"x","page":-1}`, "", "IVP"},
		{"detail", `{"animeId":"20","extra":true}`, "", "IVP"}, {"detail", `{"animeId":"20"} {}`, "", "IVP"}, {"detail", `[1]`, "", "IVP"},
		{"trending", `{}`, "", "00"}, {"recent", `{}`, "", "00"}, {"episodes", `{"animeId":"20"}`, "", "00"},
		{"episodes", `{"animeId":"20","order":"asc"}`, "", "00"}, {"episodes", `{"animeId":"20","order":"invalid"}`, "", "IVP"},
		{"episode/detail", `{"animeId":"20","episode":1}`, "", "ENF"},
		{"stream", `{"animeId":"20","episode":1}`, "", "AC2"}, {"qualities", `{"animeId":"20","episode":1}`, "", "QNA"}, {"subtitles", `{"animeId":"20","episode":1}`, "", "SNA"},
		{"history", `{}`, "", "AUT"}, {"history", `{}`, token, "DB1"}, {"history", `{"animeId":"20"}`, token, "DB1"},
		{"history/save", `{"animeId":"20","episode":1,"positionSeconds":20,"durationSeconds":10}`, token, "IVP"},
		{"history/save", `{"animeId":"20","episode":1,"positionSeconds":0,"durationSeconds":10}`, token, "DB1"}, {"history/delete", `{"animeId":"20"}`, token, "DB1"},
		{"download", `{"animeId":"20","episode":1}`, token, "FBD"}, {"download/status", `{"jobId":"11111111-1111-4111-8111-111111111111"}`, token, "DB1"},
		{"bookmark/add", `{"animeId":"20"}`, "", "AUT"}, {"bookmark/add", `{"animeId":"20"}`, token, "DB1"},
		{"bookmark/delete", `{"animeId":"20"}`, token, "DB1"}, {"bookmark/list", `{}`, token, "DB1"},
		{"genres", `{}`, "", "00"},
		{"history/bulk-save", `{"items":[{"animeId":"20","episode":1,"positionSeconds":0,"durationSeconds":10}]}`, token, "DB1"},
	}
	for _, tc := range cases {
		check(t, r, "POST", "/api/v1/anime/"+tc.path, tc.body, tc.token, 200, tc.code)
	}
	check(t, r, "POST", "/api/v1/auth/session", `{"displayName":"Guest"}`, "", 200, "DB1")
	check(t, r, "POST", "/api/v1/auth/register", `{"username":"cascer28","email":"user@pandoria.web.id","password":"Password123!"}`, "", 200, "DB1")
	check(t, r, "POST", "/api/v1/auth/register", `{"username":"abc","email":"user@pandoria.web.id","password":"Password123!"}`, "", 200, "IVP")
	check(t, r, "POST", "/api/v1/auth/login", `{"identifier":"cascer28","password":"Password123!"}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/me", `{}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/me", `{}`, token, 200, "DNF")
	check(t, r, "POST", "/api/v1/auth/forgot-password", `{"email":"unknown@pandoria.web.id"}`, "", 200, "00")
	check(t, r, "POST", "/api/v1/auth/reset-password", `{"token":"invalid-token","newPassword":"Password123!"}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/change-password", `{"oldPassword":"old","newPassword":"Password123!"}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/change-password", `{"oldPassword":"old","newPassword":"Password123!"}`, token, 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/preferences", `{"showAdult":true}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/preferences", `{"showAdult":true}`, token, 200, "AUT")
	check(t, r, "POST", "/api/v1/anime/bookmark/status", `{"animeId":"20"}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/anime/bookmark/status", `{"animeId":"20"}`, token, 200, "DB1")
	check(t, r, "POST", "/api/v1/auth/logout", `{}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/auth/logout", `{}`, token, 200, "00")
	check(t, r, "GET", "/api/v1/anime/detail", "", "", 200, "IVP")
	check(t, r, "POST", "/api/v1/anime/detail/", `{"animeId":"20"}`, "", 200, "DNF")
	check(t, r, "POST", "/api/v1/anime/trending", `null`, "", 200, "IVP")
	check(t, r, "POST", "/api/v1/anime/trending", `{"page":null}`, "", 200, "IVP")
	check(t, r, "POST", "/api/v1/anime/detail?animeId=20", `{"animeId":"20"}`, "", 200, "IVP")
	check(t, r, "POST", "/api/v1/anime/detail", `{"animeId":"`+strings.Repeat("x", 1500)+`"}`, "", 200, "IVP")
	for _, code := range []apperror.Code{apperror.DataNotFound, apperror.ExtractorTimeout, apperror.ExtractorUnavailable, apperror.ExtractorInvalidResponse, apperror.ExtractorFailed, apperror.MetadataTimeout} {
		check(t, testRouter(testProvider{code: code}), "POST", "/api/v1/anime/detail", `{"animeId":"20"}`, "", 200, string(code))
	}
	check(t, testRouter(testProvider{panicNow: true}), "POST", "/api/v1/anime/search", `{"keyword":"x"}`, "", 500, "ISE")
}

func TestRegisteredRoutesMatchOpenAPI(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(api.OpenAPI, &spec); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, route := range testRouter(testProvider{}).Routes() {
		if strings.HasPrefix(route.Path, "/api/") {
			if strings.HasPrefix(route.Path, "/api/v1/anime/stream/proxy") || strings.HasPrefix(route.Path, "/api/v1/anime/stream/subtitle") {
				continue
			}
			if route.Method != "POST" || spec.Paths[route.Path]["post"] == nil {
				t.Fatal("undocumented business route", route)
			}
			seen[route.Path] = true
		}
	}
	businessSpecCount := 0
	for path := range spec.Paths {
		if strings.HasPrefix(path, "/api/") {
			businessSpecCount++
		}
	}
	if len(seen) != businessSpecCount {
		t.Fatal("OpenAPI/route count mismatch", len(seen), businessSpecCount)
	}
}

func TestStreamProxy(t *testing.T) {
	// Dummy upstream server simulating HLS playlist and chunk
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10.0,\nchunk1.ts\n#EXT-X-ENDLIST\n"))
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte("binary-ts-data"))
	}))
	defer upstream.Close()

	// Default router blocks SSRF to loopback/private IPs (even inside sealed tokens) and rejects plaintext ?url=
	safeSealer := streamtoken.New("")
	safeRouter := testRouter(testProvider{})
	for _, blocked := range []string{
		"http://127.0.0.1:8080/secret",
		"http://169.254.169.254/latest/meta-data/",
		"http://localhost/admin",
		upstream.URL + "/video.m3u8",
	} {
		tok, _ := safeSealer.Seal(streamtoken.Payload{URL: blocked})
		reqSSRF := httptest.NewRequest("GET", "/stream/proxy?t="+tok, nil)
		wSSRF := httptest.NewRecorder()
		safeRouter.ServeHTTP(wSSRF, reqSSRF)
		if wSSRF.Code != 400 {
			t.Fatalf("expected SSRF block (400) for %s, got %d", blocked, wSSRF.Code)
		}
	}
	reqPlain := httptest.NewRequest("GET", "/stream/proxy?url="+url.QueryEscape(upstream.URL+"/video.m3u8"), nil)
	wPlain := httptest.NewRecorder()
	safeRouter.ServeHTTP(wPlain, reqPlain)
	if wPlain.Code != 400 {
		t.Fatalf("expected 400 for plaintext ?url=, got %d", wPlain.Code)
	}

	// HTML player renders safely using only the opaque token (zero upstream URLs in HTML/JS)
	xssTarget := "https://cdn.example.com/a');alert(1);//.m3u8"
	xssTok, _ := safeSealer.Seal(streamtoken.Payload{URL: xssTarget})
	reqHTML := httptest.NewRequest("GET", "/stream/proxy?t="+xssTok, nil)
	reqHTML.Header.Set("Accept", "text/html")
	wHTML := httptest.NewRecorder()
	safeRouter.ServeHTTP(wHTML, reqHTML)
	if wHTML.Code != 200 || strings.Contains(wHTML.Body.String(), "cdn.example.com") || strings.Contains(wHTML.Body.String(), "alert(1)") {
		t.Fatalf("expected HTML player to hide upstream URL and escape token, got code=%d body=%s", wHTML.Code, wHTML.Body.String())
	}

	// Test router with allowPrivateProxy enabled for local httptest upstream
	gin.SetMode(gin.TestMode)
	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	r := NewRouter(h, Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: observability.New(), AuthSecret: testSecret, Timeout: time.Second, BodyLimit: 1024, RatePerMinute: 1000, CORSOrigins: []string{"https://frontend.test"}})

	// 1. Missing/invalid token param
	reqInvalid := httptest.NewRequest("GET", "/stream/proxy", nil)
	wInvalid := httptest.NewRecorder()
	r.ServeHTTP(wInvalid, reqInvalid)
	if wInvalid.Code != 400 {
		t.Fatalf("expected 400 for empty token, got %d", wInvalid.Code)
	}

	// 2. Valid M3U8 proxy via /stream/proxy?t=
	m3u8Target := upstream.URL + "/video.m3u8"
	m3u8Tok, _ := h.SealStreamToken(streamtoken.Payload{URL: m3u8Target})
	reqM3U8 := httptest.NewRequest("GET", "/stream/proxy?t="+m3u8Tok, nil)
	wM3U8 := httptest.NewRecorder()
	r.ServeHTTP(wM3U8, reqM3U8)
	if wM3U8.Code != 200 {
		t.Fatalf("expected 200 for m3u8 proxy, got %d", wM3U8.Code)
	}
	if wM3U8.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("missing CORS header in proxy response")
	}
	body := wM3U8.Body.String()
	if !strings.Contains(body, "/stream/proxy?t=") || strings.Contains(body, "chunk1.ts") {
		t.Fatalf("expected sealed chunk in m3u8 without raw chunk1.ts leak, got:\n%s", body)
	}

	// 2b. Valid M3U8 proxy via /api/v1/anime/stream/proxy?t=
	reqApiProxy := httptest.NewRequest("GET", "/api/v1/anime/stream/proxy?t="+m3u8Tok, nil)
	wApiProxy := httptest.NewRecorder()
	r.ServeHTTP(wApiProxy, reqApiProxy)
	if wApiProxy.Code != 200 {
		t.Fatalf("expected 200 for api proxy, got %d %s", wApiProxy.Code, wApiProxy.Body.String())
	}
	bodyApi := wApiProxy.Body.String()
	if !strings.Contains(bodyApi, "/api/v1/anime/stream/proxy?t=") {
		t.Fatalf("expected api prefix sealed chunk, got:\n%s", bodyApi)
	}

	// 3. Valid binary chunk proxy
	tsTarget := upstream.URL + "/chunk1.ts"
	tsTok, _ := h.SealStreamToken(streamtoken.Payload{URL: tsTarget})
	reqTS := httptest.NewRequest("GET", "/stream/proxy?t="+tsTok, nil)
	wTS := httptest.NewRecorder()
	r.ServeHTTP(wTS, reqTS)
	if wTS.Code != 200 || wTS.Body.String() != "binary-ts-data" {
		t.Fatalf("expected binary ts data, got: %d %s", wTS.Code, wTS.Body.String())
	}

	// 4. OPTIONS preflight
	reqOptions := httptest.NewRequest("OPTIONS", "/stream/proxy", nil)
	wOptions := httptest.NewRecorder()
	r.ServeHTTP(wOptions, reqOptions)
	if wOptions.Code != 204 || wOptions.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected 204 for OPTIONS preflight, got: %d", wOptions.Code)
	}

	// 5. HEAD probe
	reqHead := httptest.NewRequest("HEAD", "/stream/proxy?t="+tsTok, nil)
	wHead := httptest.NewRecorder()
	r.ServeHTTP(wHead, reqHead)
	if wHead.Code != 200 || wHead.Body.Len() != 0 {
		t.Fatalf("expected 200 and empty body for HEAD, got: %d %d", wHead.Code, wHead.Body.Len())
	}
}

type imageTestProvider struct {
	targetURL string
}

func (p imageTestProvider) List(context.Context, domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{}, nil
}
func (p imageTestProvider) Detail(context.Context, string) (*domain.Anime, error) {
	return &domain.Anime{AnimeID: "20", CoverImage: p.targetURL, Banner: p.targetURL}, nil
}
func (p imageTestProvider) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, nil
}
func (p imageTestProvider) Episodes(context.Context, string) ([]domain.Episode, error) {
	return []domain.Episode{{AnimeID: "20", Episode: 1, Thumbnail: p.targetURL}}, nil
}

func TestImageProxyRoutes(t *testing.T) {
	imgServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("mock-image"))
	}))
	defer imgServer.Close()

	p := imageTestProvider{targetURL: imgServer.URL + "/image.jpg"}
	gin.SetMode(gin.TestMode)
	u := provider.Unavailable{}
	repo := repository.New(nil)
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	r := NewRouter(h, Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: observability.New(), AuthSecret: testSecret, Timeout: time.Second, BodyLimit: 1024, RatePerMinute: 1000, CORSOrigins: []string{"https://frontend.test"}})

	// 1. GET anime cover
	req := httptest.NewRequest("GET", "/images/anime/20/cover.jpg", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "mock-image" {
		t.Fatalf("expected 200 and mock-image, got %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("expected Content-Type image/jpeg, got %s", w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "public") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("expected Cache-Control public and immutable, got %s", w.Header().Get("Cache-Control"))
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("expected CORS header *, got %s", w.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. GET episode thumbnail
	reqEp := httptest.NewRequest("GET", "/images/episodes/20/1.jpg", nil)
	wEp := httptest.NewRecorder()
	r.ServeHTTP(wEp, reqEp)
	if wEp.Code != 200 || wEp.Body.String() != "mock-image" {
		t.Fatalf("expected 200 for episode thumbnail, got %d %q", wEp.Code, wEp.Body.String())
	}

	// 3. HEAD probe
	reqHead := httptest.NewRequest("HEAD", "/images/anime/20/cover.jpg", nil)
	wHead := httptest.NewRecorder()
	r.ServeHTTP(wHead, reqHead)
	if wHead.Code != 200 || wHead.Body.Len() != 0 {
		t.Fatalf("expected 200 and empty body for HEAD, got %d %d", wHead.Code, wHead.Body.Len())
	}

	// 4. Invalid ID
	reqBad := httptest.NewRequest("GET", "/images/anime/bad/cover.jpg", nil)
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	if wBad.Code != 400 {
		t.Fatalf("expected 400 for bad id, got %d", wBad.Code)
	}

	// 5. ETag and 304 Not Modified
	etag := w.Header().Get("ETag")
	if etag != "" {
		req304 := httptest.NewRequest("GET", "/images/anime/20/cover.jpg", nil)
		req304.Header.Set("If-None-Match", etag)
		w304 := httptest.NewRecorder()
		r.ServeHTTP(w304, req304)
		if w304.Code != http.StatusNotModified {
			t.Fatalf("expected 304 Not Modified, got %d", w304.Code)
		}
	}
}

func TestForgotPasswordRateLimitAndTrustedProxies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	r := NewRouter(h, Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:        observability.New(),
		AuthSecret:     testSecret,
		Timeout:        time.Second,
		BodyLimit:      1024,
		RatePerMinute:  1000,
		CORSOrigins:    []string{"https://pandoria.web.id"},
		TrustedProxies: []string{"127.0.0.1"},
	})

	// Forgot password: 3 allowed, 4th blocked with RLM
	body := `{"email":"ratelimit_check@pandoria.web.id"}`
	for i := 0; i < 3; i++ {
		check(t, r, "POST", "/api/v1/auth/forgot-password", body, "", 200, "00")
	}
	check(t, r, "POST", "/api/v1/auth/forgot-password", body, "", 200, "RLM")

	// Login rate limit per normalized identifier (case-insensitive): 5 failed -> 6th LMT
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"identifier":"CaseUser","password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
	req6 := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"identifier":"caseuser","password":"wrong"}`))
	req6.Header.Set("Content-Type", "application/json")
	req6.RemoteAddr = "127.0.0.1:12345"
	req6.Header.Set("X-Forwarded-For", "203.0.113.99")
	w6 := httptest.NewRecorder()
	r.ServeHTTP(w6, req6)
	if !strings.Contains(w6.Body.String(), `"LMT"`) {
		t.Fatalf("expected LMT for 6th attempt on case-insensitive identifier, got %s", w6.Body.String())
	}

	// Novel write endpoints require Bearer auth
	check(t, r, "POST", "/api/v1/novel/chapter/save", `{"novelId":"20","chapterNumber":1,"language":"id","title":"Ch1","paragraphs":["hi"]}`, "", 200, "AUT")
	check(t, r, "POST", "/api/v1/novel/chapter/bulk-save", `{"novelId":"20","language":"id","chapters":[{"chapterNumber":1,"title":"Ch1","paragraphs":["hi"]}]}`, "", 200, "AUT")

	// /metrics allows loopback/private IP and rejects public IP
	reqMetricsLocal := httptest.NewRequest("GET", "/metrics", nil)
	reqMetricsLocal.RemoteAddr = "127.0.0.1:54321"
	wML := httptest.NewRecorder()
	r.ServeHTTP(wML, reqMetricsLocal)
	if wML.Code != 200 {
		t.Fatalf("expected 200 for local /metrics, got %d", wML.Code)
	}
	reqMetricsPublic := httptest.NewRequest("GET", "/metrics", nil)
	reqMetricsPublic.RemoteAddr = "127.0.0.1:54321"
	reqMetricsPublic.Header.Set("X-Forwarded-For", "198.51.100.77")
	wMP := httptest.NewRecorder()
	r.ServeHTTP(wMP, reqMetricsPublic)
	if wMP.Code != 403 {
		t.Fatalf("expected 403 for public /metrics, got %d", wMP.Code)
	}
}

func TestSecurityHardeningAndReadiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	xssServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<script>alert(1)</script>"))
	}))
	defer xssServer.Close()

	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	defer h.Close()

	docsOff := false
	gzipOff := false
	readyErr := io.EOF
	r := NewRouter(h, Options{
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:         observability.New(),
		Environment:     "production",
		AuthSecret:      testSecret,
		AdminAPIKey:     "super-admin-secret-key",
		HTTPGzipEnabled: &gzipOff,
		DocsEnabled:     &docsOff,
		ReadyCheck:      func(context.Context) error { return readyErr },
		Timeout:         time.Second,
		BodyLimit:       4096,
		RatePerMinute:   1000,
		CORSOrigins:     []string{"https://pandoria.web.id"},
		TrustedProxies:  []string{"127.0.0.1"},
	})

	// 1. Reflected XSS on /stream/proxy?raw=true blocked with 415
	xssTok, _ := h.SealStreamToken(streamtoken.Payload{URL: xssServer.URL + "/evil.html"})
	reqXSS := httptest.NewRequest("GET", "/stream/proxy?raw=true&t="+xssTok, nil)
	wXSS := httptest.NewRecorder()
	r.ServeHTTP(wXSS, reqXSS)
	if wXSS.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for HTML on stream proxy raw=true, got %d body=%q", wXSS.Code, wXSS.Body.String())
	}

	// 2. Invalid subtitle lang blocked with 400
	badSubTok, _ := h.SealStreamToken(streamtoken.Payload{URL: xssServer.URL + "/sub.vtt", Lang: "zz"})
	reqSub := httptest.NewRequest("GET", "/stream/subtitle?t="+badSubTok, nil)
	wSub := httptest.NewRecorder()
	r.ServeHTTP(wSub, reqSub)
	if wSub.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid subtitle lang, got %d", wSub.Code)
	}

	// 3. Novel save rejects regular Bearer token without X-Admin-Key (FBD)
	token := auth.Sign(testSecret, "11111111-1111-4111-8111-111111111111", time.Now().Add(time.Hour))
	check(t, r, "POST", "/api/v1/novel/chapter/save", `{"novelId":"20","chapterNumber":1,"language":"id","title":"Ch1","paragraphs":["hi"]}`, token, 200, "FBD")

	// 4. Novel save with valid Bearer + valid X-Admin-Key passes auth/admin middleware (hits DB1 since repo db=nil)
	reqAdmin := httptest.NewRequest("POST", "/api/v1/novel/chapter/save", strings.NewReader(`{"novelId":"20","chapterNumber":1,"language":"id","title":"Ch1","paragraphs":["hi"]}`))
	reqAdmin.Header.Set("Content-Type", "application/json")
	reqAdmin.Header.Set("Authorization", "Bearer "+token)
	reqAdmin.Header.Set("X-Admin-Key", "super-admin-secret-key")
	wAdmin := httptest.NewRecorder()
	r.ServeHTTP(wAdmin, reqAdmin)
	if !strings.Contains(wAdmin.Body.String(), `"DB1"`) {
		t.Fatalf("expected DB1 after passing admin middleware, got %s", wAdmin.Body.String())
	}

	// 5. Production CORS rejects localhost and http://pandoria.web.id
	for _, badOrigin := range []string{"http://localhost:3000", "http://pandoria.web.id"} {
		reqCORS := httptest.NewRequest("POST", "/api/v1/anime/genres", strings.NewReader(`{}`))
		reqCORS.Header.Set("Content-Type", "application/json")
		reqCORS.Header.Set("Origin", badOrigin)
		wCORS := httptest.NewRecorder()
		r.ServeHTTP(wCORS, reqCORS)
		if !strings.Contains(wCORS.Body.String(), `"FBD"`) {
			t.Fatalf("expected FBD for origin %s in prod, got %s", badOrigin, wCORS.Body.String())
		}
	}

	// 6. Docs disabled in production hides /jawaban
	reqDoc := httptest.NewRequest("GET", "/jawaban", nil)
	wDoc := httptest.NewRecorder()
	r.ServeHTTP(wDoc, reqDoc)
	if !strings.Contains(wDoc.Body.String(), `"DNF"`) {
		t.Fatalf("expected DNF when docs disabled, got %d %s", wDoc.Code, wDoc.Body.String())
	}

	// 7. /health/ready returns 503 when ReadyCheck fails and 200 when nil
	reqReady := httptest.NewRequest("GET", "/health/ready", nil)
	wReady := httptest.NewRecorder()
	r.ServeHTTP(wReady, reqReady)
	if wReady.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on failed ready check, got %d", wReady.Code)
	}
	readyErr = nil
	wReady2 := httptest.NewRecorder()
	r.ServeHTTP(wReady2, httptest.NewRequest("GET", "/health/ready", nil))
	if wReady2.Code != http.StatusOK {
		t.Fatalf("expected 200 on healthy ready check, got %d", wReady2.Code)
	}
}

func TestEmailAssetRoutes(t *testing.T) {
	r := testRouter(testProvider{})
	assets := map[string]string{
		"reset-header.jpg": "image/jpeg",
		"reset-footer.jpg": "image/jpeg",
		"icon-sakura.png":  "image/png",
		"icon-clock.png":   "image/png",
		"icon-key.png":     "image/png",
		"icon-shield.png":  "image/png",
	}
	for name, wantCT := range assets {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/images/email/"+name, nil))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != wantCT || w.Body.Len() == 0 {
			t.Fatalf("GET /images/email/%s: code=%d ct=%q len=%d", name, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("expected immutable Cache-Control for %s, got %q", name, w.Header().Get("Cache-Control"))
		}
		wHead := httptest.NewRecorder()
		r.ServeHTTP(wHead, httptest.NewRequest("HEAD", "/images/email/"+name, nil))
		if wHead.Code != http.StatusOK || wHead.Body.Len() != 0 {
			t.Fatalf("HEAD /images/email/%s: code=%d len=%d", name, wHead.Code, wHead.Body.Len())
		}
	}
	for _, bad := range []string{"embed.go", "missing.png", "..%2Fembed.go"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/images/email/"+bad, nil))
		if strings.Contains(w.Body.String(), "package email") {
			t.Fatalf("unexpected source leak for %s: %s", bad, w.Body.String())
		}
		if w.Code != http.StatusNotFound && !strings.Contains(w.Body.String(), `"DNF"`) {
			t.Fatalf("expected 404 or DNF for %s, got %d %s", bad, w.Code, w.Body.String())
		}
	}
}
