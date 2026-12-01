package domain

import (
	"context"
	"time"
)

type History struct {
	AnimeID         string    `json:"animeId"`
	Episode         int       `json:"episode"`
	PositionSeconds int       `json:"positionSeconds"`
	DurationSeconds int       `json:"durationSeconds"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type Bookmark struct {
	AnimeID   string    `json:"animeId"`
	CreatedAt time.Time `json:"createdAt"`
}

type BookmarkStatus struct {
	AnimeID      string `json:"animeId"`
	IsBookmarked bool   `json:"bookmarked"`
}

type HistoryRepository interface {
	List(ctx context.Context, user string, animeID string, page int, limit int, includeAdult bool) (Page[History], error)
	Save(ctx context.Context, user string, history History, isAdult bool) error
	Delete(context.Context, string, string) error
	DownloadStatus(context.Context, string, string) (*DownloadJob, error)
	BookmarkAdd(ctx context.Context, user string, animeID string, isAdult bool) error
	BookmarkDelete(ctx context.Context, user string, animeID string) error
	BookmarkList(ctx context.Context, user string, page int, limit int, includeAdult bool) (Page[Bookmark], error)
	IsBookmarked(ctx context.Context, user string, animeID string) (bool, error)
	CreateUser(ctx context.Context, id, displayName string) error
}
type Cache interface {
	Get(context.Context, string, any) bool
	Set(context.Context, string, any)
}
