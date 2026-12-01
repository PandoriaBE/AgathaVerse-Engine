package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

type novelHistoryRow struct {
	ID            string    `gorm:"primaryKey;column:id"`
	UserID        string    `gorm:"column:user_id"`
	NovelID       string    `gorm:"column:novel_id"`
	ChapterNumber int       `gorm:"column:chapter_number"`
	Progress      float64   `gorm:"column:progress"`
	IsAdult       bool      `gorm:"column:is_adult;default:false"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (novelHistoryRow) TableName() string { return "novel_read_history" }

type novelProgressRow novelHistoryRow

func (novelProgressRow) TableName() string { return "novel_read_progress" }

type novelBookmarkRow struct {
	ID        string    `gorm:"primaryKey;column:id"`
	UserID    string    `gorm:"column:user_id"`
	NovelID   string    `gorm:"column:novel_id"`
	IsAdult   bool      `gorm:"column:is_adult;default:false"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (novelBookmarkRow) TableName() string { return "novel_bookmarks" }

type moviegatHistoryRow struct {
	ID              string    `gorm:"primaryKey;column:id"`
	UserID          string    `gorm:"column:user_id"`
	MovieID         string    `gorm:"column:movie_id"`
	MediaType       string    `gorm:"column:media_type"`
	Season          int       `gorm:"column:season"`
	Episode         int       `gorm:"column:episode"`
	PositionSeconds int       `gorm:"column:position_seconds"`
	DurationSeconds int       `gorm:"column:duration_seconds"`
	IsAdult         bool      `gorm:"column:is_adult;default:false"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
}

func (moviegatHistoryRow) TableName() string { return "moviegat_watch_history" }

type moviegatProgressRow moviegatHistoryRow

func (moviegatProgressRow) TableName() string { return "moviegat_watch_progress" }

type moviegatBookmarkRow struct {
	ID        string    `gorm:"primaryKey;column:id"`
	UserID    string    `gorm:"column:user_id"`
	MovieID   string    `gorm:"column:movie_id"`
	MediaType string    `gorm:"column:media_type"`
	IsAdult   bool      `gorm:"column:is_adult;default:false"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (moviegatBookmarkRow) TableName() string { return "moviegat_bookmarks" }

func ensureUserExistsTx(tx *gorm.DB, user string) error {
	var count int64
	if err := tx.Model(&userRow{}).Where("id = ?", user).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return apperror.New(apperror.AuthenticationFailed, errors.New("unknown user"))
	}
	return nil
}

// --- Novel History & Bookmarks ---

func (r *Repository) NovelHistoryList(ctx context.Context, user, novelID string, page, limit int, includeAdult bool) (domain.Page[domain.NovelHistory], error) {
	out := domain.Page[domain.NovelHistory]{Items: []domain.NovelHistory{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	if novelID != "" {
		var rows []novelProgressRow
		q := r.db.WithContext(ctx).Where("user_id = ? AND novel_id = ?", user, novelID)
		if !includeAdult {
			q = q.Where("is_adult = ?", false)
		}
		if err := q.Order("chapter_number ASC, id ASC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
			return out, dbError(err)
		}
		if len(rows) > limit {
			out.HasNextPage = true
			rows = rows[:limit]
		}
		for _, h := range rows {
			out.Items = append(out.Items, domain.NovelHistory{
				NovelID:       h.NovelID,
				ChapterNumber: h.ChapterNumber,
				Progress:      h.Progress,
				UpdatedAt:     h.UpdatedAt,
			})
		}
		return out, nil
	}

	var rows []novelHistoryRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	if err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, h := range rows {
		out.Items = append(out.Items, domain.NovelHistory{
			NovelID:       h.NovelID,
			ChapterNumber: h.ChapterNumber,
			Progress:      h.Progress,
			UpdatedAt:     h.UpdatedAt,
		})
	}
	return out, nil
}

func (r *Repository) NovelHistorySave(ctx context.Context, user string, item domain.NovelHistory, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		now := time.Now().UTC()
		row := novelHistoryRow{
			ID:            uuid.NewString(),
			UserID:        user,
			NovelID:       item.NovelID,
			ChapterNumber: item.ChapterNumber,
			Progress:      item.Progress,
			IsAdult:       isAdult,
			UpdatedAt:     now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "novel_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"chapter_number", "progress", "is_adult", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		prog := novelProgressRow{
			ID:            uuid.NewString(),
			UserID:        user,
			NovelID:       item.NovelID,
			ChapterNumber: item.ChapterNumber,
			Progress:      item.Progress,
			IsAdult:       isAdult,
			UpdatedAt:     now,
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "novel_id"}, {Name: "chapter_number"}},
			DoUpdates: clause.AssignmentColumns([]string{"progress", "is_adult", "updated_at"}),
		}).Create(&prog).Error
	}))
}

func (r *Repository) NovelHistoryBulkSave(ctx context.Context, user string, items []domain.NovelHistory, adultMap map[string]bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	if len(items) == 0 {
		return nil
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, item := range items {
			isAdult := adultMap[item.NovelID]
			row := novelHistoryRow{
				ID:            uuid.NewString(),
				UserID:        user,
				NovelID:       item.NovelID,
				ChapterNumber: item.ChapterNumber,
				Progress:      item.Progress,
				IsAdult:       isAdult,
				UpdatedAt:     now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "novel_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"chapter_number", "progress", "is_adult", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
			prog := novelProgressRow{
				ID:            uuid.NewString(),
				UserID:        user,
				NovelID:       item.NovelID,
				ChapterNumber: item.ChapterNumber,
				Progress:      item.Progress,
				IsAdult:       isAdult,
				UpdatedAt:     now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "novel_id"}, {Name: "chapter_number"}},
				DoUpdates: clause.AssignmentColumns([]string{"progress", "is_adult", "updated_at"}),
			}).Create(&prog).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *Repository) NovelHistoryDelete(ctx context.Context, user, novelID string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND novel_id = ?", user, novelID).Delete(&novelProgressRow{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND novel_id = ?", user, novelID).Delete(&novelHistoryRow{}).Error
	}))
}

func (r *Repository) NovelBookmarkAdd(ctx context.Context, user, novelID string, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		row := novelBookmarkRow{
			ID:        uuid.NewString(),
			UserID:    user,
			NovelID:   novelID,
			IsAdult:   isAdult,
			CreatedAt: time.Now().UTC(),
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "novel_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"is_adult"}),
		}).Create(&row).Error
	}))
}

func (r *Repository) NovelBookmarkDelete(ctx context.Context, user, novelID string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Where("user_id = ? AND novel_id = ?", user, novelID).Delete(&novelBookmarkRow{}).Error)
}

func (r *Repository) NovelBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.NovelBookmark], error) {
	out := domain.Page[domain.NovelBookmark]{Items: []domain.NovelBookmark{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	var rows []novelBookmarkRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	if err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, b := range rows {
		out.Items = append(out.Items, domain.NovelBookmark{NovelID: b.NovelID, CreatedAt: b.CreatedAt})
	}
	return out, nil
}

func (r *Repository) NovelIsBookmarked(ctx context.Context, user, novelID string) (bool, error) {
	if r.db == nil {
		return false, dbError(errors.New("not connected"))
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&novelBookmarkRow{}).Where("user_id = ? AND novel_id = ?", user, novelID).Count(&count).Error; err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}

// --- Moviegat History & Bookmarks ---

func normMoviegatMediaType(mt string) string {
	if strings.EqualFold(strings.TrimSpace(mt), "tv") {
		return "tv"
	}
	return "movie"
}

func (r *Repository) MoviegatHistoryList(ctx context.Context, user, movieID string, page, limit int, includeAdult bool) (domain.Page[domain.MoviegatHistory], error) {
	out := domain.Page[domain.MoviegatHistory]{Items: []domain.MoviegatHistory{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	if movieID != "" {
		var rows []moviegatProgressRow
		q := r.db.WithContext(ctx).Where("user_id = ? AND movie_id = ?", user, movieID)
		if !includeAdult {
			q = q.Where("is_adult = ?", false)
		}
		if err := q.Order("season ASC, episode ASC, id ASC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
			return out, dbError(err)
		}
		if len(rows) > limit {
			out.HasNextPage = true
			rows = rows[:limit]
		}
		for _, h := range rows {
			out.Items = append(out.Items, domain.MoviegatHistory{
				MovieID:         h.MovieID,
				MediaType:       h.MediaType,
				Season:          h.Season,
				Episode:         h.Episode,
				PositionSeconds: h.PositionSeconds,
				DurationSeconds: h.DurationSeconds,
				UpdatedAt:       h.UpdatedAt,
			})
		}
		return out, nil
	}

	var rows []moviegatHistoryRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	if err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, h := range rows {
		out.Items = append(out.Items, domain.MoviegatHistory{
			MovieID:         h.MovieID,
			MediaType:       h.MediaType,
			Season:          h.Season,
			Episode:         h.Episode,
			PositionSeconds: h.PositionSeconds,
			DurationSeconds: h.DurationSeconds,
			UpdatedAt:       h.UpdatedAt,
		})
	}
	return out, nil
}

func (r *Repository) MoviegatHistorySave(ctx context.Context, user string, item domain.MoviegatHistory, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	mt := normMoviegatMediaType(item.MediaType)
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		now := time.Now().UTC()
		row := moviegatHistoryRow{
			ID:              uuid.NewString(),
			UserID:          user,
			MovieID:         item.MovieID,
			MediaType:       mt,
			Season:          item.Season,
			Episode:         item.Episode,
			PositionSeconds: item.PositionSeconds,
			DurationSeconds: item.DurationSeconds,
			IsAdult:         isAdult,
			UpdatedAt:       now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "movie_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"media_type", "season", "episode", "position_seconds", "duration_seconds", "is_adult", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		prog := moviegatProgressRow{
			ID:              uuid.NewString(),
			UserID:          user,
			MovieID:         item.MovieID,
			MediaType:       mt,
			Season:          item.Season,
			Episode:         item.Episode,
			PositionSeconds: item.PositionSeconds,
			DurationSeconds: item.DurationSeconds,
			IsAdult:         isAdult,
			UpdatedAt:       now,
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "movie_id"}, {Name: "season"}, {Name: "episode"}},
			DoUpdates: clause.AssignmentColumns([]string{"media_type", "position_seconds", "duration_seconds", "is_adult", "updated_at"}),
		}).Create(&prog).Error
	}))
}

func (r *Repository) MoviegatHistoryBulkSave(ctx context.Context, user string, items []domain.MoviegatHistory, adultMap map[string]bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	if len(items) == 0 {
		return nil
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, item := range items {
			mt := normMoviegatMediaType(item.MediaType)
			isAdult := adultMap[item.MovieID]
			row := moviegatHistoryRow{
				ID:              uuid.NewString(),
				UserID:          user,
				MovieID:         item.MovieID,
				MediaType:       mt,
				Season:          item.Season,
				Episode:         item.Episode,
				PositionSeconds: item.PositionSeconds,
				DurationSeconds: item.DurationSeconds,
				IsAdult:         isAdult,
				UpdatedAt:       now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "movie_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"media_type", "season", "episode", "position_seconds", "duration_seconds", "is_adult", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
			prog := moviegatProgressRow{
				ID:              uuid.NewString(),
				UserID:          user,
				MovieID:         item.MovieID,
				MediaType:       mt,
				Season:          item.Season,
				Episode:         item.Episode,
				PositionSeconds: item.PositionSeconds,
				DurationSeconds: item.DurationSeconds,
				IsAdult:         isAdult,
				UpdatedAt:       now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "movie_id"}, {Name: "season"}, {Name: "episode"}},
				DoUpdates: clause.AssignmentColumns([]string{"media_type", "position_seconds", "duration_seconds", "is_adult", "updated_at"}),
			}).Create(&prog).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *Repository) MoviegatHistoryDelete(ctx context.Context, user, movieID string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND movie_id = ?", user, movieID).Delete(&moviegatProgressRow{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND movie_id = ?", user, movieID).Delete(&moviegatHistoryRow{}).Error
	}))
}

func (r *Repository) MoviegatBookmarkAdd(ctx context.Context, user, movieID, mediaType string, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	mt := normMoviegatMediaType(mediaType)
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUserExistsTx(tx, user); err != nil {
			return err
		}
		row := moviegatBookmarkRow{
			ID:        uuid.NewString(),
			UserID:    user,
			MovieID:   movieID,
			MediaType: mt,
			IsAdult:   isAdult,
			CreatedAt: time.Now().UTC(),
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "movie_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"media_type", "is_adult"}),
		}).Create(&row).Error
	}))
}

func (r *Repository) MoviegatBookmarkDelete(ctx context.Context, user, movieID string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Where("user_id = ? AND movie_id = ?", user, movieID).Delete(&moviegatBookmarkRow{}).Error)
}

func (r *Repository) MoviegatBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.MoviegatBookmark], error) {
	out := domain.Page[domain.MoviegatBookmark]{Items: []domain.MoviegatBookmark{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	var rows []moviegatBookmarkRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	if err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, b := range rows {
		out.Items = append(out.Items, domain.MoviegatBookmark{MovieID: b.MovieID, MediaType: b.MediaType, CreatedAt: b.CreatedAt})
	}
	return out, nil
}

func (r *Repository) MoviegatIsBookmarked(ctx context.Context, user, movieID string) (bool, error) {
	if r.db == nil {
		return false, dbError(errors.New("not connected"))
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&moviegatBookmarkRow{}).Where("user_id = ? AND movie_id = ?", user, movieID).Count(&count).Error; err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}
