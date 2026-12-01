package domain

import "context"

type MediaRelation struct {
	Type          string `json:"type"`
	ID            int    `json:"id"`
	Title         string `json:"title"`
	Role          string `json:"role"`
	CoverImage    string `json:"coverImage,omitempty"`
	Format        string `json:"format,omitempty"`
	Status        string `json:"status,omitempty"`
	TotalEpisodes int    `json:"totalEpisodes,omitempty"`
	TotalChapters int    `json:"totalChapters,omitempty"`
}

type Anime struct {
	AnimeID           string          `json:"animeId"`
	Title             string          `json:"title"`
	AlternativeTitles []string        `json:"alternativeTitles"`
	Description       string          `json:"description"`
	CoverImage        string          `json:"coverImage"`
	Banner            string          `json:"banner"`
	Genres            []string        `json:"genres"`
	Status            string          `json:"status"`
	TotalEpisodes     int             `json:"totalEpisodes"`
	Duration          int             `json:"duration,omitempty"`
	AverageScore      int             `json:"averageScore"`
	Popularity        int             `json:"popularity"`
	Season            string          `json:"season"`
	Year              int             `json:"year"`
	Studios           []string        `json:"studios"`
	Format            string          `json:"format"`
	IsAdult           bool            `json:"isAdult"`
	IsBookmarked      bool            `json:"isBookmarked,omitempty"`
	Relations         []MediaRelation `json:"relations,omitempty"`
}
type Page[T any] struct {
	Items           []T  `json:"items"`
	Page            int  `json:"page"`
	Limit           int  `json:"limit"`
	Total           int  `json:"total,omitempty"`
	TotalPages      int  `json:"totalPages,omitempty"`
	TotalIsEstimate bool `json:"totalIsEstimate"`
	HasNextPage     bool `json:"hasNextPage"`
}
type ListQuery struct {
	Keyword      string
	Page         int
	Limit        int
	Sort         string
	IncludeAdult bool
	Studios      []string
	Status       string
	Genres       []string
	Country      string
	Year         int
	Season       string
}

type Studio struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	IsAnimationStudio bool   `json:"isAnimationStudio"`
	TotalAnime        int    `json:"totalAnime"`
}

type StudioQuery struct {
	Keyword string
	Page    int
	Limit   int
}

type MetadataProvider interface {
	List(context.Context, ListQuery) (Page[Anime], error)
	Detail(context.Context, string) (*Anime, error)
	Studios(context.Context, StudioQuery) (Page[Studio], error)
}
