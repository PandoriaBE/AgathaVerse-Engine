package middleware

import (
	"context"
	"crypto/subtle"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"log/slog"
	"math"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
	"micro_anime/internal/platform/response"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func SecurityHeaders() gin.HandlerFunc {
	return SecurityHeadersWithEnv(false)
}

func SecurityHeadersWithEnv(isProd bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("X-Frame-Options", "SAMEORIGIN")
		c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if isProd {
			c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/stream/") {
			c.Header("X-Robots-Tag", "noindex, nofollow")
		}
		c.Next()
	}
}

func Observe(logger *slog.Logger, metrics *observability.Metrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		id := c.GetHeader("X-Request-ID")
		if _, err := uuid.Parse(id); err != nil {
			id = uuid.NewString()
		}
		c.Set("requestId", id)
		provider := "none"
		path := c.Request.URL.Path
		switch {
		case strings.HasPrefix(path, "/api/v1/anime/history"), path == "/api/v1/anime/download/status", strings.HasPrefix(path, "/api/v1/anime/bookmark/"), strings.HasPrefix(path, "/api/v1/auth/"):
			provider = "postgres"
		case path == "/api/v1/anime/stream", path == "/api/v1/anime/qualities", path == "/api/v1/anime/subtitles", path == "/api/v1/anime/download":
			provider = "playback"
		case strings.HasPrefix(path, "/api/v1/anime/"):
			provider = "metadata"
		case path == "/api/v1/moviegat/stream", path == "/api/v1/moviegat/qualities", path == "/api/v1/moviegat/subtitles", path == "/api/v1/moviegat/stream/save":
			provider = "moviegat_playback"
		case strings.HasPrefix(path, "/api/v1/moviegat/"):
			provider = "tmdb"
		case strings.HasPrefix(path, "/api/v1/novel/"):
			provider = "novel"
		case strings.HasPrefix(path, "/api/v1/movie/"):
			provider = "movie"
		}
		c.Set("provider", provider)
		c.Header("X-Request-ID", id)
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("panic recovered", "requestId", id, "internalError", "panic in Go handler", "stack", string(debug.Stack()))
				if !c.Writer.Written() {
					response.Fail(c, apperror.InternalError)
				}
				c.Abort()
			}
			code := c.GetString("responseCode")
			if code == "" {
				code = "00"
			}
			op := c.FullPath()
			if op == "" {
				op = "unmatched"
			}
			duration := time.Since(start)
			status := c.Writer.Status()
			attrs := []any{"requestId", id, "operation", op, "durationMs", duration.Milliseconds(), "responseCode", code, "httpStatus", status, "provider", c.GetString("provider")}
			if len(c.Errors) > 0 {
				attrs = append(attrs, "internalError", c.Errors.Last().Err.Error())
			}
			isQuiet := op == "/health/live" || op == "/health/ready" || strings.HasPrefix(op, "/images/") || strings.HasPrefix(op, "/stream/proxy") || strings.HasPrefix(op, "/api/v1/anime/stream/proxy")
			switch {
			case status >= 500:
				logger.Error("request completed", attrs...)
			case status >= 400 || len(c.Errors) > 0:
				logger.Warn("request completed", attrs...)
			case isQuiet:
				logger.Debug("request completed", attrs...)
			default:
				logger.Info("request completed", attrs...)
			}
			metrics.Request(op, code, duration.Seconds())
		}()
		c.Next()
	}
}
func Limits(timeout time.Duration, bodyLimit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
		isStreamProxy := strings.HasPrefix(c.Request.URL.Path, "/stream/proxy") || strings.HasPrefix(c.Request.URL.Path, "/api/v1/anime/stream/proxy")
		isMedia := isStreamProxy || strings.HasPrefix(c.Request.URL.Path, "/stream/subtitle") || strings.HasPrefix(c.Request.URL.Path, "/api/v1/anime/stream/subtitle")
		if !isStreamProxy {
			ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") && !isMedia && (c.Request.Method != "POST" || c.Request.URL.RawQuery != "") {
			response.Fail(c, apperror.InvalidParameter)
			return
		}
		c.Next()
	}
}
func isAllowedDomain(origin string, allowed map[string]bool, isProd bool) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if !isProd && (host == "localhost" || host == "127.0.0.1") {
		return true
	}
	if isProd && scheme != "https" {
		return false
	}
	if host == "pandoria.web.id" || strings.HasSuffix(host, ".pandoria.web.id") {
		return true
	}
	for pattern := range allowed {
		if strings.HasPrefix(pattern, "*.") {
			suffix := strings.ToLower(pattern[1:])
			if strings.HasSuffix(host, suffix) {
				return true
			}
		} else if strings.HasPrefix(pattern, "https://*.") {
			suffix := strings.ToLower(pattern[len("https://*"):])
			if scheme == "https" && strings.HasSuffix(host, suffix) {
				return true
			}
		}
	}
	return false
}

func CORS(origins []string) gin.HandlerFunc {
	return CORSWithEnv(origins, false)
}

func CORSWithEnv(origins []string, isProd bool) gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, v := range origins {
		v = strings.TrimSpace(v)
		if v != "" {
			allowed[v] = true
		}
	}
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/images/email/") {
			c.Header("Access-Control-Allow-Origin", "*")
			c.Header("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "*")
			if c.Request.Method == "OPTIONS" {
				c.AbortWithStatus(204)
				return
			}
			c.Next()
			return
		}
		if strings.HasPrefix(path, "/stream/proxy") || strings.HasPrefix(path, "/api/v1/anime/stream/proxy") || strings.HasPrefix(path, "/stream/subtitle") || strings.HasPrefix(path, "/api/v1/anime/stream/subtitle") || strings.HasPrefix(path, "/images/") {
			c.Header("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "*")
			c.Header("Access-Control-Expose-Headers", "Content-Range, Content-Length, Accept-Ranges")
			if !isProd {
				c.Header("Access-Control-Allow-Origin", "*")
			} else {
				origin := c.GetHeader("Origin")
				referer := c.GetHeader("Referer")
				if origin != "" {
					c.Header("Vary", "Origin")
					if !allowed[origin] && !allowed["*"] && !isAllowedDomain(origin, allowed, true) {
						c.AbortWithStatus(http.StatusForbidden)
						return
					}
					c.Header("Access-Control-Allow-Origin", origin)
				} else if referer != "" && !allowed["*"] && !isAllowedDomain(referer, allowed, true) {
					c.AbortWithStatus(http.StatusForbidden)
					return
				}
			}
			if c.Request.Method == "OPTIONS" {
				c.Status(204)
				c.Abort()
				return
			}
			c.Next()
			return
		}
		origin := c.GetHeader("Origin")
		if origin != "" {
			c.Header("Vary", "Origin")
			if !allowed[origin] && !allowed["*"] && !isAllowedDomain(origin, allowed, isProd) {
				response.Fail(c, apperror.Forbidden)
				return
			}
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Methods", "POST, GET, HEAD, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID, X-Admin-Key")
			c.Header("Access-Control-Expose-Headers", "X-Request-ID")
		} else if isProd && strings.HasPrefix(path, "/api/") {
			if referer := c.GetHeader("Referer"); referer != "" && !allowed["*"] && !isAllowedDomain(referer, allowed, true) {
				response.Fail(c, apperror.Forbidden)
				return
			}
		}
		if c.Request.Method == "OPTIONS" {
			c.Status(204)
			c.Abort()
			return
		}
		c.Next()
	}
}

type bucket struct {
	tokens float64
	last   time.Time
}

func evictRateLimitEntriesLocked(entries map[string]bucket, now time.Time, maxEntries int) {
	for k, v := range entries {
		if now.Sub(v.last) > 2*time.Minute {
			delete(entries, k)
		}
	}
	if len(entries) < maxEntries {
		return
	}
	type kv struct {
		k    string
		last time.Time
	}
	all := make([]kv, 0, len(entries))
	for k, v := range entries {
		all = append(all, kv{k: k, last: v.last})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].last.Before(all[j].last) })
	evict := len(entries) - maxEntries + maxEntries/4
	if evict > len(all) {
		evict = len(all)
	}
	for i := 0; i < evict; i++ {
		delete(entries, all[i].k)
	}
}

func TrackUserAnalytics(ua *observability.UserAnalytics, authSecret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ua != nil && c.Request.Method != http.MethodOptions {
			p := c.Request.URL.Path
			if strings.HasPrefix(p, "/api/v1/") && !strings.HasPrefix(p, "/api/v1/admin/") {
				platform := observability.DetectPlatform(
					c.GetHeader("X-Client-Platform"),
					c.GetHeader("Origin"),
					c.GetHeader("Referer"),
					c.GetHeader("User-Agent"),
					c.RemoteIP(),
				)
				if platform != "bot" {
					c.Set("clientPlatform", platform)
					userID := ""
					if hdr := c.GetHeader("Authorization"); strings.HasPrefix(hdr, "Bearer ") && authSecret != "" {
						if uid, ok := auth.Verify(authSecret, strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer ")), time.Now()); ok {
							userID = uid
						}
					}
					ua.RecordVisit(platform, userID, RealClientIP(c), c.GetHeader("User-Agent"))
				}
			}
		}
		c.Next()
	}
}

func TrackDailyAnalytics(da *observability.DailyAnalytics) gin.HandlerFunc {
	return func(c *gin.Context) {
		if da == nil || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		p := c.Request.URL.Path
		if !strings.HasPrefix(p, "/api/v1/") || strings.HasPrefix(p, "/api/v1/admin/") {
			c.Next()
			return
		}
		platform := c.GetString("clientPlatform")
		if platform == "" {
			platform = observability.DetectPlatform(
				c.GetHeader("X-Client-Platform"),
				c.GetHeader("Origin"),
				c.GetHeader("Referer"),
				c.GetHeader("User-Agent"),
				c.RemoteIP(),
			)
			c.Set("clientPlatform", platform)
		}
		if platform != "bot" {
			da.RecordTraffic(platform, c.GetHeader("CF-IPCountry"), c.GetHeader("User-Agent"))
		}
		start := time.Now()
		c.Next()
		if platform != "bot" {
			code := c.GetString("responseCode")
			if code == "" {
				code = "00"
			}
			da.RecordProvider(c.GetString("provider"), code, time.Since(start).Milliseconds())
		}
	}
}

func RealClientIP(c *gin.Context) string {
	if cfIP := strings.TrimSpace(c.GetHeader("CF-Connecting-IP")); cfIP != "" {
		if parsed := net.ParseIP(cfIP); parsed != nil {
			return parsed.String()
		}
	}
	return c.ClientIP()
}

func newTokenBucketLimiter(perMinute int, shouldSkip func(*gin.Context) bool, onReject func(*gin.Context, int)) gin.HandlerFunc {
	if perMinute <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	var mu sync.Mutex
	entries := map[string]bucket{}
	lastClean := time.Now()
	const maxEntries = 10000
	refillPerSec := float64(perMinute) / 60.0
	return func(c *gin.Context) {
		if shouldSkip != nil && shouldSkip(c) {
			c.Next()
			return
		}
		now := time.Now()
		ip := RealClientIP(c)
		mu.Lock()
		if now.Sub(lastClean) > time.Minute {
			for k, v := range entries {
				if now.Sub(v.last) > 2*time.Minute {
					delete(entries, k)
				}
			}
			lastClean = now
		}
		v, exists := entries[ip]
		if !exists {
			if len(entries) >= maxEntries {
				evictRateLimitEntriesLocked(entries, now, maxEntries)
			}
			v = bucket{tokens: float64(perMinute), last: now}
		}
		v.tokens += now.Sub(v.last).Seconds() * refillPerSec
		if v.tokens > float64(perMinute) {
			v.tokens = float64(perMinute)
		}
		v.last = now
		ok := v.tokens >= 1
		retryAfter := 1
		if ok {
			v.tokens--
		} else if refillPerSec > 0 {
			needed := (1.0 - v.tokens) / refillPerSec
			if sec := int(math.Ceil(needed)); sec > 1 {
				retryAfter = sec
			}
		}
		entries[ip] = v
		mu.Unlock()
		if !ok {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			onReject(c, retryAfter)
			return
		}
		c.Next()
	}
}

func isLegacyMediaProxyPath(path string) bool {
	return strings.HasPrefix(path, "/api/v1/anime/stream/proxy") || strings.HasPrefix(path, "/api/v1/anime/stream/subtitle")
}

func RateLimit(perMinute int) gin.HandlerFunc {
	return newTokenBucketLimiter(
		perMinute,
		func(c *gin.Context) bool {
			path := c.Request.URL.Path
			return !strings.HasPrefix(path, "/api/") || isLegacyMediaProxyPath(path)
		},
		func(c *gin.Context, _ int) {
			response.Fail(c, apperror.RateLimited)
		},
	)
}

func MediaRateLimit(perMinute int) gin.HandlerFunc {
	return newTokenBucketLimiter(
		perMinute,
		func(c *gin.Context) bool {
			return c.Request.Method == http.MethodOptions
		},
		func(c *gin.Context, _ int) {
			c.AbortWithStatus(http.StatusTooManyRequests)
		},
	)
}

func EndpointRateLimit(perMinute int) gin.HandlerFunc {
	return newTokenBucketLimiter(
		perMinute,
		func(c *gin.Context) bool {
			return c.Request.Method == http.MethodOptions
		},
		func(c *gin.Context, _ int) {
			response.Fail(c, apperror.RateLimited)
		},
	)
}

func ConcurrencyLimit(maxPerIP, maxGlobal int) gin.HandlerFunc {
	var mu sync.Mutex
	perIP := map[string]int{}
	global := 0
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		ip := RealClientIP(c)
		mu.Lock()
		if (maxGlobal > 0 && global >= maxGlobal) || (maxPerIP > 0 && perIP[ip] >= maxPerIP) {
			mu.Unlock()
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}
		global++
		perIP[ip]++
		mu.Unlock()
		defer func() {
			mu.Lock()
			global--
			if perIP[ip] <= 1 {
				delete(perIP, ip)
			} else {
				perIP[ip]--
			}
			mu.Unlock()
		}()
		c.Next()
	}
}

func AdminAuth(adminKey string) gin.HandlerFunc {
	expected := []byte(strings.TrimSpace(adminKey))
	return func(c *gin.Context) {
		if len(expected) == 0 {
			response.Fail(c, apperror.Forbidden)
			return
		}
		provided := []byte(strings.TrimSpace(c.GetHeader("X-Admin-Key")))
		if len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
			response.Fail(c, apperror.Forbidden)
			return
		}
		c.Next()
	}
}

func Authenticate(secret string, isRevoked ...func(context.Context, string) bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			response.Fail(c, apperror.AuthenticationFailed)
			return
		}
		raw := strings.TrimPrefix(header, "Bearer ")
		raw = strings.Trim(raw, " \"'\t\r\n")
		// Verify HMAC signature before hitting cache/DB revocation lookups.
		user, ok := auth.Verify(secret, raw, time.Now())
		if !ok {
			response.Fail(c, apperror.AuthenticationFailed)
			return
		}
		if len(isRevoked) > 0 && isRevoked[0] != nil && isRevoked[0](c.Request.Context(), raw) {
			response.Fail(c, apperror.AuthenticationFailed)
			return
		}
		c.Set("userId", user)
		c.Next()
	}
}

var (
	loginAttemptsMu    sync.Mutex
	loginAttempts      = make(map[string][]time.Time)
	lastAttemptsSweep  = time.Now()
	maxAttemptMapKeys  = 50000
)

func sweepLoginAttemptsLocked(now time.Time) {
	if now.Sub(lastAttemptsSweep) < 5*time.Minute && len(loginAttempts) < maxAttemptMapKeys {
		return
	}
	cutoff := now.Add(-time.Hour)
	for k, times := range loginAttempts {
		var keep []time.Time
		for _, t := range times {
			if t.After(cutoff) {
				keep = append(keep, t)
			}
		}
		if len(keep) == 0 {
			delete(loginAttempts, k)
		} else {
			loginAttempts[k] = keep
		}
	}
	lastAttemptsSweep = now
}

func CheckWindowRateLimit(key string, limit int, window time.Duration) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	now := time.Now()
	sweepLoginAttemptsLocked(now)
	cutoff := now.Add(-window)
	var recent []time.Time
	for _, t := range loginAttempts[key] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= limit {
		loginAttempts[key] = recent
		return false
	}
	if len(recent) == 0 {
		delete(loginAttempts, key)
	} else {
		loginAttempts[key] = recent
	}
	return true
}

func CheckAndRecordWindowRateLimit(key string, limit int, window time.Duration) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	now := time.Now()
	sweepLoginAttemptsLocked(now)
	cutoff := now.Add(-window)
	var recent []time.Time
	for _, t := range loginAttempts[key] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= limit {
		loginAttempts[key] = recent
		return false
	}
	if _, exists := loginAttempts[key]; !exists && len(loginAttempts) >= maxAttemptMapKeys {
		return false
	}
	loginAttempts[key] = append(recent, now)
	return true
}

func CheckLoginRateLimit(key string) bool {
	return CheckWindowRateLimit(key, 5, 15*time.Minute)
}

func RecordLoginFailure(key string) {
	key = strings.ToLower(strings.TrimSpace(key))
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	now := time.Now()
	sweepLoginAttemptsLocked(now)
	if _, exists := loginAttempts[key]; !exists && len(loginAttempts) >= maxAttemptMapKeys {
		// Evict 10% of map entries so login failure tracking never silently stops.
		evict := maxAttemptMapKeys / 10
		for k := range loginAttempts {
			delete(loginAttempts, k)
			evict--
			if evict <= 0 {
				break
			}
		}
	}
	loginAttempts[key] = append(loginAttempts[key], now)
}

func ResetLoginAttempts(key string) {
	key = strings.ToLower(strings.TrimSpace(key))
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	delete(loginAttempts, key)
}

// RefundWindowRateLimit removes the most recent recorded attempt for key (used to refund
// a pre-recorded login slot when credentials succeed, preventing shared-NAT penalties).
func RefundWindowRateLimit(key string) {
	key = strings.ToLower(strings.TrimSpace(key))
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	times := loginAttempts[key]
	if len(times) <= 1 {
		delete(loginAttempts, key)
		return
	}
	loginAttempts[key] = times[:len(times)-1]
}

func CheckAndRecordForgotPasswordLimit(email string) bool {
	return CheckAndRecordWindowRateLimit("forgot:"+strings.ToLower(strings.TrimSpace(email)), 3, time.Hour)
}

func CheckAndRecordForgotPasswordIPLimit(ip string) bool {
	return CheckAndRecordWindowRateLimit("forgot:ip:"+strings.TrimSpace(ip), 10, time.Hour)
}

func CheckAndRecordRegisterIPLimit(ip string) bool {
	return CheckAndRecordWindowRateLimit("register:ip:"+strings.TrimSpace(ip), 10, time.Hour)
}

func CheckAndRecordResetPasswordIPLimit(ip string) bool {
	return CheckAndRecordWindowRateLimit("reset:ip:"+strings.TrimSpace(ip), 10, 15*time.Minute)
}

func CheckAndRecordChangePasswordIPLimit(ip string) bool {
	return CheckAndRecordWindowRateLimit("changepw:ip:"+strings.TrimSpace(ip), 10, 15*time.Minute)
}

func CheckAndRecordSessionIPLimit(ip string) bool {
	return CheckAndRecordWindowRateLimit("session:ip:"+strings.TrimSpace(ip), 30, time.Minute)
}
