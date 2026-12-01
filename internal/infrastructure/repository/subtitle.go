package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SubtitleRecord struct {
	AnimeID   string    `gorm:"column:anime_id;primaryKey"`
	Episode   int       `gorm:"column:episode;primaryKey"`
	Lang      string    `gorm:"column:lang;primaryKey"`
	Source    string    `gorm:"column:source"`
	Content   string    `gorm:"column:content"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (SubtitleRecord) TableName() string { return "anime_subtitles" }

func (r *Repository) GetSubtitleContent(ctx context.Context, animeID string, episode int, lang string) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, nil
	}
	animeID = strings.TrimSpace(animeID)
	lang = strings.ToLower(strings.TrimSpace(lang))
	if animeID == "" || episode <= 0 || lang == "" {
		return "", false, nil
	}
	var row SubtitleRecord
	err := r.db.WithContext(ctx).
		Where("anime_id = ? AND episode = ? AND lang = ?", animeID, episode, lang).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, dbError(err)
	}
	if strings.TrimSpace(row.Content) == "" {
		return "", false, nil
	}
	return row.Content, true, nil
}

func (r *Repository) HasAnySubtitle(ctx context.Context, animeID string, episode int) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	animeID = strings.TrimSpace(animeID)
	if animeID == "" || episode <= 0 {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&SubtitleRecord{}).
		Where("anime_id = ? AND episode = ?", animeID, episode).
		Count(&count).Error
	if err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}

func (r *Repository) SaveSubtitleContent(ctx context.Context, animeID string, episode int, lang, source, content string) error {
	if r == nil || r.db == nil {
		return nil
	}
	animeID = strings.TrimSpace(animeID)
	lang = strings.ToLower(strings.TrimSpace(lang))
	content = strings.TrimSpace(content)
	if animeID == "" || episode <= 0 || lang == "" || content == "" {
		return nil
	}
	if source == "" {
		source = "stream"
	}
	now := time.Now().UTC()
	rec := SubtitleRecord{
		AnimeID:   animeID,
		Episode:   episode,
		Lang:      lang,
		Source:    source,
		Content:   content,
		CreatedAt: now,
		UpdatedAt: now,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "anime_id"}, {Name: "episode"}, {Name: "lang"}},
		DoUpdates: clause.AssignmentColumns([]string{"source", "content", "updated_at"}),
	}).Create(&rec).Error
	return dbError(err)
}
