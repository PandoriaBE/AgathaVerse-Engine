package middleware

import (
	"github.com/gin-gonic/gin"
	"io"
	"log/slog"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/platform/response"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateLimitAndCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Observe(slog.New(slog.NewTextHandler(io.Discard, nil)), observability.New()), CORS([]string{"https://allowed.test"}), Limits(time.Second, 1024), RateLimit(1))
	r.POST("/api/test", func(c *gin.Context) { response.Success(c, nil) })
	for index := 0; index < 2; index++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/test", strings.NewReader(`{}`)))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		if index == 1 && !strings.Contains(w.Body.String(), `"RLM"`) {
			t.Fatal(w.Body.String())
		}
	}
	req := httptest.NewRequest("OPTIONS", "/api/test", nil)
	req.Header.Set("Origin", "https://allowed.test")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://allowed.test" {
		t.Fatal(w.Code, w.Header())
	}
	req = httptest.NewRequest("OPTIONS", "/api/test", nil)
	req.Header.Set("Origin", "https://anime.pandoria.web.id")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://anime.pandoria.web.id" {
		t.Fatalf("expected anime.pandoria.web.id to be allowed by CORS, got code %d header %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
	req = httptest.NewRequest("OPTIONS", "/api/test", nil)
	req.Header.Set("Origin", "http://localhost:3001")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3001" {
		t.Fatalf("expected http://localhost:3001 to be allowed by CORS, got code %d header %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
	req = httptest.NewRequest("POST", "/api/test", nil)
	req.Header.Set("Origin", "https://blocked.test")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"FBD"`) {
		t.Fatal(w.Body.String())
	}
}

func TestAuthenticate_SanitizeBearerQuotes(t *testing.T) {
	secret := "12345678901234567890123456789012"
	token := auth.Sign(secret, "11111111-1111-4111-8111-111111111111", time.Now().Add(time.Hour))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Authenticate(secret))
	r.POST("/api/secure", func(c *gin.Context) {
		c.JSON(200, gin.H{"userId": c.GetString("userId")})
	})

	// Test 1: Quoted token 'Bearer "token"'
	req1 := httptest.NewRequest("POST", "/api/secure", nil)
	req1.Header.Set("Authorization", `Bearer "`+token+`"`)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != 200 || !strings.Contains(w1.Body.String(), "11111111-1111-4111-8111-111111111111") {
		t.Fatalf("expected success with quoted token, got: %d %s", w1.Code, w1.Body.String())
	}

	// Test 2: Whitespace padded token 'Bearer   token  '
	req2 := httptest.NewRequest("POST", "/api/secure", nil)
	req2.Header.Set("Authorization", "Bearer   "+token+"  ")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), "11111111-1111-4111-8111-111111111111") {
		t.Fatalf("expected success with whitespace token, got: %d %s", w2.Code, w2.Body.String())
	}
}

func TestSecurityHeadersWithEnv(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeadersWithEnv(true))
	r.POST("/api/v1/test", func(c *gin.Context) { c.Status(200) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/test", nil))
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header in production")
	}
	if w.Header().Get("Permissions-Policy") == "" {
		t.Fatal("expected Permissions-Policy header")
	}
	if w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatalf("expected X-Robots-Tag noindex, nofollow, got %q", w.Header().Get("X-Robots-Tag"))
	}
}

func TestProductionMediaAntiHotlink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORSWithEnv([]string{"https://pandoria.web.id"}, true))
	r.GET("/stream/proxy", func(c *gin.Context) { c.Status(200) })
	r.GET("/images/anime/1/cover.jpg", func(c *gin.Context) { c.Status(200) })
	r.GET("/images/email/logo.png", func(c *gin.Context) { c.Status(200) })

	// 1. Foreign Origin on /stream/proxy -> 403
	reqBadOrigin := httptest.NewRequest("GET", "/stream/proxy", nil)
	reqBadOrigin.Header.Set("Origin", "https://evil.example")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, reqBadOrigin)
	if w1.Code != 403 {
		t.Fatalf("expected 403 for foreign origin on /stream/proxy, got %d", w1.Code)
	}

	// 2. Foreign Referer on /images/anime/1/cover.jpg -> 403
	reqBadRef := httptest.NewRequest("GET", "/images/anime/1/cover.jpg", nil)
	reqBadRef.Header.Set("Referer", "https://scraper.example/page")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, reqBadRef)
	if w2.Code != 403 {
		t.Fatalf("expected 403 for foreign referer on /images/anime, got %d", w2.Code)
	}

	// 3. Allowed Origin https://pandoria.web.id -> 200 with echoed Origin (not *)
	reqGood := httptest.NewRequest("GET", "/stream/proxy", nil)
	reqGood.Header.Set("Origin", "https://pandoria.web.id")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, reqGood)
	if w3.Code != 200 || w3.Header().Get("Access-Control-Allow-Origin") != "https://pandoria.web.id" {
		t.Fatalf("expected 200 and echoed origin, got %d %q", w3.Code, w3.Header().Get("Access-Control-Allow-Origin"))
	}

	// 4. Email assets stay public (*)
	reqEmail := httptest.NewRequest("GET", "/images/email/logo.png", nil)
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, reqEmail)
	if w4.Code != 200 || w4.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected email image to keep *, got %d %q", w4.Code, w4.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestEndpointRateLimitAndConcurrencyLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Observe(slog.New(slog.NewTextHandler(io.Discard, nil)), observability.New()))
	r.POST("/api/heavy", EndpointRateLimit(1), func(c *gin.Context) { response.Success(c, nil) })

	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest("POST", "/api/heavy", nil))
	if w1.Code != 200 || !strings.Contains(w1.Body.String(), `"00"`) {
		t.Fatalf("expected first request to succeed, got %d %s", w1.Code, w1.Body.String())
	}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest("POST", "/api/heavy", nil))
	if !strings.Contains(w2.Body.String(), `"RLM"`) {
		t.Fatalf("expected second request to be rate limited (RLM), got %s", w2.Body.String())
	}

	// Concurrency limit: max 1 per IP
	started := make(chan struct{})
	release := make(chan struct{})
	rc := gin.New()
	rc.GET("/proxy", ConcurrencyLimit(1, 2), func(c *gin.Context) {
		close(started)
		<-release
		c.Status(200)
	})
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		rc.ServeHTTP(w, httptest.NewRequest("GET", "/proxy", nil))
		done <- w.Code
	}()
	<-started
	wBusy := httptest.NewRecorder()
	rc.ServeHTTP(wBusy, httptest.NewRequest("GET", "/proxy", nil))
	if wBusy.Code != 429 {
		t.Fatalf("expected 429 when concurrency slot is full, got %d", wBusy.Code)
	}
	close(release)
	if code := <-done; code != 200 {
		t.Fatalf("expected first concurrent request to finish with 200, got %d", code)
	}
}

func TestRateLimit_SkipsLegacyStreamProxyAndSetsRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Observe(slog.New(slog.NewTextHandler(io.Discard, nil)), observability.New()), RateLimit(1))
	r.POST("/api/v1/test", func(c *gin.Context) { response.Success(c, nil) })
	r.GET("/api/v1/anime/stream/proxy", func(c *gin.Context) { c.Status(200) })
	r.GET("/api/v1/anime/stream/subtitle", func(c *gin.Context) { c.Status(200) })

	// Exhaust global /api/ limit on /api/v1/test -> second call gets RLM + Retry-After header.
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest("POST", "/api/v1/test", nil))
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest("POST", "/api/v1/test", nil))
	if !strings.Contains(w2.Body.String(), `"RLM"`) {
		t.Fatalf("expected RLM on second /api/v1/test call, got %s", w2.Body.String())
	}
	if w2.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on rate-limited response")
	}

	// Legacy /api/v1/anime/stream/proxy & /subtitle must bypass global 1/min API limiter.
	for _, p := range []string{"/api/v1/anime/stream/proxy", "/api/v1/anime/stream/subtitle"} {
		for i := 0; i < 3; i++ {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
			if w.Code != 200 {
				t.Fatalf("expected %s to bypass global API rate limiter, got %d", p, w.Code)
			}
		}
	}
}

func TestRefundWindowRateLimit(t *testing.T) {
	key := "test:refund:ip:127.0.0.1"
	ResetLoginAttempts(key)
	defer ResetLoginAttempts(key)

	if !CheckAndRecordWindowRateLimit(key, 1, time.Minute) {
		t.Fatal("first attempt should be allowed")
	}
	if CheckAndRecordWindowRateLimit(key, 1, time.Minute) {
		t.Fatal("second attempt before refund should be blocked")
	}
	RefundWindowRateLimit(key)
	if !CheckAndRecordWindowRateLimit(key, 1, time.Minute) {
		t.Fatal("attempt after refund should be allowed")
	}
}
