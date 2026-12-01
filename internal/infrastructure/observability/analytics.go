package observability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"micro_anime/internal/infrastructure/repository"
)

type HLLStore interface {
	PFAddWithTTL(ctx context.Context, key string, ttl time.Duration, elements ...any)
	PFCount(ctx context.Context, keys ...string) int64
}

type UserStatsRepo interface {
	TouchUserPlatform(ctx context.Context, userID, platform string)
	IsRealRegisteredUser(ctx context.Context, userID string) bool
	RegisteredUserStats(ctx context.Context) (repository.RegisteredUserStats, error)
}

type PeriodBreakdown struct {
	Total      int64 `json:"total"`
	Web        int64 `json:"web"`
	APK        int64 `json:"apk"`
	Unknown    int64 `json:"unknown"`
	Registered int64 `json:"registered"`
	Guest      int64 `json:"guest"`
	WebGuest   int64 `json:"webGuest"`
	WebReg     int64 `json:"webRegistered"`
	APKGuest   int64 `json:"apkGuest"`
	APKReg     int64 `json:"apkRegistered"`
}

type UserAnalyticsSnapshot struct {
	GeneratedAt string                         `json:"generatedAt"`
	Registered  repository.RegisteredUserStats `json:"registered"`
	DAU         PeriodBreakdown                `json:"dau"`
	WAU         PeriodBreakdown                `json:"wau"`
	MAU         PeriodBreakdown                `json:"mau"`
}

type UserAnalytics struct {
	hll        HLLStore
	repo       UserStatsRepo
	mu         sync.Mutex
	touchCache map[string]time.Time
	regCache   map[string]regCacheEntry
}

type regCacheEntry struct {
	isReg bool
	exp   time.Time
}

func NewUserAnalytics(hll HLLStore, repo UserStatsRepo) *UserAnalytics {
	return &UserAnalytics{
		hll:        hll,
		repo:       repo,
		touchCache: make(map[string]time.Time),
		regCache:   make(map[string]regCacheEntry),
	}
}

// DetectPlatform classifies requests into "web", "apk", "bot", or "unknown" without requiring FE changes.
// APK can optionally send "X-Client-Platform: apk" for 100% explicit attribution.
func DetectPlatform(clientHeader, origin, referer, userAgent, remoteIP string) string {
	hdr := strings.ToLower(strings.TrimSpace(clientHeader))
	switch hdr {
	case "apk", "android", "ios", "mobile", "app":
		return "apk"
	case "web":
		return "web"
	}

	ua := strings.ToLower(strings.TrimSpace(userAgent))
	for _, bot := range []string{
		"googlebot", "bingbot", "yandex", "baiduspider", "duckduckbot", "slurp",
		"curl/", "wget/", "python-urllib", "python-requests", "go-http-client",
		"uptimerobot", "healthcheck", "playwright", "headlesschrome",
	} {
		if strings.Contains(ua, bot) {
			return "bot"
		}
	}

	// Explicit APK / mobile HTTP client signatures (Flutter Dart, OkHttp, Dalvik, Ktor, Android WebView)
	for _, mob := range []string{"dart/", "okhttp", "dalvik", "ktor", "flutter", "pandoria-apk", "; wv)"} {
		if strings.Contains(ua, mob) {
			return "apk"
		}
	}

	orig := strings.ToLower(strings.TrimSpace(origin))
	ref := strings.ToLower(strings.TrimSpace(referer))
	if strings.Contains(orig, "pandoria.web.id") || strings.Contains(orig, "agstudio.web.id") ||
		strings.Contains(ref, "pandoria.web.id") || strings.Contains(ref, "agstudio.web.id") {
		return "web"
	}

	// Internal Next.js SSR / browser UAs
	if strings.Contains(ua, "node") || strings.Contains(ua, "undici") ||
		strings.Contains(ua, "mozilla/") || strings.Contains(ua, "chrome/") ||
		strings.Contains(ua, "safari/") || strings.Contains(ua, "firefox/") || strings.Contains(ua, "edg/") {
		return "web"
	}

	if strings.HasPrefix(remoteIP, "172.24.") {
		return "web"
	}
	return "unknown"
}

func (a *UserAnalytics) isRegisteredCached(ctx context.Context, userID string) bool {
	if a.repo == nil || userID == "" {
		return false
	}
	now := time.Now()
	a.mu.Lock()
	if ent, ok := a.regCache[userID]; ok && now.Before(ent.exp) {
		a.mu.Unlock()
		return ent.isReg
	}
	a.mu.Unlock()

	isReg := a.repo.IsRealRegisteredUser(ctx, userID)
	a.mu.Lock()
	if len(a.regCache) > 10000 {
		a.regCache = make(map[string]regCacheEntry)
	}
	a.regCache[userID] = regCacheEntry{isReg: isReg, exp: now.Add(10 * time.Minute)}
	a.mu.Unlock()
	return isReg
}

func (a *UserAnalytics) shouldTouch(userID string) bool {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if last, ok := a.touchCache[userID]; ok && now.Sub(last) < 5*time.Minute {
		return false
	}
	if len(a.touchCache) > 10000 {
		a.touchCache = make(map[string]time.Time)
	}
	a.touchCache[userID] = now
	return true
}

func (a *UserAnalytics) RecordVisit(platform, userID, clientIP, userAgent string) {
	if a == nil || platform == "bot" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()

		day := time.Now().UTC().Format("2006-01-02")
		userType := "guest"
		var member string

		if userID != "" && a.isRegisteredCached(ctx, userID) {
			userType = "registered"
			member = "u:" + userID
			if a.shouldTouch(userID) && a.repo != nil {
				a.repo.TouchUserPlatform(ctx, userID, platform)
			}
		} else {
			sum := sha256.Sum256([]byte(day + "|" + clientIP + "|" + uaBucket(userAgent) + "|" + platform))
			member = "g:" + hex.EncodeToString(sum[:8])
		}

		if a.hll == nil {
			return
		}
		const ttl = 35 * 24 * time.Hour
		a.hll.PFAddWithTTL(ctx, "micro_anime:hll:all:"+day, ttl, member)
		a.hll.PFAddWithTTL(ctx, "micro_anime:hll:plat:"+platform+":"+day, ttl, member)
		a.hll.PFAddWithTTL(ctx, "micro_anime:hll:type:"+userType+":"+day, ttl, member)
		a.hll.PFAddWithTTL(ctx, "micro_anime:hll:pt:"+platform+":"+userType+":"+day, ttl, member)
	}()
}

func uaBucket(ua string) string {
	u := strings.ToLower(ua)
	switch {
	case strings.Contains(u, "dart/"):
		return "dart"
	case strings.Contains(u, "okhttp"):
		return "okhttp"
	case strings.Contains(u, "android"):
		return "android"
	case strings.Contains(u, "iphone") || strings.Contains(u, "ipad"):
		return "ios"
	case strings.Contains(u, "windows"):
		return "win"
	case strings.Contains(u, "macintosh"):
		return "mac"
	case strings.Contains(u, "linux"):
		return "linux"
	default:
		return "other"
	}
}

func (a *UserAnalytics) periodStats(ctx context.Context, days int) PeriodBreakdown {
	if a == nil || a.hll == nil || days < 1 {
		return PeriodBreakdown{}
	}
	now := time.Now().UTC()
	keysFor := func(prefix string) []string {
		ks := make([]string, 0, days)
		for i := 0; i < days; i++ {
			ks = append(ks, prefix+now.AddDate(0, 0, -i).Format("2006-01-02"))
		}
		return ks
	}
	return PeriodBreakdown{
		Total:      a.hll.PFCount(ctx, keysFor("micro_anime:hll:all:")...),
		Web:        a.hll.PFCount(ctx, keysFor("micro_anime:hll:plat:web:")...),
		APK:        a.hll.PFCount(ctx, keysFor("micro_anime:hll:plat:apk:")...),
		Unknown:    a.hll.PFCount(ctx, keysFor("micro_anime:hll:plat:unknown:")...),
		Registered: a.hll.PFCount(ctx, keysFor("micro_anime:hll:type:registered:")...),
		Guest:      a.hll.PFCount(ctx, keysFor("micro_anime:hll:type:guest:")...),
		WebGuest:   a.hll.PFCount(ctx, keysFor("micro_anime:hll:pt:web:guest:")...),
		WebReg:     a.hll.PFCount(ctx, keysFor("micro_anime:hll:pt:web:registered:")...),
		APKGuest:   a.hll.PFCount(ctx, keysFor("micro_anime:hll:pt:apk:guest:")...),
		APKReg:     a.hll.PFCount(ctx, keysFor("micro_anime:hll:pt:apk:registered:")...),
	}
}

func (a *UserAnalytics) Snapshot(ctx context.Context) (UserAnalyticsSnapshot, error) {
	out := UserAnalyticsSnapshot{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		DAU:         a.periodStats(ctx, 1),
		WAU:         a.periodStats(ctx, 7),
		MAU:         a.periodStats(ctx, 30),
	}
	if a.repo != nil {
		reg, err := a.repo.RegisteredUserStats(ctx)
		if err != nil {
			return out, err
		}
		out.Registered = reg
	}
	return out, nil
}
