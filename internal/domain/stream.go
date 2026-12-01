package domain

import (
	"context"
	"time"
)

const PlaybackRefreshWindow = 15 * time.Minute

type PlaybackRequest struct {
	AnimeID  string `json:"animeId"`
	Episode  int    `json:"episode"`
	Quality  string `json:"quality"`
	Subtitle string `json:"subtitle"`
}
type Stream struct {
	URL       string `json:"url"`
	Quality   string `json:"quality"`
	Format    string `json:"format,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}
type Subtitle struct {
	Language string `json:"language"`
	URL      string `json:"url"`
	Referer  string `json:"referer,omitempty"`
}
type PlaybackProvider interface {
	Stream(context.Context, PlaybackRequest) (*Stream, error)
	Qualities(context.Context, PlaybackRequest) ([]string, error)
	Subtitles(context.Context, PlaybackRequest) ([]Subtitle, error)
}
type DownloadProvider interface {
	Start(context.Context, string, PlaybackRequest) (*DownloadJob, error)
}
type DownloadJob struct {
	JobID   string `json:"jobId"`
	Status  string `json:"status"`
	AnimeID string `json:"animeId"`
	Episode int    `json:"episode"`
}
