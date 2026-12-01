package domain

import "context"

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
	SkipCache     bool     `json:"-"`
}

type NovelChapterInput struct {
	ChapterNumber int      `json:"chapterNumber"`
	Title         string   `json:"title"`
	Paragraphs    []string `json:"paragraphs"`
}

type NovelQuery struct {
	Keyword      string
	Page         int
	Limit        int
	Sort         string
	IncludeAdult bool
	Genres       []string
	Status       string
	Authors      []string
	Country      string
	Format       string
	Formats      []string
}

type NovelRepository interface {
	GetChapter(ctx context.Context, novelID string, chapterNumber int, language string) (*ChapterContent, error)
	SaveChapter(ctx context.Context, content *ChapterContent) error
	SaveChapters(ctx context.Context, contents []ChapterContent) error
}

type NovelProvider interface {
	List(ctx context.Context, q NovelQuery) (Page[Novel], error)
	Detail(ctx context.Context, id string) (*Novel, error)
	Chapters(ctx context.Context, id string, language string) ([]NovelChapter, error)
	Chapter(ctx context.Context, id string, chapterNumber int, language string) (*ChapterContent, error)
	SaveChapter(ctx context.Context, content *ChapterContent) error
	SaveChapters(ctx context.Context, contents []ChapterContent) error
}
