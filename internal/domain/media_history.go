package domain

import (
	"context"
	"time"
)

type NovelHistory struct {
	NovelID       string    `json:"novelId"`
	ChapterNumber int       `json:"chapterNumber"`
	Progress      float64   `json:"progress"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type NovelBookmark struct {
	NovelID   string    `json:"novelId"`
	CreatedAt time.Time `json:"createdAt"`
}

type NovelBookmarkStatus struct {
	NovelID      string `json:"novelId"`
	IsBookmarked bool   `json:"bookmarked"`
}

type MoviegatHistory struct {
	MovieID         string    `json:"movieId"`
	MediaType       string    `json:"mediaType"`
	Season          int       `json:"season"`
	Episode         int       `json:"episode"`
	PositionSeconds int       `json:"positionSeconds"`
	DurationSeconds int       `json:"durationSeconds"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type MoviegatBookmark struct {
	MovieID   string    `json:"movieId"`
	MediaType string    `json:"mediaType"`
	CreatedAt time.Time `json:"createdAt"`
}

type MoviegatBookmarkStatus struct {
	MovieID      string `json:"movieId"`
	IsBookmarked bool   `json:"bookmarked"`
}

type NovelHistoryRepository interface {
	NovelHistoryList(ctx context.Context, user, novelID string, page, limit int, includeAdult bool) (Page[NovelHistory], error)
	NovelHistorySave(ctx context.Context, user string, item NovelHistory, isAdult bool) error
	NovelHistoryBulkSave(ctx context.Context, user string, items []NovelHistory, adultMap map[string]bool) error
	NovelHistoryDelete(ctx context.Context, user, novelID string) error
	NovelBookmarkAdd(ctx context.Context, user, novelID string, isAdult bool) error
	NovelBookmarkDelete(ctx context.Context, user, novelID string) error
	NovelBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (Page[NovelBookmark], error)
	NovelIsBookmarked(ctx context.Context, user, novelID string) (bool, error)
}

type MoviegatHistoryRepository interface {
	MoviegatHistoryList(ctx context.Context, user, movieID string, page, limit int, includeAdult bool) (Page[MoviegatHistory], error)
	MoviegatHistorySave(ctx context.Context, user string, item MoviegatHistory, isAdult bool) error
	MoviegatHistoryBulkSave(ctx context.Context, user string, items []MoviegatHistory, adultMap map[string]bool) error
	MoviegatHistoryDelete(ctx context.Context, user, movieID string) error
	MoviegatBookmarkAdd(ctx context.Context, user, movieID, mediaType string, isAdult bool) error
	MoviegatBookmarkDelete(ctx context.Context, user, movieID string) error
	MoviegatBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (Page[MoviegatBookmark], error)
	MoviegatIsBookmarked(ctx context.Context, user, movieID string) (bool, error)
}
