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

type NovelChapterRecord struct {
	ID            string    `gorm:"primaryKey"`
	NovelID       string    `gorm:"column:novel_id"`
	ChapterNumber int       `gorm:"column:chapter_number"`
	Language      string    `gorm:"column:language"`
	Title         string    `gorm:"column:title"`
	Paragraphs    []byte    `gorm:"column:paragraphs"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (NovelChapterRecord) TableName() string { return "novel_chapters" }

func (r *Repository) GetChapter(ctx context.Context, novelID string, chapterNumber int, language string) (*domain.ChapterContent, error) {
	if r.db == nil {
		return nil, dbError(errors.New("not connected"))
	}
	if language == "" {
		language = "id"
	}
	var row NovelChapterRecord
	err := r.db.WithContext(ctx).Where("novel_id = ? AND chapter_number = ? AND language = ?", novelID, chapterNumber, language).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, dbError(err)
	}

	var paragraphs []string
	if len(row.Paragraphs) > 0 {
		_ = json.Unmarshal(row.Paragraphs, &paragraphs)
	}

	return &domain.ChapterContent{
		NovelID:       row.NovelID,
		ChapterNumber: row.ChapterNumber,
		Title:         row.Title,
		Language:      row.Language,
		Paragraphs:    paragraphs,
	}, nil
}

func (r *Repository) ListChapters(ctx context.Context, novelID string, language string) ([]domain.NovelChapter, error) {
	if r.db == nil {
		return nil, dbError(errors.New("not connected"))
	}
	if language == "" {
		language = "id"
	}
	var rows []NovelChapterRecord
	err := r.db.WithContext(ctx).
		Select("novel_id, chapter_number, language, title").
		Where("novel_id = ? AND language = ?", novelID, language).
		Order("chapter_number ASC").
		Find(&rows).Error
	if err != nil {
		return nil, dbError(err)
	}
	if len(rows) == 0 && language == "id" {
		err = r.db.WithContext(ctx).
			Select("novel_id, chapter_number, language, title").
			Where("novel_id = ? AND language = ?", novelID, "en").
			Order("chapter_number ASC").
			Find(&rows).Error
		if err != nil {
			return nil, dbError(err)
		}
	}
	out := make([]domain.NovelChapter, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.NovelChapter{
			NovelID:       row.NovelID,
			ChapterNumber: row.ChapterNumber,
			Title:         row.Title,
			Language:      language,
		})
	}
	return out, nil
}

func (r *Repository) SaveChapter(ctx context.Context, content *domain.ChapterContent) error {
	if r.db == nil || content == nil {
		return dbError(errors.New("not connected or nil content"))
	}
	pBytes, _ := json.Marshal(content.Paragraphs)
	now := time.Now()
	rec := NovelChapterRecord{
		ID:            uuid.NewString(),
		NovelID:       content.NovelID,
		ChapterNumber: content.ChapterNumber,
		Language:      content.Language,
		Title:         content.Title,
		Paragraphs:    pBytes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "novel_id"}, {Name: "chapter_number"}, {Name: "language"}},
		DoUpdates: clause.AssignmentColumns([]string{"title", "paragraphs", "updated_at"}),
	}).Create(&rec).Error
	return dbError(err)
}

func (r *Repository) SaveChapters(ctx context.Context, contents []domain.ChapterContent) error {
	if r.db == nil || len(contents) == 0 {
		return dbError(errors.New("not connected or empty contents"))
	}
	now := time.Now()
	// Deduplicate within the batch so Postgres ON CONFLICT DO UPDATE never sees duplicate target keys.
	byKey := make(map[string]NovelChapterRecord, len(contents))
	order := make([]string, 0, len(contents))
	for _, c := range contents {
		pBytes, _ := json.Marshal(c.Paragraphs)
		key := c.NovelID + "#" + c.Language + "#" + itoa(c.ChapterNumber)
		if _, exists := byKey[key]; !exists {
			order = append(order, key)
		}
		byKey[key] = NovelChapterRecord{
			ID:            uuid.NewString(),
			NovelID:       c.NovelID,
			ChapterNumber: c.ChapterNumber,
			Language:      c.Language,
			Title:         c.Title,
			Paragraphs:    pBytes,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
	}
	records := make([]NovelChapterRecord, 0, len(order))
	for _, k := range order {
		records = append(records, byKey[k])
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "novel_id"}, {Name: "chapter_number"}, {Name: "language"}},
		DoUpdates: clause.AssignmentColumns([]string{"title", "paragraphs", "updated_at"}),
	}).Create(&records).Error
	return dbError(err)
}
