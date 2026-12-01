package repository

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

type AnalyticsDailyRow struct {
	Day    string // YYYY-MM-DD (WIB)
	Metric string
	Dim1   string
	Dim2   string
	Dim3   string
	Count  int64
	SumMs  int64
}

type UserGrowthDay struct {
	Day        string `json:"day"`
	Registered int64  `json:"registered"`
}

type UserGrowthStats struct {
	NewRegistered int64           `json:"newRegistered"`
	NewGuests     int64           `json:"newGuests"`
	Daily         []UserGrowthDay `json:"daily"`
}

type PeakHourStat struct {
	Hour    string `json:"hour"` // "00".."23" WIB
	Total   int64  `json:"total"`
	Web     int64  `json:"web"`
	APK     int64  `json:"apk"`
	Unknown int64  `json:"unknown"`
}

type CountryStat struct {
	Country string `json:"country"`
	Total   int64  `json:"total"`
	Web     int64  `json:"web"`
	APK     int64  `json:"apk"`
}

type OSClientStat struct {
	OS     string `json:"os"`
	Client string `json:"client"`
	Total  int64  `json:"total"`
}

type ProviderHealthStat struct {
	Provider       string  `json:"provider"`
	Total          int64   `json:"total"`
	Success        int64   `json:"success"`
	DNF            int64   `json:"dnf"`
	Errors         int64   `json:"errors"`
	SuccessRatePct float64 `json:"successRatePct"`
	AvgLatencyMs   int64   `json:"avgLatencyMs"`
}

type AnalyticsOverview struct {
	GeneratedAt    string               `json:"generatedAt"`
	Days           int                  `json:"days"`
	UserGrowth     UserGrowthStats      `json:"userGrowth"`
	PeakHoursWIB   []PeakHourStat       `json:"peakHoursWib"`
	Countries      []CountryStat        `json:"countries"`
	OSBreakdown    []OSClientStat       `json:"osBreakdown"`
	ProviderHealth []ProviderHealthStat `json:"providerHealth"`
}

type DNFItemStat struct {
	Module string `json:"module"`
	ItemID string `json:"itemId"`
	Total  int64  `json:"total"`
	Web    int64  `json:"web"`
	APK    int64  `json:"apk"`
}

type SearchKeywordStat struct {
	Module  string `json:"module"`
	Keyword string `json:"keyword"`
	Total   int64  `json:"total"`
}

type ContentRankStat struct {
	Module string `json:"module"`
	ItemID string `json:"itemId"`
	Total  int64  `json:"total"`
}

type QualityStat struct {
	Quality string `json:"quality"`
	Total   int64  `json:"total"`
}

type AnalyticsContent struct {
	GeneratedAt         string              `json:"generatedAt"`
	Days                int                 `json:"days"`
	TopDNF              []DNFItemStat       `json:"topDnf"`
	TopSearch           []SearchKeywordStat `json:"topSearch"`
	TopZeroSearch       []SearchKeywordStat `json:"topZeroSearch"`
	TopPlays            []ContentRankStat   `json:"topPlays"`
	TopViews            []ContentRankStat   `json:"topViews"`
	QualityDistribution []QualityStat       `json:"qualityDistribution"`
}

func (r *Repository) UpsertAnalyticsDaily(ctx context.Context, rows []AnalyticsDailyRow) error {
	if r == nil || r.db == nil || len(rows) == 0 {
		return nil
	}
	const batchSize = 200
	for start := 0; start < len(rows); start += batchSize {
		end := start + batchSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]
		var sb strings.Builder
		sb.WriteString(`INSERT INTO analytics_daily_metrics (day, metric, dim1, dim2, dim3, count, sum_ms, updated_at) VALUES `)
		args := make([]any, 0, len(chunk)*7)
		for i, row := range chunk {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(`(?, ?, ?, ?, ?, ?, ?, now())`)
			args = append(args, row.Day, row.Metric, row.Dim1, row.Dim2, row.Dim3, row.Count, row.SumMs)
		}
		sb.WriteString(` ON CONFLICT (day, metric, dim1, dim2, dim3) DO UPDATE SET count = analytics_daily_metrics.count + EXCLUDED.count, sum_ms = analytics_daily_metrics.sum_ms + EXCLUDED.sum_ms, updated_at = now()`)
		if err := r.db.WithContext(ctx).Exec(sb.String(), args...).Error; err != nil {
			return dbError(err)
		}
	}
	return nil
}

func (r *Repository) PruneAnalyticsDaily(ctx context.Context, retentionDays int) error {
	if r == nil || r.db == nil {
		return nil
	}
	if retentionDays < 1 {
		retentionDays = 90
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format("2006-01-02")
	return dbError(r.db.WithContext(ctx).Exec(`DELETE FROM analytics_daily_metrics WHERE day < ?`, cutoff).Error)
}

func analyticsStartDayWIB(days int) string {
	wib := time.FixedZone("WIB", 7*3600)
	return time.Now().In(wib).AddDate(0, 0, -(days - 1)).Format("2006-01-02")
}

func (r *Repository) QueryAnalyticsOverview(ctx context.Context, days int) (AnalyticsOverview, error) {
	if days < 1 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	out := AnalyticsOverview{
		GeneratedAt:    time.Now().UTC().Format(time.RFC3339),
		Days:           days,
		UserGrowth:     UserGrowthStats{Daily: []UserGrowthDay{}},
		PeakHoursWIB:   []PeakHourStat{},
		Countries:      []CountryStat{},
		OSBreakdown:    []OSClientStat{},
		ProviderHealth: []ProviderHealthStat{},
	}
	if r == nil || r.db == nil {
		return out, nil
	}

	startDay := analyticsStartDayWIB(days)
	sinceTime := time.Now().UTC().AddDate(0, 0, -days)

	// 1. User growth (real registered users + guest sessions)
	_ = r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM tbl_user WHERE `+realUserWhereClause+` AND created_at >= ?`, sinceTime,
	).Scan(&out.UserGrowth.NewRegistered).Error
	_ = r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM users WHERE created_at >= ?`, sinceTime,
	).Scan(&out.UserGrowth.NewGuests).Error
	var growthRows []UserGrowthDay
	if err := r.db.WithContext(ctx).Raw(
		`SELECT to_char(created_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM-DD') AS day, count(*) AS registered
		 FROM tbl_user WHERE `+realUserWhereClause+` AND created_at >= ?
		 GROUP BY 1 ORDER BY 1 ASC`, sinceTime,
	).Scan(&growthRows).Error; err == nil && len(growthRows) > 0 {
		out.UserGrowth.Daily = growthRows
	}

	// 2. Peak hours (WIB)
	var hourRows []PeakHourStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS hour,
		        SUM(count) AS total,
		        SUM(CASE WHEN dim2 = 'web' THEN count ELSE 0 END) AS web,
		        SUM(CASE WHEN dim2 = 'apk' THEN count ELSE 0 END) AS apk,
		        SUM(CASE WHEN dim2 NOT IN ('web', 'apk') THEN count ELSE 0 END) AS unknown
		 FROM analytics_daily_metrics
		 WHERE metric = 'traffic_hour' AND day >= ?
		 GROUP BY dim1 ORDER BY dim1 ASC`, startDay,
	).Scan(&hourRows).Error; err == nil && len(hourRows) > 0 {
		out.PeakHoursWIB = hourRows
	}

	// 3. Top countries (CF-IPCountry)
	var countryRows []CountryStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS country,
		        SUM(count) AS total,
		        SUM(CASE WHEN dim2 = 'web' THEN count ELSE 0 END) AS web,
		        SUM(CASE WHEN dim2 = 'apk' THEN count ELSE 0 END) AS apk
		 FROM analytics_daily_metrics
		 WHERE metric = 'traffic_country' AND day >= ?
		 GROUP BY dim1 ORDER BY total DESC LIMIT 25`, startDay,
	).Scan(&countryRows).Error; err == nil && len(countryRows) > 0 {
		out.Countries = countryRows
	}

	// 4. OS & Client breakdown
	var osRows []OSClientStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS os, dim2 AS client, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'traffic_os' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT 25`, startDay,
	).Scan(&osRows).Error; err == nil && len(osRows) > 0 {
		out.OSBreakdown = osRows
	}

	// 5. Provider health
	type provRow struct {
		Provider string
		Total    int64
		Success  int64
		DNF      int64
		Errors   int64
		SumMs    int64
	}
	var provRows []provRow
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS provider,
		        SUM(count) AS total,
		        SUM(CASE WHEN dim2 = '00' THEN count ELSE 0 END) AS success,
		        SUM(CASE WHEN dim2 = 'DNF' THEN count ELSE 0 END) AS dnf,
		        SUM(CASE WHEN dim2 NOT IN ('00', 'DNF') THEN count ELSE 0 END) AS errors,
		        SUM(sum_ms) AS sum_ms
		 FROM analytics_daily_metrics
		 WHERE metric = 'provider_req' AND day >= ?
		 GROUP BY dim1 ORDER BY total DESC`, startDay,
	).Scan(&provRows).Error; err == nil && len(provRows) > 0 {
		for _, pr := range provRows {
			rate := 0.0
			avgMs := int64(0)
			if pr.Total > 0 {
				rate = math.Round((float64(pr.Success)/float64(pr.Total))*10000) / 100
				avgMs = pr.SumMs / pr.Total
			}
			out.ProviderHealth = append(out.ProviderHealth, ProviderHealthStat{
				Provider:       pr.Provider,
				Total:          pr.Total,
				Success:        pr.Success,
				DNF:            pr.DNF,
				Errors:         pr.Errors,
				SuccessRatePct: rate,
				AvgLatencyMs:   avgMs,
			})
		}
	}

	return out, nil
}

func (r *Repository) QueryAnalyticsContent(ctx context.Context, days, limit int) (AnalyticsContent, error) {
	if days < 1 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	out := AnalyticsContent{
		GeneratedAt:         time.Now().UTC().Format(time.RFC3339),
		Days:                days,
		TopDNF:              []DNFItemStat{},
		TopSearch:           []SearchKeywordStat{},
		TopZeroSearch:       []SearchKeywordStat{},
		TopPlays:            []ContentRankStat{},
		TopViews:            []ContentRankStat{},
		QualityDistribution: []QualityStat{},
	}
	if r == nil || r.db == nil {
		return out, nil
	}

	startDay := analyticsStartDayWIB(days)

	var dnfRows []DNFItemStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS module, dim2 AS item_id,
		        SUM(count) AS total,
		        SUM(CASE WHEN dim3 = 'web' THEN count ELSE 0 END) AS web,
		        SUM(CASE WHEN dim3 = 'apk' THEN count ELSE 0 END) AS apk
		 FROM analytics_daily_metrics
		 WHERE metric = 'dnf' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT ?`, startDay, limit,
	).Scan(&dnfRows).Error; err == nil && len(dnfRows) > 0 {
		out.TopDNF = dnfRows
	}

	var searchRows []SearchKeywordStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS module, dim2 AS keyword, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'search' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT ?`, startDay, limit,
	).Scan(&searchRows).Error; err == nil && len(searchRows) > 0 {
		out.TopSearch = searchRows
	}

	var zeroSearchRows []SearchKeywordStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS module, dim2 AS keyword, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'search' AND dim3 = 'zero' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT ?`, startDay, limit,
	).Scan(&zeroSearchRows).Error; err == nil && len(zeroSearchRows) > 0 {
		out.TopZeroSearch = zeroSearchRows
	}

	var playRows []ContentRankStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS module, dim2 AS item_id, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'content_play' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT ?`, startDay, limit,
	).Scan(&playRows).Error; err == nil && len(playRows) > 0 {
		out.TopPlays = playRows
	}

	var viewRows []ContentRankStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim1 AS module, dim2 AS item_id, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'content_view' AND day >= ?
		 GROUP BY dim1, dim2 ORDER BY total DESC LIMIT ?`, startDay, limit,
	).Scan(&viewRows).Error; err == nil && len(viewRows) > 0 {
		out.TopViews = viewRows
	}

	var qualRows []QualityStat
	if err := r.db.WithContext(ctx).Raw(
		`SELECT dim3 AS quality, SUM(count) AS total
		 FROM analytics_daily_metrics
		 WHERE metric = 'content_play' AND dim3 <> '' AND day >= ?
		 GROUP BY dim3 ORDER BY total DESC LIMIT 20`, startDay,
	).Scan(&qualRows).Error; err == nil && len(qualRows) > 0 {
		out.QualityDistribution = qualRows
	}

	return out, nil
}

var _ = fmt.Sprintf
