package domain

import "context"

const (
	StreamStatusReady       = "ready"
	StreamStatusOnDemand    = "on_demand"
	StreamStatusUnavailable = "unavailable"
)

type Moviegat struct {
	MovieID           string   `json:"movieId"`
	MediaType         string   `json:"mediaType,omitempty"` // "movie" or "tv"
	IMDBID            string   `json:"imdbId,omitempty"`
	Title             string   `json:"title"`
	OriginalTitle     string   `json:"originalTitle,omitempty"`
	AlternativeTitles []string `json:"alternativeTitles"`
	Description       string   `json:"description"`
	CoverImage        string   `json:"coverImage"`
	Banner            string   `json:"banner"`
	Genres            []string `json:"genres"`
	Status            string   `json:"status"`
	ReleaseDate       string   `json:"releaseDate,omitempty"`
	DurationMinutes   int      `json:"durationMinutes"`
	TotalSeasons      int      `json:"totalSeasons,omitempty"`
	TotalEpisodes     int      `json:"totalEpisodes,omitempty"`
	AverageScore      int      `json:"averageScore"`
	Popularity        int      `json:"popularity"`
	Year              int      `json:"year"`
	Studios           []string `json:"studios"`
	Countries         []string `json:"countries,omitempty"`
	Country           string   `json:"country,omitempty"`
	OriginalLanguage  string   `json:"originalLanguage,omitempty"`
	TrailerURL        string   `json:"trailerUrl,omitempty"`
	HasStream         bool     `json:"hasStream"`
	StreamStatus      string   `json:"streamStatus,omitempty"`
	IsAdult           bool     `json:"isAdult"`
}

type MoviegatEpisode struct {
	MovieID         string `json:"movieId"`
	Season          int    `json:"season"`
	Episode         int    `json:"episode"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	Thumbnail       string `json:"thumbnail"`
	DurationMinutes int    `json:"durationMinutes,omitempty"`
	AiredAt         string `json:"airedAt,omitempty"`
	HasStream       bool   `json:"hasStream"`
	StreamStatus    string `json:"streamStatus,omitempty"`
}

type MoviegatQuery struct {
	Keyword      string
	MediaType    string // "", "movie", "tv"
	Region       string // "", "id", "asia", "global", "kdrama"
	Country      string // ISO 3166-1 alpha-2, e.g. "ID", "KR", "JP", "US"
	Genres       []string
	Year         int
	Sort         string // "popularity", "trending", "recent", "score"
	Page         int
	Limit        int
	IncludeAdult bool
}

type MoviegatQualitySource struct {
	URL     string `json:"url"`
	Referer string `json:"referer,omitempty"`
	Audio   string `json:"audio,omitempty"`
	HLS     bool   `json:"hls,omitempty"`
}

type MoviegatStreamRecord struct {
	MovieID        string                           `json:"movieId"`
	Season         int                              `json:"season,omitempty"`
	Episode        int                              `json:"episode,omitempty"`
	StreamURL      string                           `json:"streamUrl"`
	Quality        string                           `json:"quality"`
	QualityStreams map[string]MoviegatQualitySource `json:"qualityStreams,omitempty"`
	Subtitles      []Subtitle                       `json:"subtitles,omitempty"`
	Referer        string                           `json:"referer,omitempty"`
	ExpiresAt      string                           `json:"expiresAt,omitempty"`
}

type MoviegatCatalogProvider interface {
	List(ctx context.Context, q MoviegatQuery) (Page[Moviegat], error)
	Detail(ctx context.Context, id string) (*Moviegat, error)
	DetailTV(ctx context.Context, id string) (*Moviegat, error)
	TVEpisodes(ctx context.Context, seriesID string, season int) ([]MoviegatEpisode, error)
	Genres(ctx context.Context) ([]string, error)
}

type MoviegatStreamRepository interface {
	GetMoviegatStream(ctx context.Context, movieID string) (*MoviegatStreamRecord, error)
	HasMoviegatStream(ctx context.Context, movieID string) (bool, error)
	ListMoviegatStreamIDs(ctx context.Context, movieIDs []string) (map[string]bool, error)
	SaveMoviegatStream(ctx context.Context, rec *MoviegatStreamRecord) error

	GetMoviegatSeriesStream(ctx context.Context, seriesID string, season, episode int) (*MoviegatStreamRecord, error)
	HasMoviegatSeriesStream(ctx context.Context, seriesID string) (bool, error)
	ListMoviegatSeriesStreamIDs(ctx context.Context, seriesIDs []string) (map[string]bool, error)
	ListMoviegatSeriesStreamEpisodes(ctx context.Context, seriesID string, season int) (map[int]bool, error)
	SaveMoviegatSeriesStream(ctx context.Context, rec *MoviegatStreamRecord) error
}

type MoviegatStreamResolver interface {
	ResolveMovieStream(ctx context.Context, movie *Moviegat) (*MoviegatStreamRecord, error)
	ResolveSeriesStream(ctx context.Context, series *Moviegat, season, episode int) (*MoviegatStreamRecord, error)
}
