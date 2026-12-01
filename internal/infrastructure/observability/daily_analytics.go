package observability

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"micro_anime/internal/infrastructure/repository"
)

type DailyAnalyticsStore interface {
	UpsertAnalyticsDaily(ctx context.Context, rows []repository.AnalyticsDailyRow) error
	PruneAnalyticsDaily(ctx context.Context, retentionDays int) error
	QueryAnalyticsOverview(ctx context.Context, days int) (repository.AnalyticsOverview, error)
	QueryAnalyticsContent(ctx context.Context, days, limit int) (repository.AnalyticsContent, error)
}

type dailyMetricKey struct {
	day    string
	metric string
	dim1   string
	dim2   string
	dim3   string
}

type dailyMetricVal struct {
	count int64
	sumMs int64
}

const (
	maxAnalyticsBufferKeys = 5000
	analyticsFlushInterval = 30 * time.Second
	analyticsRetentionDays = 90
)

var wibZone = time.FixedZone("WIB", 7*3600)

type DailyAnalytics struct {
	store  DailyAnalyticsStore
	logger *slog.Logger
	mu     sync.Mutex
	buffer map[dailyMetricKey]dailyMetricVal
}

func NewDailyAnalytics(store DailyAnalyticsStore, logger *slog.Logger) *DailyAnalytics {
	return &DailyAnalytics{
		store:  store,
		logger: logger,
		buffer: make(map[dailyMetricKey]dailyMetricVal),
	}
}

func truncateDim(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	r := []rune(s)
	if len(r) > maxLen {
		return string(r[:maxLen])
	}
	return s[:maxLen]
}

func NormalizeSearchKeyword(raw string) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" {
		return ""
	}
	fields := strings.Fields(cleaned)
	return truncateDim(strings.Join(fields, " "), 80)
}

func DetectOSAndClient(userAgent string) (osName, clientName string) {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	switch {
	case strings.Contains(ua, "android"):
		osName = "android"
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ios"):
		osName = "ios"
	case strings.Contains(ua, "windows"):
		osName = "windows"
	case strings.Contains(ua, "mac os x") || strings.Contains(ua, "macintosh"):
		osName = "macos"
	case strings.Contains(ua, "linux"):
		osName = "linux"
	default:
		osName = "other"
	}

	switch {
	case strings.Contains(ua, "dart/") || strings.Contains(ua, "flutter"):
		clientName = "flutter"
		if osName == "other" {
			osName = "android"
		}
	case strings.Contains(ua, "okhttp") || strings.Contains(ua, "dalvik") || strings.Contains(ua, "ktor"):
		clientName = "okhttp"
		if osName == "other" {
			osName = "android"
		}
	case strings.Contains(ua, "edg/"):
		clientName = "edge"
	case strings.Contains(ua, "firefox/"):
		clientName = "firefox"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/"):
		clientName = "chrome"
	case strings.Contains(ua, "safari/"):
		clientName = "safari"
	default:
		clientName = "other"
	}
	return osName, clientName
}

func (d *DailyAnalytics) add(metric, dim1, dim2, dim3 string, count, sumMs int64) {
	if d == nil || metric == "" || count == 0 {
		return
	}
	day := time.Now().In(wibZone).Format("2006-01-02")
	k := dailyMetricKey{
		day:    day,
		metric: truncateDim(metric, 40),
		dim1:   truncateDim(dim1, 120),
		dim2:   truncateDim(dim2, 120),
		dim3:   truncateDim(dim3, 160),
	}
	d.mu.Lock()
	if cur, ok := d.buffer[k]; ok {
		cur.count += count
		cur.sumMs += sumMs
		d.buffer[k] = cur
	} else if len(d.buffer) < maxAnalyticsBufferKeys {
		d.buffer[k] = dailyMetricVal{count: count, sumMs: sumMs}
	}
	d.mu.Unlock()
}

func (d *DailyAnalytics) RecordTraffic(platform, country, userAgent string) {
	if d == nil || platform == "bot" {
		return
	}
	if platform != "web" && platform != "apk" {
		platform = "unknown"
	}
	hour := fmt.Sprintf("%02d", time.Now().In(wibZone).Hour())
	d.add("traffic_hour", hour, platform, "", 1, 0)

	cc := strings.ToUpper(strings.TrimSpace(country))
	if len(cc) == 2 && cc != "XX" && cc != "T1" {
		d.add("traffic_country", cc, platform, "", 1, 0)
	}
	osName, clientName := DetectOSAndClient(userAgent)
	d.add("traffic_os", osName, clientName, "", 1, 0)
}

func (d *DailyAnalytics) RecordProvider(provider, responseCode string, durationMs int64) {
	if d == nil || provider == "" || provider == "none" {
		return
	}
	if responseCode == "" {
		responseCode = "00"
	}
	if durationMs < 0 {
		durationMs = 0
	}
	d.add("provider_req", provider, responseCode, "", 1, durationMs)
}

func (d *DailyAnalytics) RecordDNF(module, itemID, platform string) {
	if d == nil || strings.TrimSpace(itemID) == "" {
		return
	}
	if platform != "web" && platform != "apk" {
		platform = "unknown"
	}
	d.add("dnf", module, strings.TrimSpace(itemID), platform, 1, 0)
}

func (d *DailyAnalytics) RecordSearch(module, keyword string, total int) {
	if d == nil {
		return
	}
	kw := NormalizeSearchKeyword(keyword)
	if kw == "" {
		return
	}
	outcome := "hit"
	if total <= 0 {
		outcome = "zero"
	}
	d.add("search", module, kw, outcome, 1, 0)
}

func (d *DailyAnalytics) RecordContentView(module, itemID, platform string) {
	if d == nil || strings.TrimSpace(itemID) == "" {
		return
	}
	if platform != "web" && platform != "apk" {
		platform = "unknown"
	}
	d.add("content_view", module, strings.TrimSpace(itemID), platform, 1, 0)
}

func (d *DailyAnalytics) RecordContentPlay(module, itemID, quality string) {
	if d == nil || strings.TrimSpace(itemID) == "" {
		return
	}
	q := strings.ToLower(strings.TrimSpace(quality))
	if q == "" {
		q = "auto"
	}
	d.add("content_play", module, strings.TrimSpace(itemID), q, 1, 0)
}

func (d *DailyAnalytics) Flush(ctx context.Context) error {
	if d == nil || d.store == nil {
		return nil
	}
	d.mu.Lock()
	if len(d.buffer) == 0 {
		d.mu.Unlock()
		return nil
	}
	snap := d.buffer
	d.buffer = make(map[dailyMetricKey]dailyMetricVal)
	d.mu.Unlock()

	rows := make([]repository.AnalyticsDailyRow, 0, len(snap))
	for k, v := range snap {
		rows = append(rows, repository.AnalyticsDailyRow{
			Day:    k.day,
			Metric: k.metric,
			Dim1:   k.dim1,
			Dim2:   k.dim2,
			Dim3:   k.dim3,
			Count:  v.count,
			SumMs:  v.sumMs,
		})
	}
	if err := d.store.UpsertAnalyticsDaily(ctx, rows); err != nil {
		// Re-merge on failure if buffer still has capacity
		d.mu.Lock()
		for k, v := range snap {
			if cur, ok := d.buffer[k]; ok {
				cur.count += v.count
				cur.sumMs += v.sumMs
				d.buffer[k] = cur
			} else if len(d.buffer) < maxAnalyticsBufferKeys {
				d.buffer[k] = v
			}
		}
		d.mu.Unlock()
		return err
	}
	return nil
}

func (d *DailyAnalytics) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		flushTicker := time.NewTicker(analyticsFlushInterval)
		pruneTicker := time.NewTicker(24 * time.Hour)
		defer flushTicker.Stop()
		defer pruneTicker.Stop()

		for {
			select {
			case <-flushTicker.C:
				fCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				if err := d.Flush(fCtx); err != nil && d.logger != nil {
					d.logger.Warn("analytics flush failed", "error", err)
				}
				cancel()
			case <-pruneTicker.C:
				pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				if err := d.store.PruneAnalyticsDaily(pCtx, analyticsRetentionDays); err != nil && d.logger != nil {
					d.logger.Warn("analytics prune failed", "error", err)
				}
				cancel()
			case <-ctx.Done():
				fCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = d.Flush(fCtx)
				cancel()
				return
			}
		}
	}()
	return done
}

func (d *DailyAnalytics) Overview(ctx context.Context, days int) (repository.AnalyticsOverview, error) {
	if d == nil || d.store == nil {
		return repository.AnalyticsOverview{}, nil
	}
	_ = d.Flush(ctx)
	return d.store.QueryAnalyticsOverview(ctx, days)
}

func (d *DailyAnalytics) Content(ctx context.Context, days, limit int) (repository.AnalyticsContent, error) {
	if d == nil || d.store == nil {
		return repository.AnalyticsContent{}, nil
	}
	_ = d.Flush(ctx)
	return d.store.QueryAnalyticsContent(ctx, days, limit)
}
