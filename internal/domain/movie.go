package domain

import "context"

type Movie struct {
	MovieID           string          `json:"movieId"`
	Title             string          `json:"title"`
	AlternativeTitles []string        `json:"alternativeTitles"`
	Description       string          `json:"description"`
	CoverImage        string          `json:"coverImage"`
	Banner            string          `json:"banner"`
	Genres            []string        `json:"genres"`
	Status            string          `json:"status"`
	DurationMinutes   int             `json:"durationMinutes"`
	AverageScore      int             `json:"averageScore"`
	Popularity        int             `json:"popularity"`
	Year              int             `json:"year"`
	Studios           []string        `json:"studios"`
	Format            string          `json:"format"`
	Country           string          `json:"country,omitempty"`
	IsAdult           bool            `json:"isAdult"`
	Relations         []MediaRelation `json:"relations,omitempty"`
}

type MovieQuery struct {
	Keyword      string
	Page         int
	Limit        int
	Sort         string
	Genres       []string
	Status       string
	Studios      []string
	Country      string
	IncludeAdult bool
}

type MovieProvider interface {
	List(ctx context.Context, q MovieQuery) (Page[Movie], error)
	Detail(ctx context.Context, id string) (*Movie, error)
	Playback(ctx context.Context, req PlaybackRequest) (*Stream, []string, []Subtitle, error)
}
