package repository

import (
	"context"
	"strings"
	"time"
)

type RegisteredUserStats struct {
	TotalReal            int64            `json:"totalReal"`
	ByPlatform           map[string]int64 `json:"byPlatform"`
	ActiveToday          int64            `json:"activeToday"`
	Active7Days          int64            `json:"active7Days"`
	Active30Days         int64            `json:"active30Days"`
	TestAccountsExcluded int64            `json:"testAccountsExcluded"`
}

const realUserWhereClause = `
	email NOT ILIKE '%@example.com'
	AND lower(email) <> 'test@pandoria.web.id'
	AND lower(username) NOT LIKE 'pdrtest%'
	AND lower(username) NOT LIKE 'pdr_cek_%'
	AND lower(username) NOT LIKE 'pdr_reset_%'
	AND lower(username) <> 'pandoria_uji'
`

func (r *Repository) TouchUserPlatform(ctx context.Context, userID, platform string) {
	if r == nil || r.db == nil || strings.TrimSpace(userID) == "" {
		return
	}
	if platform != "web" && platform != "apk" {
		platform = "unknown"
	}
	_ = r.db.WithContext(ctx).Exec(
		`UPDATE tbl_user SET last_platform = ?, last_seen_at = now() WHERE id = ?`,
		platform, userID,
	).Error
}

func (r *Repository) IsRealRegisteredUser(ctx context.Context, userID string) bool {
	if r == nil || r.db == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	var count int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM tbl_user WHERE id = ? AND `+realUserWhereClause, userID).Scan(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func (r *Repository) RegisteredUserStats(ctx context.Context) (RegisteredUserStats, error) {
	out := RegisteredUserStats{
		ByPlatform: map[string]int64{"web": 0, "apk": 0, "unknown": 0},
	}
	if r == nil || r.db == nil {
		return out, nil
	}

	var totalAll int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM tbl_user`).Scan(&totalAll).Error; err != nil {
		return out, dbError(err)
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM tbl_user WHERE ` + realUserWhereClause).Scan(&out.TotalReal).Error; err != nil {
		return out, dbError(err)
	}
	out.TestAccountsExcluded = totalAll - out.TotalReal
	if out.TestAccountsExcluded < 0 {
		out.TestAccountsExcluded = 0
	}

	type platRow struct {
		Platform string
		Count    int64
	}
	var platRows []platRow
	if err := r.db.WithContext(ctx).Raw(
		`SELECT COALESCE(NULLIF(last_platform, ''), 'unknown') AS platform, count(*) AS count FROM tbl_user WHERE ` + realUserWhereClause + ` GROUP BY 1`,
	).Scan(&platRows).Error; err == nil {
		for _, pr := range platRows {
			out.ByPlatform[pr.Platform] = pr.Count
		}
	}

	now := time.Now().UTC()
	startToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	_ = r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM tbl_user WHERE `+realUserWhereClause+` AND last_seen_at >= ?`, startToday,
	).Scan(&out.ActiveToday).Error
	_ = r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM tbl_user WHERE `+realUserWhereClause+` AND last_seen_at >= ?`, now.AddDate(0, 0, -7),
	).Scan(&out.Active7Days).Error
	_ = r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM tbl_user WHERE `+realUserWhereClause+` AND last_seen_at >= ?`, now.AddDate(0, 0, -30),
	).Scan(&out.Active30Days).Error

	return out, nil
}
