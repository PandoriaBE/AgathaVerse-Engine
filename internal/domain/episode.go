package domain

import "context"

type Episode struct {
	AnimeID         string `json:"animeId"`
	Episode         int    `json:"episode"`
	Title           string `json:"title"`
	Thumbnail       string `json:"thumbnail"`
	Site            string `json:"site,omitempty"`
	ExternalURL     string `json:"externalUrl,omitempty"`
	DurationSeconds int    `json:"durationSeconds,omitempty"`
	AiredAt         string `json:"airedAt,omitempty"`
}
type EpisodeProvider interface {
	Episodes(context.Context, string) ([]Episode, error)
}
