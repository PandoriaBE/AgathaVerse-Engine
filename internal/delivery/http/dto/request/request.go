package request

type Pagination struct {
	Page         int  `json:"page" validate:"omitempty,min=1,max=100000"`
	Limit        int  `json:"limit" validate:"omitempty,min=1,max=100"`
	IncludeAdult bool `json:"includeAdult" validate:"omitempty"`
}

func (p *Pagination) Defaults() {
	if p.Page == 0 {
		p.Page = 1
	}
	if p.Limit == 0 {
		p.Limit = 20
	}
}

type Search struct {
	Pagination
	Keyword string   `json:"keyword" validate:"omitempty,max=200"`
	Studios []string `json:"studios,omitempty"`
	Status  string   `json:"status,omitempty"`
	Genres  []string `json:"genres,omitempty"`
	Country string   `json:"country,omitempty" validate:"omitempty,max=10"`
	Sort    string   `json:"sort,omitempty" validate:"omitempty,oneof=popularity trending recent score"`
	Year    int      `json:"year,omitempty" validate:"omitempty,min=1900,max=2100"`
	Season  string   `json:"season,omitempty" validate:"omitempty,oneof=WINTER SPRING SUMMER FALL winter spring summer fall"`
}

type Studios struct {
	Pagination
	Keyword string `json:"keyword,omitempty" validate:"omitempty,max=100"`
}
type Detail struct {
	AnimeID string `json:"animeId" validate:"required,max=10"`
}
type Episodes struct {
	Pagination
	AnimeID string `json:"animeId" validate:"required,max=10"`
	Order   string `json:"order,omitempty" validate:"omitempty,oneof=asc desc"`
}
type HistoryList struct {
	Pagination
	AnimeID string `json:"animeId,omitempty" validate:"omitempty,max=10"`
}
type Bookmark struct {
	AnimeID string `json:"animeId" validate:"required,max=10"`
}
type AuthSession struct {
	UserID      string `json:"userId,omitempty" validate:"omitempty,uuid"`
	DisplayName string `json:"displayName,omitempty" validate:"omitempty,max=100"`
}

type Register struct {
	Username    string `json:"username" validate:"required,min=5,max=30"`
	Email       string `json:"email" validate:"required,email,max=255"`
	Password    string `json:"password" validate:"required,min=6,max=100"`
	Language    string `json:"language,omitempty" validate:"omitempty,max=10"`
	GuestUserID string `json:"guestUserId,omitempty" validate:"omitempty,uuid"`
}

type Login struct {
	Identifier  string `json:"identifier" validate:"required,min=3,max=255"`
	Password    string `json:"password" validate:"required,min=1,max=100"`
	GuestUserID string `json:"guestUserId,omitempty" validate:"omitempty,uuid"`
}
type Episode struct {
	AnimeID string `json:"animeId" validate:"required,max=10"`
	Episode int    `json:"episode" validate:"required,min=1,max=100000"`
}
type Playback struct {
	AnimeID  string `json:"animeId" validate:"required,max=10"`
	Episode  int    `json:"episode" validate:"required,min=1,max=100000"`
	Quality  string `json:"quality" validate:"omitempty,oneof=auto 144p 240p 360p 480p 540p 720p 800p 1080p 1440p 2160p"`
	Subtitle string `json:"subtitle" validate:"omitempty,max=16,alphanum"`
}
type SaveHistory struct {
	AnimeID         string `json:"animeId" validate:"required,max=10"`
	Episode         int    `json:"episode" validate:"required,min=1,max=100000"`
	PositionSeconds int    `json:"positionSeconds" validate:"min=0,max=86400"`
	DurationSeconds int    `json:"durationSeconds" validate:"required,min=1,max=86400"`
}
type BulkSaveHistory struct {
	Items []SaveHistory `json:"items" validate:"required,min=1,max=100,dive"`
}
type DownloadStatus struct {
	JobID string `json:"jobId" validate:"required,uuid"`
}

type NovelSearch struct {
	Pagination
	Keyword string   `json:"keyword" validate:"omitempty,max=200"`
	Genres  []string `json:"genres,omitempty"`
	Status  string   `json:"status,omitempty"`
	Authors []string `json:"authors,omitempty"`
	Country string   `json:"country,omitempty"`
	Format  string   `json:"format,omitempty" validate:"omitempty,oneof=NOVEL MANGA MANHWA MANHUA WEB_NOVEL LIGHT_NOVEL"`
	Formats []string `json:"formats,omitempty"`
	Sort    string   `json:"sort,omitempty" validate:"omitempty,oneof=popularity trending recent score"`
}
type NovelDetail struct {
	NovelID string `json:"novelId" validate:"required,max=10"`
}
type NovelChapters struct {
	Pagination
	NovelID  string `json:"novelId" validate:"required,max=10"`
	Language string `json:"language" validate:"omitempty,oneof=id en"`
	Order    string `json:"order" validate:"omitempty,oneof=asc desc"`
}
type NovelReadChapter struct {
	NovelID       string `json:"novelId" validate:"required,max=10"`
	ChapterNumber int    `json:"chapterNumber" validate:"required,min=1,max=100000"`
	Language      string `json:"language" validate:"omitempty,oneof=id en"`
}
type NovelChapterSave struct {
	NovelID       string   `json:"novelId" validate:"required,max=10"`
	ChapterNumber int      `json:"chapterNumber" validate:"required,min=1,max=100000"`
	Language      string   `json:"language" validate:"required,oneof=id en"`
	Title         string   `json:"title" validate:"required,max=500"`
	Paragraphs    []string `json:"paragraphs" validate:"required,min=1"`
}
type NovelChapterBatchItem struct {
	ChapterNumber int      `json:"chapterNumber" validate:"required,min=1,max=100000"`
	Title         string   `json:"title" validate:"required,max=500"`
	Paragraphs    []string `json:"paragraphs" validate:"required,min=1"`
}
type NovelChapterBulkSave struct {
	NovelID  string                  `json:"novelId" validate:"required,max=10"`
	Language string                  `json:"language" validate:"required,oneof=id en"`
	Chapters []NovelChapterBatchItem `json:"chapters" validate:"required,min=1,max=500,dive"`
}

type MovieSearch struct {
	Pagination
	Keyword string   `json:"keyword" validate:"omitempty,max=200"`
	Genres  []string `json:"genres,omitempty"`
	Status  string   `json:"status,omitempty"`
	Studios []string `json:"studios,omitempty"`
}
type MovieDetail struct {
	MovieID string `json:"movieId" validate:"required,max=10"`
}
type MoviePlayback struct {
	MovieID  string `json:"movieId" validate:"required,max=10"`
	Quality  string `json:"quality" validate:"omitempty,oneof=auto 144p 240p 360p 480p 540p 720p 800p 1080p 1440p 2160p"`
	Subtitle string `json:"subtitle" validate:"omitempty,max=16,alphanum"`
}

type MoviegatSearch struct {
	Pagination
	Keyword   string   `json:"keyword" validate:"omitempty,max=200"`
	MediaType string   `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
	Region    string   `json:"region,omitempty" validate:"omitempty,oneof=id asia global kdrama"`
	Country   string   `json:"country,omitempty" validate:"omitempty,max=10"`
	Genres    []string `json:"genres,omitempty"`
	Year      int      `json:"year,omitempty" validate:"omitempty,min=1900,max=2100"`
	Sort      string   `json:"sort,omitempty" validate:"omitempty,oneof=popularity trending recent score"`
}

type MoviegatDetail struct {
	MovieID   string `json:"movieId" validate:"required,max=10"`
	MediaType string `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
}

type MoviegatEpisodes struct {
	MovieID string `json:"movieId" validate:"required,max=10"`
	Season  int    `json:"season,omitempty" validate:"omitempty,min=1,max=1000"`
}

type MoviegatPlayback struct {
	MovieID   string `json:"movieId" validate:"required,max=10"`
	MediaType string `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
	Season    int    `json:"season,omitempty" validate:"omitempty,min=1,max=1000"`
	Episode   int    `json:"episode,omitempty" validate:"omitempty,min=1,max=10000"`
	Quality   string `json:"quality" validate:"omitempty,oneof=auto 144p 240p 360p 480p 540p 720p 800p 1080p 1440p 2160p"`
	Subtitle  string `json:"subtitle" validate:"omitempty,max=16,alphanum"`
}

type MoviegatQualitySource struct {
	URL     string `json:"url" validate:"required,url,max=4096"`
	Referer string `json:"referer,omitempty" validate:"omitempty,url,max=1024"`
	Audio   string `json:"audio,omitempty" validate:"omitempty,url,max=4096"`
}

type MoviegatSubtitleInput struct {
	Language string `json:"language,omitempty" validate:"omitempty,max=32"`
	URL      string `json:"url" validate:"required,url,max=4096"`
	Referer  string `json:"referer,omitempty" validate:"omitempty,url,max=1024"`
}

type MoviegatStreamSave struct {
	MovieID        string                           `json:"movieId" validate:"required,max=10"`
	MediaType      string                           `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
	Season         int                              `json:"season,omitempty" validate:"omitempty,min=1,max=1000"`
	Episode        int                              `json:"episode,omitempty" validate:"omitempty,min=1,max=10000"`
	StreamURL      string                           `json:"streamUrl" validate:"required,url,max=4096"`
	Quality        string                           `json:"quality,omitempty" validate:"omitempty,oneof=144p 240p 360p 480p 540p 720p 800p 1080p 1440p 2160p"`
	QualityStreams map[string]MoviegatQualitySource `json:"qualities,omitempty" validate:"omitempty,dive"`
	Subtitles      []MoviegatSubtitleInput          `json:"subtitles,omitempty" validate:"omitempty,max=20,dive"`
	Referer        string                           `json:"referer,omitempty" validate:"omitempty,url,max=1024"`
	ExpiresAt      string                           `json:"expiresAt,omitempty" validate:"omitempty,max=64"`
}

type ChangePassword struct {
	OldPassword string `json:"oldPassword" validate:"required,min=1,max=100"`
	NewPassword string `json:"newPassword" validate:"required,min=6,max=100"`
}

type ForgotPassword struct {
	Email string `json:"email" validate:"required,email,max=255"`
}

type ResetPassword struct {
	Token       string `json:"token" validate:"required,max=255"`
	NewPassword string `json:"newPassword" validate:"required,min=6,max=100"`
}

type UpdatePreferences struct {
	ShowAdult    *bool  `json:"showAdult" validate:"required"`
	Language     string `json:"language,omitempty" validate:"omitempty,max=10"`
	ConfirmAdult *bool  `json:"confirmAdult,omitempty"`
}

type HeroFeatured struct {
	Category string `json:"category" validate:"required,oneof=anime movie kdrama novel"`
	Limit    int    `json:"limit" validate:"omitempty,min=1,max=20"`
}

func (h *HeroFeatured) Defaults() {
	if h.Limit == 0 {
		h.Limit = 5
	}
}

type NovelHistoryList struct {
	Pagination
	NovelID string `json:"novelId,omitempty" validate:"omitempty,max=10"`
}

type NovelHistorySave struct {
	NovelID       string  `json:"novelId" validate:"required,max=10"`
	ChapterNumber int     `json:"chapterNumber" validate:"required,min=1,max=100000"`
	Progress      float64 `json:"progress" validate:"gte=0,lte=1"`
}

type NovelHistoryBulkSave struct {
	Items []NovelHistorySave `json:"items" validate:"required,min=1,max=100,dive"`
}

type NovelBookmark struct {
	NovelID string `json:"novelId" validate:"required,max=10"`
}

type MoviegatHistoryList struct {
	Pagination
	MovieID string `json:"movieId,omitempty" validate:"omitempty,max=10"`
}

type MoviegatHistorySave struct {
	MovieID         string `json:"movieId" validate:"required,max=10"`
	MediaType       string `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
	Season          int    `json:"season,omitempty" validate:"min=0,max=1000"`
	Episode         int    `json:"episode,omitempty" validate:"min=0,max=100000"`
	PositionSeconds int    `json:"positionSeconds" validate:"min=0,max=86400"`
	DurationSeconds int    `json:"durationSeconds" validate:"required,min=1,max=86400"`
}

type MoviegatHistoryBulkSave struct {
	Items []MoviegatHistorySave `json:"items" validate:"required,min=1,max=100,dive"`
}

type MoviegatBookmark struct {
	MovieID   string `json:"movieId" validate:"required,max=10"`
	MediaType string `json:"mediaType,omitempty" validate:"omitempty,oneof=movie tv"`
}
