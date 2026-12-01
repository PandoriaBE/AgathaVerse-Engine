package repository

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"time"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db} }

type historyRow struct {
	ID              string
	UserID          string
	AnimeID         string
	Episode         int
	PositionSeconds int
	DurationSeconds int
	IsAdult         bool `gorm:"column:is_adult;default:false"`
	UpdatedAt       time.Time
}

func (historyRow) TableName() string { return "anime_watch_history" }

type progressRow historyRow

func (progressRow) TableName() string { return "anime_watch_progress" }

type bookmarkRow struct {
	ID        string    `gorm:"primaryKey;column:id"`
	UserID    string    `gorm:"column:user_id"`
	AnimeID   string    `gorm:"column:anime_id"`
	IsAdult   bool      `gorm:"column:is_adult;default:false"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (bookmarkRow) TableName() string { return "anime_bookmarks" }

type userRow struct {
	ID          string    `gorm:"primaryKey;column:id"`
	DisplayName string    `gorm:"column:display_name"`
	CreatedAt   time.Time `gorm:"column:created_at"`
}

func (userRow) TableName() string { return "users" }
func dbError(err error) error {
	if err == nil {
		return nil
	}
	var app *apperror.Error
	if errors.As(err, &app) {
		return err
	}
	return apperror.New(apperror.DatabaseUnavailable, errors.New("postgres operation failed"))
}
func (r *Repository) List(ctx context.Context, user string, animeID string, page, limit int, includeAdult bool) (domain.Page[domain.History], error) {
	out := domain.Page[domain.History]{Items: []domain.History{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	if animeID != "" {
		var rows []progressRow
		q := r.db.WithContext(ctx).Where("user_id = ? AND anime_id = ?", user, animeID)
		if !includeAdult {
			q = q.Where("is_adult = ?", false)
		}
		err := q.Order("episode ASC, id ASC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error
		if err != nil {
			return out, dbError(err)
		}
		if len(rows) > limit {
			out.HasNextPage = true
			rows = rows[:limit]
		}
		for _, h := range rows {
			out.Items = append(out.Items, domain.History{AnimeID: h.AnimeID, Episode: h.Episode, PositionSeconds: h.PositionSeconds, DurationSeconds: h.DurationSeconds, UpdatedAt: h.UpdatedAt})
		}
		return out, nil
	}
	var rows []historyRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	err := q.Order("updated_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error
	if err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, h := range rows {
		out.Items = append(out.Items, domain.History{AnimeID: h.AnimeID, Episode: h.Episode, PositionSeconds: h.PositionSeconds, DurationSeconds: h.DurationSeconds, UpdatedAt: h.UpdatedAt})
	}
	return out, nil
}
func (r *Repository) Save(ctx context.Context, user string, h domain.History, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Users are provisioned by the administrator; an auth token cannot create a user.
		var count int64
		if err := tx.Table("users").Where("id = ?", user).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return apperror.New(apperror.AuthenticationFailed, nil)
		}
		row := historyRow{ID: uuid.NewString(), UserID: user, AnimeID: h.AnimeID, Episode: h.Episode, PositionSeconds: h.PositionSeconds, DurationSeconds: h.DurationSeconds, IsAdult: isAdult, UpdatedAt: time.Now().UTC()}
		update := clause.AssignmentColumns([]string{"episode", "position_seconds", "duration_seconds", "is_adult", "updated_at"})
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "anime_id"}}, DoUpdates: update}).Create(&row).Error; err != nil {
			return err
		}
		progress := progressRow(row)
		progress.ID = uuid.NewString()
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "anime_id"}, {Name: "episode"}}, DoUpdates: clause.AssignmentColumns([]string{"position_seconds", "duration_seconds", "is_adult", "updated_at"})}).Create(&progress).Error
	}))
}

func (r *Repository) BulkSave(ctx context.Context, user string, items []domain.History, adultMap map[string]bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	if len(items) == 0 {
		return nil
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("users").Where("id = ?", user).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return apperror.New(apperror.AuthenticationFailed, nil)
		}
		now := time.Now().UTC()
		// Deduplicate within the batch so Postgres ON CONFLICT DO UPDATE never sees duplicate target keys.
		histByAnime := make(map[string]historyRow, len(items))
		progByKey := make(map[string]progressRow, len(items))
		histOrder := make([]string, 0, len(items))
		progOrder := make([]string, 0, len(items))
		for _, h := range items {
			isAdult := adultMap[h.AnimeID]
			hr := historyRow{
				ID:              uuid.NewString(),
				UserID:          user,
				AnimeID:         h.AnimeID,
				Episode:         h.Episode,
				PositionSeconds: h.PositionSeconds,
				DurationSeconds: h.DurationSeconds,
				IsAdult:         isAdult,
				UpdatedAt:       now,
			}
			if _, exists := histByAnime[h.AnimeID]; !exists {
				histOrder = append(histOrder, h.AnimeID)
			}
			histByAnime[h.AnimeID] = hr

			epKey := h.AnimeID + "#" + itoa(h.Episode)
			pr := progressRow(hr)
			pr.ID = uuid.NewString()
			if _, exists := progByKey[epKey]; !exists {
				progOrder = append(progOrder, epKey)
			}
			progByKey[epKey] = pr
		}
		histRows := make([]historyRow, 0, len(histOrder))
		for _, k := range histOrder {
			histRows = append(histRows, histByAnime[k])
		}
		progRows := make([]progressRow, 0, len(progOrder))
		for _, k := range progOrder {
			progRows = append(progRows, progByKey[k])
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "anime_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"episode", "position_seconds", "duration_seconds", "is_adult", "updated_at"}),
		}).Create(&histRows).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "anime_id"}, {Name: "episode"}},
			DoUpdates: clause.AssignmentColumns([]string{"position_seconds", "duration_seconds", "is_adult", "updated_at"}),
		}).Create(&progRows).Error
	}))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
func (r *Repository) Delete(ctx context.Context, user, id string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND anime_id = ?", user, id).Delete(&historyRow{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND anime_id = ?", user, id).Delete(&progressRow{}).Error
	}))
}
func (r *Repository) DownloadStatus(ctx context.Context, user, id string) (*domain.DownloadJob, error) {
	if r.db == nil {
		return nil, dbError(errors.New("not connected"))
	}
	var out domain.DownloadJob
	var row struct {
		ID, Status, AnimeID string
		Episode             int
	}
	err := r.db.WithContext(ctx).Table("download_jobs").Where("id = ? AND user_id = ?", id, user).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	if err != nil {
		return nil, dbError(err)
	}
	out = domain.DownloadJob{JobID: row.ID, Status: row.Status, AnimeID: row.AnimeID, Episode: row.Episode}
	return &out, nil
}

func (r *Repository) BookmarkAdd(ctx context.Context, user string, animeID string, isAdult bool) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	row := bookmarkRow{ID: uuid.NewString(), UserID: user, AnimeID: animeID, IsAdult: isAdult, CreatedAt: time.Now().UTC()}
	return dbError(r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "anime_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"is_adult"}),
	}).Create(&row).Error)
}

func (r *Repository) BookmarkDelete(ctx context.Context, user string, animeID string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	return dbError(r.db.WithContext(ctx).Where("user_id = ? AND anime_id = ?", user, animeID).Delete(&bookmarkRow{}).Error)
}

func (r *Repository) BookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.Bookmark], error) {
	out := domain.Page[domain.Bookmark]{Items: []domain.Bookmark{}, Page: page, Limit: limit}
	if r.db == nil {
		return out, dbError(errors.New("not connected"))
	}
	var rows []bookmarkRow
	q := r.db.WithContext(ctx).Where("user_id = ?", user)
	if !includeAdult {
		q = q.Where("is_adult = ?", false)
	}
	err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error
	if err != nil {
		return out, dbError(err)
	}
	if len(rows) > limit {
		out.HasNextPage = true
		rows = rows[:limit]
	}
	for _, b := range rows {
		out.Items = append(out.Items, domain.Bookmark{AnimeID: b.AnimeID, CreatedAt: b.CreatedAt})
	}
	return out, nil
}

func (r *Repository) IsBookmarked(ctx context.Context, user string, animeID string) (bool, error) {
	if r.db == nil {
		return false, dbError(errors.New("not connected"))
	}
	if user == "" || animeID == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&bookmarkRow{}).Where("user_id = ? AND anime_id = ?", user, animeID).Count(&count).Error
	if err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}

func (r *Repository) CreateUser(ctx context.Context, id, displayName string) error {
	if r.db == nil {
		return dbError(errors.New("not connected"))
	}
	row := userRow{ID: id, DisplayName: displayName, CreatedAt: time.Now().UTC()}
	return dbError(r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error)
}

func (r *Repository) IsRegisteredUser(ctx context.Context, id string) (bool, error) {
	if r.db == nil {
		return false, dbError(errors.New("not connected"))
	}
	var count int64
	if err := r.db.WithContext(ctx).Table("tbl_user").Where("id = ?", id).Count(&count).Error; err != nil {
		return false, dbError(err)
	}
	return count > 0, nil
}
