package response

import (
	"fmt"
	"micro_anime/internal/domain"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const maxImageRawURLCacheEntries = 10000

var (
	imageBaseURL          atomic.Pointer[string]
	imageRawURLCache      sync.Map
	imageRawURLCacheCount atomic.Int64
)

func SetImageBaseURL(url string) {
	trimmed := strings.TrimRight(url, "/")
	imageBaseURL.Store(&trimmed)
}

func getImageBaseURL() string {
	if p := imageBaseURL.Load(); p != nil && *p != "" {
		return *p
	}
	return "https://pandoria.web.id"
}

func CacheImageRawURL(key, rawURL string) {
	if key == "" || rawURL == "" {
		return
	}
	if _, loaded := imageRawURLCache.LoadOrStore(key, rawURL); loaded {
		imageRawURLCache.Store(key, rawURL)
		return
	}
	if imageRawURLCacheCount.Add(1) > maxImageRawURLCacheEntries {
		imageRawURLCache.Range(func(k, _ any) bool {
			if k != key {
				imageRawURLCache.Delete(k)
				imageRawURLCacheCount.Add(-1)
			}
			return imageRawURLCacheCount.Load() > maxImageRawURLCacheEntries/2
		})
	}
}

func GetImageRawURL(key string) (string, bool) {
	v, ok := imageRawURLCache.Load(key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func formatImageURL(kind, id, asset, original string) string {
	if original == "" {
		return ""
	}
	base := getImageBaseURL()
	prefix := base + "/images/"
	if strings.HasPrefix(original, prefix) {
		return original
	}
	if kind == "episodes" {
		CacheImageRawURL(fmt.Sprintf("episodes:%s:%s", id, strings.TrimSuffix(asset, ".jpg")), original)
		return fmt.Sprintf("%s/images/episodes/%s/%s", base, id, asset)
	}
	assetName := strings.TrimSuffix(asset, ".jpg")
	CacheImageRawURL(fmt.Sprintf("%s:%s:%s", kind, id, assetName), original)
	return fmt.Sprintf("%s/images/%s/%s/%s", base, kind, id, asset)
}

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

// Wire DTOs keep the public contract independent from domain storage fields.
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
type Stream struct {
	URL       string `json:"url"`
	Quality   string `json:"quality"`
	Format    string `json:"format,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}
type Subtitle struct {
	Language string `json:"language"`
	URL      string `json:"url"`
}
type DownloadJob struct {
	JobID   string `json:"jobId"`
	Status  string `json:"status"`
	AnimeID string `json:"animeId"`
	Episode int    `json:"episode"`
}
type Novel struct {
	NovelID           string          `json:"novelId"`
	Title             string          `json:"title"`
	AlternativeTitles []string        `json:"alternativeTitles"`
	Description       string          `json:"description"`
	CoverImage        string          `json:"coverImage"`
	Banner            string          `json:"banner"`
	Genres            []string        `json:"genres"`
	Status            string          `json:"status"`
	TotalChapters     int             `json:"totalChapters"`
	AverageScore      int             `json:"averageScore"`
	Popularity        int             `json:"popularity"`
	Year              int             `json:"year"`
	Authors           []string        `json:"authors"`
	Format            string          `json:"format"`
	Country           string          `json:"country,omitempty"`
	IsAdult           bool            `json:"isAdult"`
	Relations         []MediaRelation `json:"relations,omitempty"`
}
type NovelChapter struct {
	NovelID       string `json:"novelId"`
	ChapterNumber int    `json:"chapterNumber"`
	Title         string `json:"title"`
	Language      string `json:"language"`
	ReleaseDate   string `json:"releaseDate,omitempty"`
}
type ChapterContent struct {
	NovelID       string   `json:"novelId"`
	ChapterNumber int      `json:"chapterNumber"`
	Title         string   `json:"title"`
	Language      string   `json:"language"`
	Paragraphs    []string `json:"paragraphs"`
}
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
type Moviegat struct {
	MovieID           string   `json:"movieId"`
	MediaType         string   `json:"mediaType,omitempty"`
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
type HeroMeta struct {
	CutoutURL     string  `json:"cutoutUrl"`
	CutoutWidth   int     `json:"cutoutWidth"`
	CutoutHeight  int     `json:"cutoutHeight"`
	DominantColor string  `json:"dominantColor"`
	QualityScore  float64 `json:"qualityScore"`
}
type HeroAnimeItem struct {
	Anime
	Hero HeroMeta `json:"hero"`
}
type HeroMoviegatItem struct {
	Moviegat
	Hero HeroMeta `json:"hero"`
}
type HeroNovelItem struct {
	Novel
	Hero HeroMeta `json:"hero"`
}
type HeroFeaturedResponse struct {
	Category string `json:"category"`
	Items    any    `json:"items"`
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

func toRelations(rels []domain.MediaRelation) []MediaRelation {
	var out []MediaRelation
	for _, r := range rels {
		out = append(out, MediaRelation{
			Type:          r.Type,
			ID:            r.ID,
			Title:         r.Title,
			Role:          r.Role,
			CoverImage:    formatImageURL("media", strconv.Itoa(r.ID), "cover.jpg", r.CoverImage),
			Format:        r.Format,
			Status:        r.Status,
			TotalEpisodes: r.TotalEpisodes,
			TotalChapters: r.TotalChapters,
		})
	}
	return out
}

func anime(a domain.Anime) Anime {
	return Anime{
		AnimeID:           a.AnimeID,
		Title:             a.Title,
		AlternativeTitles: a.AlternativeTitles,
		Description:       a.Description,
		CoverImage:        formatImageURL("anime", a.AnimeID, "cover.jpg", a.CoverImage),
		Banner:            formatImageURL("anime", a.AnimeID, "banner.jpg", a.Banner),
		Genres:            a.Genres,
		Status:            a.Status,
		TotalEpisodes:     a.TotalEpisodes,
		Duration:          a.Duration,
		AverageScore:      a.AverageScore,
		Popularity:        a.Popularity,
		Season:            a.Season,
		Year:              a.Year,
		Studios:           a.Studios,
		Format:            a.Format,
		IsAdult:           a.IsAdult,
		IsBookmarked:      a.IsBookmarked,
		Relations:         toRelations(a.Relations),
	}
}
func episode(e domain.Episode) Episode {
	return Episode{
		AnimeID:         e.AnimeID,
		Episode:         e.Episode,
		Title:           e.Title,
		Thumbnail:       formatImageURL("episodes", e.AnimeID, fmt.Sprintf("%d.jpg", e.Episode), e.Thumbnail),
		DurationSeconds: e.DurationSeconds,
		AiredAt:         e.AiredAt,
	}
}
func novel(n domain.Novel) Novel {
	return Novel{
		NovelID:           n.NovelID,
		Title:             n.Title,
		AlternativeTitles: n.AlternativeTitles,
		Description:       n.Description,
		CoverImage:        formatImageURL("novel", n.NovelID, "cover.jpg", n.CoverImage),
		Banner:            formatImageURL("novel", n.NovelID, "banner.jpg", n.Banner),
		Genres:            n.Genres,
		Status:            n.Status,
		TotalChapters:     n.TotalChapters,
		AverageScore:      n.AverageScore,
		Popularity:        n.Popularity,
		Year:              n.Year,
		Authors:           n.Authors,
		Format:            n.Format,
		Country:           n.Country,
		IsAdult:           n.IsAdult,
		Relations:         toRelations(n.Relations),
	}
}
func movie(m domain.Movie) Movie {
	return Movie{
		MovieID:           m.MovieID,
		Title:             m.Title,
		AlternativeTitles: m.AlternativeTitles,
		Description:       m.Description,
		CoverImage:        formatImageURL("movie", m.MovieID, "cover.jpg", m.CoverImage),
		Banner:            formatImageURL("movie", m.MovieID, "banner.jpg", m.Banner),
		Genres:            m.Genres,
		Status:            m.Status,
		DurationMinutes:   m.DurationMinutes,
		AverageScore:      m.AverageScore,
		Popularity:        m.Popularity,
		Year:              m.Year,
		Studios:           m.Studios,
		Format:            m.Format,
		Country:           m.Country,
		IsAdult:           m.IsAdult,
		Relations:         toRelations(m.Relations),
	}
}
// hasNonLatinLetter reports whether s contains a letter outside the Latin script
// (e.g. Japanese, Korean, Chinese, Thai), which the FE should not display.
func hasNonLatinLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

func latinOnly(s string) string {
	if hasNonLatinLetter(s) {
		return ""
	}
	return s
}

func latinTitles(titles []string) []string {
	out := make([]string, 0, len(titles))
	for _, t := range titles {
		if !hasNonLatinLetter(t) {
			out = append(out, t)
		}
	}
	return out
}

func moviegat(m domain.Moviegat) Moviegat {
	return Moviegat{
		MovieID:           m.MovieID,
		MediaType:         m.MediaType,
		IMDBID:            m.IMDBID,
		Title:             m.Title,
		OriginalTitle:     latinOnly(m.OriginalTitle),
		AlternativeTitles: latinTitles(m.AlternativeTitles),
		Description:       m.Description,
		CoverImage:        formatImageURL("moviegat", m.MovieID, "cover.jpg", m.CoverImage),
		Banner:            formatImageURL("moviegat", m.MovieID, "banner.jpg", m.Banner),
		Genres:            m.Genres,
		Status:            m.Status,
		ReleaseDate:       m.ReleaseDate,
		DurationMinutes:   m.DurationMinutes,
		TotalSeasons:      m.TotalSeasons,
		TotalEpisodes:     m.TotalEpisodes,
		AverageScore:      m.AverageScore,
		Popularity:        m.Popularity,
		Year:              m.Year,
		Studios:           m.Studios,
		Countries:         m.Countries,
		Country:           m.Country,
		OriginalLanguage:  m.OriginalLanguage,
		TrailerURL:        m.TrailerURL,
		HasStream:         m.HasStream,
		StreamStatus:      m.StreamStatus,
		IsAdult:           m.IsAdult,
	}
}
func moviegatEpisode(e domain.MoviegatEpisode) MoviegatEpisode {
	thumb := ""
	if e.Thumbnail != "" {
		base := getImageBaseURL()
		CacheImageRawURL(fmt.Sprintf("moviegat-ep:%s:%d:%d", e.MovieID, e.Season, e.Episode), e.Thumbnail)
		thumb = fmt.Sprintf("%s/images/moviegat-ep/%s/%d/%d.jpg", base, e.MovieID, e.Season, e.Episode)
	}
	return MoviegatEpisode{
		MovieID:         e.MovieID,
		Season:          e.Season,
		Episode:         e.Episode,
		Title:           e.Title,
		Description:     e.Description,
		Thumbnail:       thumb,
		DurationMinutes: e.DurationMinutes,
		AiredAt:         e.AiredAt,
		HasStream:       e.HasStream,
		StreamStatus:    e.StreamStatus,
	}
}
func Data(value any) any {
	switch v := value.(type) {
	case *domain.Moviegat:
		if v == nil {
			return nil
		}
		return moviegat(*v)
	case domain.Page[domain.Moviegat]:
		out := Page[Moviegat]{Items: []Moviegat{}, Page: v.Page, Limit: v.Limit, Total: v.Total, TotalPages: v.TotalPages, TotalIsEstimate: v.TotalIsEstimate, HasNextPage: v.HasNextPage}
		for _, m := range v.Items {
			out.Items = append(out.Items, moviegat(m))
		}
		return out
	case []domain.MoviegatEpisode:
		out := make([]MoviegatEpisode, 0, len(v))
		for _, e := range v {
			out = append(out, moviegatEpisode(e))
		}
		return out
	case *domain.Movie:
		if v == nil {
			return nil
		}
		return movie(*v)
	case domain.Page[domain.Movie]:
		out := Page[Movie]{Items: []Movie{}, Page: v.Page, Limit: v.Limit, Total: v.Total, TotalPages: v.TotalPages, TotalIsEstimate: v.TotalIsEstimate, HasNextPage: v.HasNextPage}
		for _, m := range v.Items {
			out.Items = append(out.Items, movie(m))
		}
		return out
	case *domain.Novel:
		if v == nil {
			return nil
		}
		return novel(*v)
	case domain.Page[domain.Novel]:
		out := Page[Novel]{Items: []Novel{}, Page: v.Page, Limit: v.Limit, Total: v.Total, TotalPages: v.TotalPages, TotalIsEstimate: v.TotalIsEstimate, HasNextPage: v.HasNextPage}
		for _, n := range v.Items {
			out.Items = append(out.Items, novel(n))
		}
		return out
	case []domain.NovelChapter:
		out := []NovelChapter{}
		for _, c := range v {
			out = append(out, NovelChapter{c.NovelID, c.ChapterNumber, c.Title, c.Language, c.ReleaseDate})
		}
		return out
	case *domain.ChapterContent:
		if v == nil {
			return nil
		}
		return ChapterContent{v.NovelID, v.ChapterNumber, v.Title, v.Language, v.Paragraphs}
	case *domain.Anime:
		if v == nil {
			return nil
		}
		return anime(*v)
	case domain.Anime:
		return anime(v)
	case domain.Page[domain.Anime]:
		out := Page[Anime]{
			Items:           []Anime{},
			Page:            v.Page,
			Limit:           v.Limit,
			Total:           v.Total,
			TotalPages:      v.TotalPages,
			TotalIsEstimate: v.TotalIsEstimate,
			HasNextPage:     v.HasNextPage,
		}
		for _, a := range v.Items {
			out.Items = append(out.Items, anime(a))
		}
		return out
	case domain.Page[domain.Studio]:
		out := Page[domain.Studio]{
			Items:           v.Items,
			Page:            v.Page,
			Limit:           v.Limit,
			Total:           v.Total,
			TotalPages:      v.TotalPages,
			TotalIsEstimate: v.TotalIsEstimate,
			HasNextPage:     v.HasNextPage,
		}
		if out.Items == nil {
			out.Items = []domain.Studio{}
		}
		return out
	case *domain.Episode:
		if v == nil {
			return nil
		}
		return episode(*v)
	case domain.Episode:
		return episode(v)
	case domain.Page[domain.Episode]:
		out := Page[Episode]{Items: []Episode{}, Page: v.Page, Limit: v.Limit, HasNextPage: v.HasNextPage}
		for _, e := range v.Items {
			out.Items = append(out.Items, episode(e))
		}
		return out
	case domain.Page[domain.History]:
		out := Page[History]{Items: []History{}, Page: v.Page, Limit: v.Limit, HasNextPage: v.HasNextPage}
		for _, h := range v.Items {
			out.Items = append(out.Items, History{h.AnimeID, h.Episode, h.PositionSeconds, h.DurationSeconds, h.UpdatedAt})
		}
		return out
	case domain.Bookmark:
		return Bookmark{AnimeID: v.AnimeID, CreatedAt: v.CreatedAt}
	case domain.Page[domain.Bookmark]:
		out := Page[Bookmark]{Items: []Bookmark{}, Page: v.Page, Limit: v.Limit, HasNextPage: v.HasNextPage}
		for _, b := range v.Items {
			out.Items = append(out.Items, Bookmark{AnimeID: b.AnimeID, CreatedAt: b.CreatedAt})
		}
		return out
	case *domain.Stream:
		if v == nil {
			return nil
		}
		return Stream{URL: v.URL, Quality: v.Quality, Format: v.Format, ExpiresAt: v.ExpiresAt}
	case []domain.Subtitle:
		out := []Subtitle{}
		for _, s := range v {
			out = append(out, Subtitle{s.Language, s.URL})
		}
		return out
	case *domain.DownloadJob:
		if v == nil {
			return nil
		}
		return DownloadJob{v.JobID, v.Status, v.AnimeID, v.Episode}
	case domain.HeroFeaturedResult:
		toMeta := func(m domain.HeroMeta) HeroMeta {
			return HeroMeta{
				CutoutURL:     m.CutoutURL,
				CutoutWidth:   m.CutoutWidth,
				CutoutHeight:  m.CutoutHeight,
				DominantColor: m.DominantColor,
				QualityScore:  m.QualityScore,
			}
		}
		switch v.Category {
		case "anime":
			items := make([]HeroAnimeItem, 0, len(v.Anime))
			for _, it := range v.Anime {
				items = append(items, HeroAnimeItem{Anime: anime(it.Anime), Hero: toMeta(it.Hero)})
			}
			return HeroFeaturedResponse{Category: v.Category, Items: items}
		case "movie", "kdrama":
			items := make([]HeroMoviegatItem, 0, len(v.Moviegat))
			for _, it := range v.Moviegat {
				items = append(items, HeroMoviegatItem{Moviegat: moviegat(it.Moviegat), Hero: toMeta(it.Hero)})
			}
			return HeroFeaturedResponse{Category: v.Category, Items: items}
		case "novel":
			items := make([]HeroNovelItem, 0, len(v.Novel))
			for _, it := range v.Novel {
				items = append(items, HeroNovelItem{Novel: novel(it.Novel), Hero: toMeta(it.Hero)})
			}
			return HeroFeaturedResponse{Category: v.Category, Items: items}
		default:
			return HeroFeaturedResponse{Category: v.Category, Items: []any{}}
		}
	default:
		return value
	}
}
