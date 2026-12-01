package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"micro_anime/internal/domain"
)

type MoviegatStreamRow struct {
	MovieID        string     `gorm:"column:movie_id;primaryKey"`
	StreamURL      string     `gorm:"column:stream_url"`
	Quality        string     `gorm:"column:quality"`
	QualityStreams []byte     `gorm:"column:quality_streams"`
	Subtitles      []byte     `gorm:"column:subtitles"`
	Referer        string     `gorm:"column:referer"`
	ExpiresAt      *time.Time `gorm:"column:expires_at"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

func (MoviegatStreamRow) TableName() string { return "moviegat_streams" }

func (r *Repository) GetMoviegatStream(ctx context.Context, movieID string) (*domain.MoviegatStreamRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	movieID = strings.TrimSpace(movieID)
	if movieID == "" {
		return nil, nil
	}
	var row MoviegatStreamRow
	err := r.db.WithContext(ctx).Where("movie_id = ?", movieID).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, dbError(err)
	}
	if isExpired(row.ExpiresAt, time.Now()) {
		return nil, nil
	}
	var qMap map[string]domain.MoviegatQualitySource
	if len(row.QualityStreams) > 0 {
		_ = json.Unmarshal(row.QualityStreams, &qMap)
	}
	var subs []domain.Subtitle
	if len(row.Subtitles) > 0 {
		_ = json.Unmarshal(row.Subtitles, &subs)
	}
	exp := ""
	if row.ExpiresAt != nil {
		exp = row.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return &domain.MoviegatStreamRecord{
		MovieID:        row.MovieID,
		StreamURL:      row.StreamURL,
		Quality:        row.Quality,
		QualityStreams: qMap,
		Subtitles:      subs,
		Referer:        row.Referer,
		ExpiresAt:      exp,
	}, nil
}

func (r *Repository) HasMoviegatStream(ctx context.Context, movieID string) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	movieID = strings.TrimSpace(movieID)
	if movieID == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&MoviegatStreamRow{}).
		Where("movie_id = ? AND (expires_at IS NULL OR expires_at > ?)", movieID, time.Now().UTC()).
		Count(&count).Error
	if err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}

func (r *Repository) ListMoviegatStreamIDs(ctx context.Context, movieIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	if r == nil || r.db == nil || len(movieIDs) == 0 {
		return out, nil
	}
	var ids []string
	err := r.db.WithContext(ctx).Model(&MoviegatStreamRow{}).
		Where("movie_id IN ? AND (expires_at IS NULL OR expires_at > ?)", movieIDs, time.Now().UTC()).
		Pluck("movie_id", &ids).Error
	if err != nil {
		return out, dbError(err)
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (r *Repository) SaveMoviegatStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if r == nil || r.db == nil || rec == nil {
		return dbError(errors.New("not connected or nil record"))
	}
	movieID := strings.TrimSpace(rec.MovieID)
	if movieID == "" || strings.TrimSpace(rec.StreamURL) == "" {
		return dbError(errors.New("movie_id and stream_url required"))
	}
	qBytes, err := json.Marshal(rec.QualityStreams)
	if err != nil || len(rec.QualityStreams) == 0 {
		qBytes = []byte("{}")
	}
	subBytes, err := json.Marshal(rec.Subtitles)
	if err != nil || len(rec.Subtitles) == 0 {
		subBytes = []byte("[]")
	}
	quality := strings.TrimSpace(rec.Quality)
	if quality == "" {
		quality = "1080p"
	}
	now := time.Now().UTC()
	row := MoviegatStreamRow{
		MovieID:        movieID,
		StreamURL:      strings.TrimSpace(rec.StreamURL),
		Quality:        quality,
		QualityStreams: qBytes,
		Subtitles:      subBytes,
		Referer:        strings.TrimSpace(rec.Referer),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if rec.ExpiresAt != "" {
		if t, parseErr := time.Parse(time.RFC3339, rec.ExpiresAt); parseErr == nil {
			utc := t.UTC()
			row.ExpiresAt = &utc
		}
	}
	err = r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "movie_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"stream_url", "quality", "quality_streams", "subtitles", "referer", "expires_at", "updated_at"}),
	}).Create(&row).Error
	return dbError(err)
}

type MoviegatSeriesStreamRow struct {
	SeriesID       string     `gorm:"column:series_id;primaryKey"`
	Season         int        `gorm:"column:season;primaryKey"`
	Episode        int        `gorm:"column:episode;primaryKey"`
	StreamURL      string     `gorm:"column:stream_url"`
	Quality        string     `gorm:"column:quality"`
	QualityStreams []byte     `gorm:"column:quality_streams"`
	Subtitles      []byte     `gorm:"column:subtitles"`
	Referer        string     `gorm:"column:referer"`
	ExpiresAt      *time.Time `gorm:"column:expires_at"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

func (MoviegatSeriesStreamRow) TableName() string { return "moviegat_series_streams" }

func (r *Repository) GetMoviegatSeriesStream(ctx context.Context, seriesID string, season, episode int) (*domain.MoviegatStreamRecord, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" || season <= 0 || episode <= 0 {
		return nil, nil
	}
	var row MoviegatSeriesStreamRow
	err := r.db.WithContext(ctx).
		Where("series_id = ? AND season = ? AND episode = ?", seriesID, season, episode).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, dbError(err)
	}
	if isExpired(row.ExpiresAt, time.Now()) {
		return nil, nil
	}
	var qMap map[string]domain.MoviegatQualitySource
	if len(row.QualityStreams) > 0 {
		_ = json.Unmarshal(row.QualityStreams, &qMap)
	}
	var subs []domain.Subtitle
	if len(row.Subtitles) > 0 {
		_ = json.Unmarshal(row.Subtitles, &subs)
	}
	exp := ""
	if row.ExpiresAt != nil {
		exp = row.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return &domain.MoviegatStreamRecord{
		MovieID:        row.SeriesID,
		Season:         row.Season,
		Episode:        row.Episode,
		StreamURL:      row.StreamURL,
		Quality:        row.Quality,
		QualityStreams: qMap,
		Subtitles:      subs,
		Referer:        row.Referer,
		ExpiresAt:      exp,
	}, nil
}

func (r *Repository) HasMoviegatSeriesStream(ctx context.Context, seriesID string) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&MoviegatSeriesStreamRow{}).
		Where("series_id = ? AND (expires_at IS NULL OR expires_at > ?)", seriesID, time.Now().UTC()).
		Count(&count).Error
	if err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}

func (r *Repository) ListMoviegatSeriesStreamIDs(ctx context.Context, seriesIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	if r == nil || r.db == nil || len(seriesIDs) == 0 {
		return out, nil
	}
	var ids []string
	err := r.db.WithContext(ctx).Model(&MoviegatSeriesStreamRow{}).
		Distinct("series_id").
		Where("series_id IN ? AND (expires_at IS NULL OR expires_at > ?)", seriesIDs, time.Now().UTC()).
		Pluck("series_id", &ids).Error
	if err != nil {
		return out, dbError(err)
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (r *Repository) ListMoviegatSeriesStreamEpisodes(ctx context.Context, seriesID string, season int) (map[int]bool, error) {
	out := make(map[int]bool)
	if r == nil || r.db == nil || strings.TrimSpace(seriesID) == "" || season <= 0 {
		return out, nil
	}
	var eps []int
	err := r.db.WithContext(ctx).Model(&MoviegatSeriesStreamRow{}).
		Where("series_id = ? AND season = ? AND (expires_at IS NULL OR expires_at > ?)", strings.TrimSpace(seriesID), season, time.Now().UTC()).
		Pluck("episode", &eps).Error
	if err != nil {
		return out, dbError(err)
	}
	for _, ep := range eps {
		out[ep] = true
	}
	return out, nil
}

func (r *Repository) SaveMoviegatSeriesStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if r == nil || r.db == nil || rec == nil {
		return dbError(errors.New("not connected or nil record"))
	}
	seriesID := strings.TrimSpace(rec.MovieID)
	season := rec.Season
	if season <= 0 {
		season = 1
	}
	episode := rec.Episode
	if episode <= 0 {
		episode = 1
	}
	if seriesID == "" || strings.TrimSpace(rec.StreamURL) == "" {
		return dbError(errors.New("series_id and stream_url required"))
	}
	qBytes, err := json.Marshal(rec.QualityStreams)
	if err != nil || len(rec.QualityStreams) == 0 {
		qBytes = []byte("{}")
	}
	subBytes, err := json.Marshal(rec.Subtitles)
	if err != nil || len(rec.Subtitles) == 0 {
		subBytes = []byte("[]")
	}
	quality := strings.TrimSpace(rec.Quality)
	if quality == "" {
		quality = "1080p"
	}
	now := time.Now().UTC()
	row := MoviegatSeriesStreamRow{
		SeriesID:       seriesID,
		Season:         season,
		Episode:        episode,
		StreamURL:      strings.TrimSpace(rec.StreamURL),
		Quality:        quality,
		QualityStreams: qBytes,
		Subtitles:      subBytes,
		Referer:        strings.TrimSpace(rec.Referer),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if rec.ExpiresAt != "" {
		if t, parseErr := time.Parse(time.RFC3339, rec.ExpiresAt); parseErr == nil {
			utc := t.UTC()
			row.ExpiresAt = &utc
		}
	}
	err = r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "series_id"}, {Name: "season"}, {Name: "episode"}},
		DoUpdates: clause.AssignmentColumns([]string{"stream_url", "quality", "quality_streams", "subtitles", "referer", "expires_at", "updated_at"}),
	}).Create(&row).Error
	return dbError(err)
}
