package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"micro_anime/internal/domain"
)

type QualitySource struct {
	URL     string `json:"url"`
	Referer string `json:"referer,omitempty"`
	Audio   string `json:"audio,omitempty"`
}

type StreamRecord struct {
	ID             string     `gorm:"primaryKey"`
	AnimeID        string     `gorm:"column:anime_id"`
	Episode        int        `gorm:"column:episode"`
	StreamURL      string     `gorm:"column:stream_url"`
	Quality        string     `gorm:"column:quality"`
	Subtitles      []byte     `gorm:"column:subtitles"`
	QualityStreams []byte     `gorm:"column:quality_streams"`
	Referer        string     `gorm:"column:referer"`
	ExpiresAt      *time.Time `gorm:"column:expires_at"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

func (StreamRecord) TableName() string { return "anime_streams" }

func isExpired(expiresAt *time.Time, now time.Time) bool {
	return expiresAt != nil && now.After(*expiresAt)
}

func (r *Repository) GetStream(ctx context.Context, animeID string, episode int) (*domain.Stream, []domain.Subtitle, string, error) {
	stream, subs, _, referer, err := r.GetStreamWithQualities(ctx, animeID, episode)
	return stream, subs, referer, err
}

func (r *Repository) GetStreamWithQualities(ctx context.Context, animeID string, episode int) (*domain.Stream, []domain.Subtitle, map[string]QualitySource, string, error) {
	if r.db == nil {
		return nil, nil, nil, "", dbError(errors.New("not connected"))
	}
	var row StreamRecord
	err := r.db.WithContext(ctx).Where("anime_id = ? AND episode = ?", animeID, episode).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, "", nil
		}
		return nil, nil, nil, "", dbError(err)
	}
	if isExpired(row.ExpiresAt, time.Now()) {
		return nil, nil, nil, "", nil
	}
	var subs []domain.Subtitle
	if len(row.Subtitles) > 0 {
		_ = json.Unmarshal(row.Subtitles, &subs)
	}
	var qMap map[string]QualitySource
	if len(row.QualityStreams) > 0 {
		_ = json.Unmarshal(row.QualityStreams, &qMap)
	}
	exp := ""
	if row.ExpiresAt != nil {
		exp = row.ExpiresAt.Format(time.RFC3339)
	}
	return &domain.Stream{
		URL:       row.StreamURL,
		Quality:   row.Quality,
		ExpiresAt: exp,
	}, subs, qMap, row.Referer, nil
}

func (r *Repository) SaveStream(ctx context.Context, animeID string, episode int, stream *domain.Stream, subs []domain.Subtitle, referer string) error {
	return r.SaveStreamWithQualities(ctx, animeID, episode, stream, subs, nil, referer)
}

func (r *Repository) SaveStreamWithQualities(ctx context.Context, animeID string, episode int, stream *domain.Stream, subs []domain.Subtitle, qualityMap map[string]QualitySource, referer string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	subBytes, _ := json.Marshal(subs)
	var qBytes []byte
	if len(qualityMap) > 0 {
		qBytes, _ = json.Marshal(qualityMap)
	}
	now := time.Now()
	rec := StreamRecord{
		ID:             uuid.NewString(),
		AnimeID:        animeID,
		Episode:        episode,
		StreamURL:      stream.URL,
		Quality:        stream.Quality,
		Subtitles:      subBytes,
		QualityStreams: qBytes,
		Referer:        referer,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if stream.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, stream.ExpiresAt); err == nil {
			rec.ExpiresAt = &t
		}
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "anime_id"}, {Name: "episode"}},
		DoUpdates: clause.AssignmentColumns([]string{"stream_url", "quality", "subtitles", "quality_streams", "referer", "expires_at", "updated_at"}),
	}).Create(&rec).Error
	return dbError(err)
}
