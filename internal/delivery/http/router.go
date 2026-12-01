package http

import (
	"context"
	"github.com/gin-gonic/gin"
	"io/fs"
	"log/slog"
	"micro_anime/api"
	"micro_anime/api/email"
	"micro_anime/internal/delivery/http/handler"
	"micro_anime/internal/delivery/http/middleware"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/platform/response"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func serveEmailAsset(c *gin.Context) {
	name := c.Param("asset")
	var contentType string
	switch {
	case strings.HasSuffix(name, ".jpg"):
		contentType = "image/jpeg"
	case strings.HasSuffix(name, ".png"):
		contentType = "image/png"
	default:
		c.Status(http.StatusNotFound)
		return
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := fs.ReadFile(email.Assets, name)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("X-Content-Type-Options", "nosniff")
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	c.Data(http.StatusOK, contentType, data)
}

func isInternalClient(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

type Options struct {
	Logger          *slog.Logger
	Metrics         *observability.Metrics
	Environment     string
	AuthSecret      string
	AdminAPIKey     string
	HTTPGzipEnabled *bool
	DocsEnabled     *bool
	ReadyCheck      func(context.Context) error
	Timeout         time.Duration
	BodyLimit       int64
	RatePerMinute   int
	CORSOrigins       []string
	TrustedProxies    []string
	CloudflareEnabled bool
	UserAnalytics     *observability.UserAnalytics
	DailyAnalytics    *observability.DailyAnalytics
}

func NewRouter(h *handler.Handler, o Options) *gin.Engine {
	r := gin.New()
	r.RedirectTrailingSlash = false
	r.RedirectFixedPath = false
	if len(o.TrustedProxies) > 0 {
		_ = r.SetTrustedProxies(o.TrustedProxies)
	} else {
		_ = r.SetTrustedProxies(nil)
	}
	if o.CloudflareEnabled {
		r.TrustedPlatform = gin.PlatformCloudflare
	}
	isProd := strings.EqualFold(o.Environment, "production")
	gzipEnabled := !isProd
	if o.HTTPGzipEnabled != nil {
		gzipEnabled = *o.HTTPGzipEnabled
	}
	docsEnabled := !isProd
	if o.DocsEnabled != nil {
		docsEnabled = *o.DocsEnabled
	}
	r.Use(middleware.Observe(o.Logger, o.Metrics), middleware.SecurityHeadersWithEnv(isProd), middleware.CORSWithEnv(o.CORSOrigins, isProd))
	if o.UserAnalytics != nil {
		r.Use(middleware.TrackUserAnalytics(o.UserAnalytics, o.AuthSecret))
	}
	if o.DailyAnalytics != nil {
		r.Use(middleware.TrackDailyAnalytics(o.DailyAnalytics))
	}
	if gzipEnabled {
		r.Use(middleware.Gzip())
	}
	r.Use(middleware.Limits(o.Timeout, o.BodyLimit), middleware.RateLimit(o.RatePerMinute))
	r.GET("/health/live", func(c *gin.Context) { c.JSON(200, gin.H{"service": "micro_anime", "status": "alive"}) })
	r.GET("/health/ready", func(c *gin.Context) {
		if o.ReadyCheck != nil {
			checkCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := o.ReadyCheck(checkCtx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"service": "micro_anime", "status": "not_ready"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"service": "micro_anime", "status": "ready"})
	})
	r.GET("/metrics", func(c *gin.Context) {
		if !isInternalClient(c.ClientIP()) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		o.Metrics.ServeHTTP(c.Writer, c.Request)
	})
	if docsEnabled {
		r.GET("/openapi.yaml", func(c *gin.Context) { c.Data(200, "application/yaml", api.OpenAPI) })
		r.GET("/swagger", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", api.Swagger) })
		r.GET("/jawaban.html", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", api.JawabanHTML) })
		r.GET("/jawaban", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", api.JawabanHTML) })
		r.GET("/jawaban-stats", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", api.StatsHTML) })
		r.GET("/stats", func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", api.StatsHTML) })
	}
	mediaLimit := middleware.MediaRateLimit(1200)
	subLimit := middleware.MediaRateLimit(60)
	proxyConc := middleware.ConcurrencyLimit(8, 100)
	heavyRate := 25
	searchRate := 40
	if o.RatePerMinute > 300 {
		heavyRate = o.RatePerMinute
		searchRate = o.RatePerMinute
	}
	heavyLimit := middleware.EndpointRateLimit(heavyRate)
	searchLimit := middleware.EndpointRateLimit(searchRate)
	r.GET("/stream/proxy", mediaLimit, proxyConc, h.StreamProxy)
	r.HEAD("/stream/proxy", mediaLimit, proxyConc, h.StreamProxy)
	r.OPTIONS("/stream/proxy", func(c *gin.Context) { c.AbortWithStatus(204) })
	r.GET("/stream/proxy/:filename", mediaLimit, proxyConc, h.StreamProxy)
	r.HEAD("/stream/proxy/:filename", mediaLimit, proxyConc, h.StreamProxy)
	r.OPTIONS("/stream/proxy/:filename", func(c *gin.Context) { c.AbortWithStatus(204) })
	r.GET("/stream/subtitle", subLimit, h.StreamSubtitle)
	r.HEAD("/stream/subtitle", subLimit, h.StreamSubtitle)
	r.OPTIONS("/stream/subtitle", func(c *gin.Context) { c.AbortWithStatus(204) })
	r.GET("/stream/subtitle/:filename", subLimit, h.StreamSubtitle)
	r.HEAD("/stream/subtitle/:filename", subLimit, h.StreamSubtitle)
	r.OPTIONS("/stream/subtitle/:filename", func(c *gin.Context) { c.AbortWithStatus(204) })
	img := r.Group("/images", mediaLimit)
	{
		img.GET("/email/:asset", serveEmailAsset)
		img.HEAD("/email/:asset", serveEmailAsset)
		img.GET("/anime/:id/:asset", h.AnimeImageProxy)
		img.HEAD("/anime/:id/:asset", h.AnimeImageProxy)
		img.GET("/novel/:id/:asset", h.NovelImageProxy)
		img.HEAD("/novel/:id/:asset", h.NovelImageProxy)
		img.GET("/movie/:id/:asset", h.MovieImageProxy)
		img.HEAD("/movie/:id/:asset", h.MovieImageProxy)
		img.GET("/moviegat/:id/:asset", h.MoviegatImageProxy)
		img.HEAD("/moviegat/:id/:asset", h.MoviegatImageProxy)
		img.GET("/moviegat-ep/:id/:season/:ep", h.MoviegatEpisodeImageProxy)
		img.HEAD("/moviegat-ep/:id/:season/:ep", h.MoviegatEpisodeImageProxy)
		img.GET("/media/:id/:asset", h.MediaImageProxy)
		img.HEAD("/media/:id/:asset", h.MediaImageProxy)
		img.GET("/episodes/:id/:ep", h.EpisodeImageProxy)
		img.HEAD("/episodes/:id/:ep", h.EpisodeImageProxy)
	}
	a := r.Group("/api/v1/anime")
	a.GET("/stream/proxy", mediaLimit, proxyConc, h.StreamProxy)
	a.HEAD("/stream/proxy", mediaLimit, proxyConc, h.StreamProxy)
	a.OPTIONS("/stream/proxy", func(c *gin.Context) { c.AbortWithStatus(204) })
	a.GET("/stream/proxy/:filename", mediaLimit, proxyConc, h.StreamProxy)
	a.HEAD("/stream/proxy/:filename", mediaLimit, proxyConc, h.StreamProxy)
	a.OPTIONS("/stream/proxy/:filename", func(c *gin.Context) { c.AbortWithStatus(204) })
	a.GET("/stream/subtitle", subLimit, h.StreamSubtitle)
	a.HEAD("/stream/subtitle", subLimit, h.StreamSubtitle)
	a.OPTIONS("/stream/subtitle", func(c *gin.Context) { c.AbortWithStatus(204) })
	a.GET("/stream/subtitle/:filename", subLimit, h.StreamSubtitle)
	a.HEAD("/stream/subtitle/:filename", subLimit, h.StreamSubtitle)
	a.OPTIONS("/stream/subtitle/:filename", func(c *gin.Context) { c.AbortWithStatus(204) })
	var isRevoked func(context.Context, string) bool
	if h.User != nil {
		isRevoked = func(reqCtx context.Context, token string) bool {
			ctx, cancel := context.WithTimeout(reqCtx, 2*time.Second)
			defer cancel()
			return h.User.IsTokenRevoked(ctx, token)
		}
	}

	optionalAuth := func(secret string) gin.HandlerFunc {
		return func(c *gin.Context) {
			header := c.GetHeader("Authorization")
			if strings.HasPrefix(header, "Bearer ") {
				raw := strings.Trim(strings.TrimPrefix(header, "Bearer "), " \"'\t\r\n")
				if user, ok := auth.Verify(secret, raw, time.Now()); ok {
					if isRevoked == nil || !isRevoked(c.Request.Context(), raw) {
						c.Set("userId", user)
					}
				}
			}
			c.Next()
		}
	}

	a.POST("/search", searchLimit, h.Search)
	a.POST("/detail", optionalAuth(o.AuthSecret), h.Detail)
	a.POST("/episodes", h.Episodes)
	a.POST("/episode/detail", h.Episode)
	a.POST("/trending", h.List("trending"))
	a.POST("/recent", h.List("recent"))
	a.POST("/stream", heavyLimit, h.Playback("stream"))
	a.POST("/qualities", heavyLimit, h.Playback("qualities"))
	a.POST("/subtitles", heavyLimit, h.Playback("subtitles"))
	a.POST("/genres", h.Genres)
	a.POST("/studios", h.Studios)
	secured := a.Group("", middleware.Authenticate(o.AuthSecret, isRevoked))
	secured.POST("/download", h.Playback("download"))
	secured.POST("/download/status", h.DownloadStatus)
	secured.POST("/history", h.HistoryList)
	secured.POST("/history/save", h.HistorySave)
	secured.POST("/history/bulk-save", h.HistoryBulkSave)
	secured.POST("/history/delete", h.HistoryDelete)
	secured.POST("/bookmark/add", h.BookmarkAdd)
	secured.POST("/bookmark/delete", h.BookmarkDelete)
	secured.POST("/bookmark/list", h.BookmarkList)
	secured.POST("/bookmark/status", h.BookmarkStatus)

	authGroup := r.Group("/api/v1/auth")
	{
		authGroup.POST("/session", h.AuthSession(o.AuthSecret))
		authGroup.POST("/register", h.AuthRegister)
		authGroup.POST("/login", h.AuthLogin)
		authGroup.POST("/forgot-password", h.AuthForgotPassword)
		authGroup.POST("/reset-password", h.AuthResetPassword)
		securedAuth := authGroup.Group("", middleware.Authenticate(o.AuthSecret, isRevoked))
		securedAuth.POST("/me", h.AuthMe)
		securedAuth.POST("/preferences", h.AuthPreferences)
		securedAuth.POST("/change-password", h.AuthChangePassword)
		securedAuth.POST("/logout", h.AuthLogout)
	}

	n := r.Group("/api/v1/novel")
	n.POST("/search", searchLimit, h.NovelSearch)
	n.POST("/trending", h.NovelList("trending"))
	n.POST("/recent", h.NovelList("recent"))
	n.POST("/detail", h.NovelDetail)
	n.POST("/chapters", h.NovelChapters)
	n.POST("/chapter/read", h.NovelRead)
	n.POST("/genres", h.Genres)
	userNovel := n.Group("", middleware.Authenticate(o.AuthSecret, isRevoked))
	userNovel.POST("/history", h.NovelHistoryList)
	userNovel.POST("/history/save", h.NovelHistorySave)
	userNovel.POST("/history/bulk-save", h.NovelHistoryBulkSave)
	userNovel.POST("/history/delete", h.NovelHistoryDelete)
	userNovel.POST("/bookmark/add", h.NovelBookmarkAdd)
	userNovel.POST("/bookmark/delete", h.NovelBookmarkDelete)
	userNovel.POST("/bookmark/list", h.NovelBookmarkList)
	userNovel.POST("/bookmark/status", h.NovelBookmarkStatus)
	securedNovel := n.Group("", middleware.Authenticate(o.AuthSecret, isRevoked), middleware.AdminAuth(o.AdminAPIKey))
	securedNovel.POST("/chapter/save", h.NovelChapterSave)
	securedNovel.POST("/chapter/bulk-save", h.NovelChapterBulkSave)

	mv := r.Group("/api/v1/movie")
	mv.POST("/search", searchLimit, h.MovieSearch)
	mv.POST("/trending", h.MovieList("trending"))
	mv.POST("/recent", h.MovieList("recent"))
	mv.POST("/detail", h.MovieDetail)
	mv.POST("/stream", heavyLimit, h.MoviePlayback("stream"))
	mv.POST("/qualities", heavyLimit, h.MoviePlayback("qualities"))
	mv.POST("/subtitles", heavyLimit, h.MoviePlayback("subtitles"))

	mg := r.Group("/api/v1/moviegat")
	mg.POST("/search", searchLimit, h.MoviegatSearch)
	mg.POST("/indonesia", h.MoviegatRegion("id"))
	mg.POST("/asia", h.MoviegatRegion("asia"))
	mg.POST("/global", h.MoviegatRegion("global"))
	mg.POST("/kdrama", h.MoviegatKDrama)
	mg.POST("/series", h.MoviegatSeries)
	mg.POST("/episodes", h.MoviegatEpisodes)
	mg.POST("/trending", h.MoviegatList("trending"))
	mg.POST("/recent", h.MoviegatList("recent"))
	mg.POST("/genres", h.MoviegatGenres)
	mg.POST("/detail", h.MoviegatDetail)
	mg.POST("/stream", heavyLimit, h.MoviegatPlayback("stream"))
	mg.POST("/qualities", heavyLimit, h.MoviegatPlayback("qualities"))
	mg.POST("/subtitles", heavyLimit, h.MoviegatPlayback("subtitles"))
	userMG := mg.Group("", middleware.Authenticate(o.AuthSecret, isRevoked))
	userMG.POST("/history", h.MoviegatHistoryList)
	userMG.POST("/history/save", h.MoviegatHistorySave)
	userMG.POST("/history/bulk-save", h.MoviegatHistoryBulkSave)
	userMG.POST("/history/delete", h.MoviegatHistoryDelete)
	userMG.POST("/bookmark/add", h.MoviegatBookmarkAdd)
	userMG.POST("/bookmark/delete", h.MoviegatBookmarkDelete)
	userMG.POST("/bookmark/list", h.MoviegatBookmarkList)
	userMG.POST("/bookmark/status", h.MoviegatBookmarkStatus)
	securedMG := mg.Group("", middleware.Authenticate(o.AuthSecret, isRevoked), middleware.AdminAuth(o.AdminAPIKey))
	securedMG.POST("/stream/save", h.MoviegatStreamSave)

	hero := r.Group("/api/v1/hero")
	hero.POST("/featured", h.HeroFeatured)

	admin := r.Group("/api/v1/admin", middleware.AdminAuth(o.AdminAPIKey))
	admin.POST("/stats/users", h.AdminUserStats)
	admin.POST("/stats/overview", h.AdminOverviewStats)
	admin.POST("/stats/content", h.AdminContentStats)

	r.NoRoute(func(c *gin.Context) { response.Fail(c, apperror.DataNotFound) })
	r.NoMethod(func(c *gin.Context) { response.Fail(c, apperror.InvalidParameter) })
	return r
}

var _ http.Handler = (*gin.Engine)(nil)
