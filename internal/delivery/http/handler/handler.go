package handler

import (
	"micro_anime/internal/infrastructure/provider/sources"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"html"
	"io"
	"micro_anime/internal/delivery/http/dto/request"
	wire "micro_anime/internal/delivery/http/dto/response"
	"micro_anime/internal/delivery/http/middleware"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/imageopt"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/infrastructure/provider/subtitle"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/netutil"
	"micro_anime/internal/platform/response"
	"micro_anime/internal/platform/streamtoken"
	"micro_anime/internal/usecase"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

var (
	resPattern         = regexp.MustCompile(`/(360|480|720|800|1080|1440|2160)/`)
	m3u8URIAttrPattern = regexp.MustCompile(`URI="([^"]+)"`)
)

const (
	maxM3U8Bytes        = 2 << 20   // 2 MB
	maxSubtitleBytes    = 4 << 20   // 4 MB
	maxStreamProxyBytes = 250 << 20 // 250 MB per segment/file
	maxImageFallbackB   = 25 << 20  // 25 MB fallback image cap
	maxWarmedEntries    = 2000
)

type SubtitleStore interface {
	GetSubtitleContent(ctx context.Context, animeID string, episode int, lang string) (string, bool, error)
	SaveSubtitleContent(ctx context.Context, animeID string, episode int, lang, source, content string) error
}

type ExternalSubtitleFinder interface {
	Lookup(ctx context.Context, animeID string, episode int) []domain.Subtitle
}

type Handler struct {
	Anime             *usecase.AnimeService
	History           *usecase.HistoryService
	Streaming         *usecase.StreamingService
	Novel             *usecase.NovelService
	Movie             *usecase.MovieService
	Moviegat          *usecase.MoviegatService
	Hero              *usecase.HeroService
	User              *usecase.UserService
	userAnalytics     *observability.UserAnalytics
	dailyAnalytics    *observability.DailyAnalytics
	optimizer         *imageopt.Optimizer
	validate          *validator.Validate
	translator        *subtitle.Translator
	sealer            *streamtoken.Sealer
	subStore          SubtitleStore
	extSub            ExternalSubtitleFinder
	allowPrivateProxy bool
	safeHTTP          *http.Client
	testHTTP          *http.Client
	streamHTTP        *http.Client
	testStreamHTTP    *http.Client
	warmSem           chan struct{}
	warmed            sync.Map
	warmedCount       atomic.Int64
	bgCtx             context.Context
	bgCancel          context.CancelFunc
	bgWG              sync.WaitGroup
	animeSubs         animeSubtitleJobs
}

func New(a *usecase.AnimeService, h *usecase.HistoryService, s *usecase.StreamingService, n *usecase.NovelService, m *usecase.MovieService, u *usecase.UserService) *Handler {
	safeHTTP := netutil.NewHTTPClient(25*time.Second, false)
	opt, _ := imageopt.NewOptimizer(imageopt.Config{
		HTTPClient:       safeHTTP,
		AsyncOptimize:    true,
		MaxMemCacheBytes: imageopt.DefaultMaxMemCacheBytes,
	})
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &Handler{
		Anime:          a,
		History:        h,
		Streaming:      s,
		Novel:          n,
		Movie:          m,
		User:           u,
		optimizer:      opt,
		validate:       validator.New(),
		translator:     subtitle.NewTranslator(),
		sealer:         streamtoken.New(""),
		safeHTTP:       safeHTTP,
		testHTTP:       netutil.NewHTTPClient(25*time.Second, true),
		streamHTTP:     netutil.NewHTTPClient(0, false),
		testStreamHTTP: netutil.NewHTTPClient(0, true),
		warmSem:        make(chan struct{}, 2),
		bgCtx:          bgCtx,
		bgCancel:       bgCancel,
	}
}

func (h *Handler) SetTokenSealer(s *streamtoken.Sealer) {
	if s != nil {
		h.sealer = s
	}
}

func (h *Handler) SetSubtitleFallback(store SubtitleStore, ext ExternalSubtitleFinder) {
	h.subStore = store
	h.extSub = ext
}

func (h *Handler) SetTranslator(t *subtitle.Translator) {
	if t != nil {
		h.translator = t
	}
}

func (h *Handler) SetMoviegatService(mg *usecase.MoviegatService) {
	h.Moviegat = mg
}

func (h *Handler) SetHeroService(hero *usecase.HeroService) {
	h.Hero = hero
}

func (h *Handler) HeroFeatured(c *gin.Context) {
	var r request.HeroFeatured
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	if h.Hero == nil {
		send(c, domain.HeroFeaturedResult{Category: r.Category}, nil)
		return
	}
	out, err := h.Hero.Featured(c.Request.Context(), r.Category, r.Limit)
	send(c, out, err)
}

func (h *Handler) tokenSealer() *streamtoken.Sealer {
	if h.sealer != nil {
		return h.sealer
	}
	return streamtoken.New("")
}

func (h *Handler) SealStreamToken(p streamtoken.Payload) (string, error) {
	return h.tokenSealer().Seal(p)
}

func (h *Handler) Close() {
	h.animeSubs.mu.Lock()
	if h.bgCancel != nil {
		h.bgCancel()
	}
	h.animeSubs.mu.Unlock()
	h.bgWG.Wait()
	if h.optimizer != nil {
		h.optimizer.Close()
	}
}

func (h *Handler) SetAllowPrivateProxy(allow bool) {
	h.allowPrivateProxy = allow
	if h.optimizer != nil {
		if allow {
			h.optimizer.SetHTTPClient(h.testHTTP)
		} else {
			h.optimizer.SetHTTPClient(h.safeHTTP)
		}
	}
}

func (h *Handler) proxyClient() *http.Client {
	if h.allowPrivateProxy {
		return h.testHTTP
	}
	return h.safeHTTP
}

func (h *Handler) streamClient() *http.Client {
	if h.allowPrivateProxy {
		return h.testStreamHTTP
	}
	return h.streamHTTP
}

func (h *Handler) validateProxyURL(raw string) error {
	return netutil.ValidatePublicURL(raw, h.allowPrivateProxy)
}

func sanitizeStreamContentType(rawCT, targetURL string) (string, bool) {
	if rawCT == "" {
		return "application/octet-stream", true
	}
	mediaType, _, err := mime.ParseMediaType(rawCT)
	if err != nil {
		return "application/octet-stream", true
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	switch mediaType {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "application/javascript", "text/javascript", "text/xml", "application/xml":
		return "", false
	}
	if strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/") {
		return rawCT, true
	}
	lowerURL := strings.ToLower(targetURL)
	if idx := strings.IndexAny(lowerURL, "?#"); idx != -1 {
		lowerURL = lowerURL[:idx]
	}
	isTS := strings.HasSuffix(lowerURL, ".ts")
	switch mediaType {
	case "application/vnd.apple.mpegurl", "application/x-mpegurl", "audio/mpegurl", "text/vtt", "application/x-subrip":
		return rawCT, true
	case "application/octet-stream", "binary/octet-stream":
		if isTS {
			return "video/mp2t", true
		}
		return rawCT, true
	case "text/plain":
		if strings.HasSuffix(lowerURL, ".m3u8") || strings.HasSuffix(lowerURL, ".vtt") || strings.HasSuffix(lowerURL, ".srt") {
			return rawCT, true
		}
		if isTS {
			return "video/mp2t", true
		}
		return "application/octet-stream", true
	default:
		if isTS {
			return "video/mp2t", true
		}
		return "application/octet-stream", true
	}
}

// detectDisguisedStreamMedia inspects the first bytes of a 2xx upstream response whose
// Content-Type was rejected (e.g. text/html or application/javascript from CDNs that rotate
// fake .html/.js extensions for HLS segments) and allows it ONLY when the payload begins with
// genuine binary media / HLS signatures, forcing a safe non-executable Content-Type.
func detectDisguisedStreamMedia(peek []byte) (string, bool) {
	if len(peek) == 0 {
		return "", false
	}
	trimmed := bytes.TrimLeft(peek, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] == '<' {
		return "", false
	}
	if bytes.HasPrefix(trimmed, []byte("#EXTM3U")) {
		return "application/vnd.apple.mpegurl", true
	}
	// Standard MPEG-TS packets: 0x47 sync byte every 188 bytes.
	if len(peek) >= 377 && peek[0] == 0x47 && peek[188] == 0x47 && peek[376] == 0x47 {
		return "application/octet-stream", true
	}
	if len(peek) >= 189 && peek[0] == 0x47 && peek[188] == 0x47 && bytes.IndexByte(peek[:64], 0x00) >= 0 {
		return "application/octet-stream", true
	}
	// Obfuscated MPEG-TS prefixed with a small fake image/header wrapper.
	if bytes.IndexByte(peek, 0x00) >= 0 {
		maxOff := len(peek) - 189
		if maxOff > 128 {
			maxOff = 128
		}
		for off := 1; off <= maxOff; off++ {
			if peek[off] == 0x47 && peek[off+188] == 0x47 {
				if off+376 >= len(peek) || peek[off+376] == 0x47 {
					return "application/octet-stream", true
				}
			}
		}
	}
	// fMP4 / ISO-BMFF box (ftyp, moof, styp, sidx).
	if len(peek) >= 8 && peek[0] == 0x00 {
		switch string(peek[4:8]) {
		case "ftyp", "moof", "styp", "sidx":
			return "application/octet-stream", true
		}
	}
	// ADTS AAC frame sync.
	if len(peek) >= 7 && peek[0] == 0xff && (peek[1] == 0xf1 || peek[1] == 0xf9) {
		return "application/octet-stream", true
	}
	// AES-128 encrypted HLS media segments disguised under text/html (e.g. source C CDNs):
	// genuine ciphertext is non-UTF-8 binary containing control/null bytes and never starts with HTML/script markers.
	if len(peek) >= 16 && !utf8.Valid(peek) {
		ctrlCount := 0
		for _, b := range peek {
			if b == 0x00 || (b < 0x09) || (b >= 0x0e && b <= 0x1f) {
				ctrlCount++
			}
		}
		if ctrlCount >= 2 {
			return "application/octet-stream", true
		}
	}
	return "", false
}

func (h *Handler) SetOptimizer(opt *imageopt.Optimizer) {
	h.optimizer = opt
}
func (h *Handler) bind(c *gin.Context, out any) bool {
	content, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || content != "application/json" {
		response.Error(c, apperror.New(apperror.InvalidParameter, fmt.Errorf("content-type error: %v", err)))
		return false
	}
	decoder := json.NewDecoder(c.Request.Body)
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		code := apperror.InvalidParameter
		if errors.Is(err, io.EOF) {
			code = apperror.MissingParameter
		}
		response.Error(c, apperror.New(code, fmt.Errorf("decode raw: %w", err)))
		return false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		response.Error(c, apperror.New(apperror.InvalidParameter, errors.New("raw json not an object")))
		return false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		response.Error(c, apperror.New(apperror.InvalidParameter, fmt.Errorf("unmarshal fields: %w", err)))
		return false
	}
	for k, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			response.Error(c, apperror.New(apperror.InvalidParameter, fmt.Errorf("field %s is null", k)))
			return false
		}
	}
	object := json.NewDecoder(bytes.NewReader(raw))
	object.DisallowUnknownFields()
	if err := object.Decode(out); err != nil {
		response.Error(c, apperror.New(apperror.InvalidParameter, fmt.Errorf("decode struct: %w", err)))
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		response.Error(c, apperror.New(apperror.InvalidParameter, fmt.Errorf("extra data: %v", err)))
		return false
	}
	if err := h.validate.Struct(out); err != nil {
		code := apperror.InvalidParameter
		var valFields validator.ValidationErrors
		if errors.As(err, &valFields) {
			for _, f := range valFields {
				if f.Tag() == "required" {
					code = apperror.MissingParameter
					break
				}
			}
		}
		response.Error(c, apperror.New(code, fmt.Errorf("validate struct: %w", err)))
		return false
	}
	return true
}
func send(c *gin.Context, data any, err error) {
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, wire.Data(data))
}
func (h *Handler) Search(c *gin.Context) {
	var r request.Search
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	r.Keyword = strings.TrimSpace(r.Keyword)
	sortParam := r.Sort
	if sortParam == "" && r.Keyword == "" {
		sortParam = "popularity"
	}
	out, err := h.Anime.List(c.Request.Context(), domain.ListQuery{
		Keyword:      r.Keyword,
		Page:         r.Page,
		Limit:        r.Limit,
		IncludeAdult: r.IncludeAdult,
		Studios:      r.Studios,
		Status:       r.Status,
		Genres:       r.Genres,
		Country:      r.Country,
		Sort:         sortParam,
		Year:         r.Year,
		Season:       r.Season,
	})
	if err == nil && r.Keyword != "" {
		h.recordSearch(c, "anime", r.Keyword, len(out.Items))
	}
	send(c, out, err)
}
func (h *Handler) List(sort string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Pagination
		if !h.bind(c, &r) {
			return
		}
		r.Defaults()
		out, err := h.Anime.List(c.Request.Context(), domain.ListQuery{Page: r.Page, Limit: r.Limit, Sort: sort, IncludeAdult: r.IncludeAdult})
		send(c, out, err)
	}
}
func (h *Handler) Detail(c *gin.Context) {
	var r request.Detail
	if !h.bind(c, &r) {
		return
	}
	out, err := h.Anime.Detail(c.Request.Context(), r.AnimeID)
	if err == nil && out != nil {
		// Copy struct before mutating per-user bookmark status so concurrent singleflight
		// callers never race or leak isBookmarked across users.
		copied := *out
		out = &copied
		userId := c.GetString("userId")
		if userId != "" && h.History != nil {
			if status, _ := h.History.BookmarkStatus(c.Request.Context(), userId, r.AnimeID); status != nil {
				out.IsBookmarked = status.IsBookmarked
			}
		}
		if out.Status != "NOT_YET_RELEASED" && h.Streaming != nil {
			h.warmStreamAsync(r.AnimeID)
		}
		h.recordView(c, "anime", r.AnimeID)
	}
	send(c, out, err)
}

func (h *Handler) warmStreamAsync(animeID string) {
	if h.bgCtx == nil || h.bgCtx.Err() != nil {
		return
	}
	now := time.Now()
	if prev, ok := h.warmed.Load(animeID); ok {
		if t, ok2 := prev.(time.Time); ok2 && now.Sub(t) < 10*time.Minute {
			return
		}
	}
	if h.warmedCount.Load() >= maxWarmedEntries {
		cutoff := now.Add(-10 * time.Minute)
		var remaining int64
		h.warmed.Range(func(k, v any) bool {
			if t, ok := v.(time.Time); !ok || t.Before(cutoff) {
				h.warmed.Delete(k)
			} else {
				remaining++
			}
			return true
		})
		h.warmedCount.Store(remaining)
	}
	select {
	case h.warmSem <- struct{}{}:
		if _, existed := h.warmed.Swap(animeID, now); !existed {
			h.warmedCount.Add(1)
		}
		h.bgWG.Add(1)
		go func(id string) {
			defer h.bgWG.Done()
			defer func() { <-h.warmSem }()
			defer func() { _ = recover() }()
			ctx, cancel := context.WithTimeout(h.bgCtx, 20*time.Second)
			defer cancel()
			_, _ = h.Streaming.Stream(ctx, domain.PlaybackRequest{AnimeID: id, Episode: 1, Quality: "auto"})
		}(animeID)
	default:
		// Skip background pre-warm when worker slots are busy.
	}
}
func (h *Handler) Episodes(c *gin.Context) {
	var r request.Episodes
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.Anime.Episodes(c.Request.Context(), r.AnimeID, r.Page, r.Limit, r.Order)
	if err == nil {
		for _, ep := range out.Items {
			if ep.Thumbnail != "" {
				wire.CacheImageRawURL(fmt.Sprintf("episodes:%s:%d", r.AnimeID, ep.Episode), ep.Thumbnail)
			}
		}
	}
	send(c, out, err)
}
func (h *Handler) Episode(c *gin.Context) {
	var r request.Episode
	if !h.bind(c, &r) {
		return
	}
	out, err := h.Anime.Episode(c.Request.Context(), r.AnimeID, r.Episode)
	send(c, out, err)
}
func (h *Handler) NovelSearch(c *gin.Context) {
	var r request.NovelSearch
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	r.Keyword = strings.TrimSpace(r.Keyword)
	if r.Keyword == "" && len(r.Genres) == 0 && r.Status == "" && len(r.Authors) == 0 && r.Country == "" && r.Format == "" && len(r.Formats) == 0 && r.Sort == "" {
		response.Fail(c, apperror.InvalidParameter)
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Novel.List(c.Request.Context(), domain.NovelQuery{
		Keyword:      r.Keyword,
		Page:         r.Page,
		Limit:        r.Limit,
		Sort:         r.Sort,
		IncludeAdult: r.IncludeAdult,
		Genres:       r.Genres,
		Status:       r.Status,
		Authors:      r.Authors,
		Country:      r.Country,
		Format:       r.Format,
		Formats:      r.Formats,
	})
	if err == nil && r.Keyword != "" {
		h.recordSearch(c, "novel", r.Keyword, len(out.Items))
	}
	send(c, out, err)
}

func (h *Handler) NovelList(sort string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Pagination
		if !h.bind(c, &r) {
			return
		}
		r.Defaults()
		if h.Novel == nil {
			response.Fail(c, apperror.MetadataUnavailable)
			return
		}
		out, err := h.Novel.List(c.Request.Context(), domain.NovelQuery{Page: r.Page, Limit: r.Limit, Sort: sort, IncludeAdult: r.IncludeAdult})
		send(c, out, err)
	}
}

func (h *Handler) NovelDetail(c *gin.Context) {
	var r request.NovelDetail
	if !h.bind(c, &r) {
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Novel.Detail(c.Request.Context(), r.NovelID)
	if err == nil && out != nil {
		h.recordView(c, "novel", r.NovelID)
	}
	send(c, out, err)
}

func (h *Handler) NovelChapters(c *gin.Context) {
	var r request.NovelChapters
	if !h.bind(c, &r) {
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Novel.Chapters(c.Request.Context(), r.NovelID, r.Language)
	if err != nil {
		send(c, out, err)
		return
	}
	if strings.EqualFold(r.Order, "desc") && len(out) > 1 {
		rev := make([]domain.NovelChapter, len(out))
		for i := range out {
			rev[i] = out[len(out)-1-i]
		}
		out = rev
	}
	if r.Page > 0 || r.Limit > 0 {
		page := r.Page
		if page < 1 {
			page = 1
		}
		limit := r.Limit
		if limit <= 0 {
			limit = 100
		}
		start := (page - 1) * limit
		if start >= len(out) {
			out = []domain.NovelChapter{}
		} else {
			end := start + limit
			if end > len(out) {
				end = len(out)
			}
			out = out[start:end]
		}
	}
	send(c, out, nil)
}

func (h *Handler) NovelRead(c *gin.Context) {
	var r request.NovelReadChapter
	if !h.bind(c, &r) {
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Novel.Chapter(c.Request.Context(), r.NovelID, r.ChapterNumber, r.Language)
	h.recordPlayOrDNF(c, "novel", fmt.Sprintf("%s:ch%d", r.NovelID, r.ChapterNumber), r.Language, err)
	send(c, out, err)
}

func (h *Handler) NovelChapterSave(c *gin.Context) {
	var r request.NovelChapterSave
	if !h.bind(c, &r) {
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	err := h.Novel.SaveChapter(c.Request.Context(), r.NovelID, r.ChapterNumber, r.Language, r.Title, r.Paragraphs)
	send(c, map[string]any{"saved": true, "novelId": r.NovelID, "chapterNumber": r.ChapterNumber, "language": r.Language}, err)
}

func (h *Handler) NovelChapterBulkSave(c *gin.Context) {
	var r request.NovelChapterBulkSave
	if !h.bind(c, &r) {
		return
	}
	if h.Novel == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	inputs := make([]domain.NovelChapterInput, 0, len(r.Chapters))
	for _, item := range r.Chapters {
		inputs = append(inputs, domain.NovelChapterInput{
			ChapterNumber: item.ChapterNumber,
			Title:         item.Title,
			Paragraphs:    item.Paragraphs,
		})
	}
	err := h.Novel.SaveChapters(c.Request.Context(), r.NovelID, r.Language, inputs)
	send(c, map[string]any{"saved": true, "novelId": r.NovelID, "language": r.Language, "count": len(r.Chapters)}, err)
}

func (h *Handler) MovieSearch(c *gin.Context) {
	var r request.MovieSearch
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	r.Keyword = strings.TrimSpace(r.Keyword)
	if r.Keyword == "" && len(r.Genres) == 0 && r.Status == "" && len(r.Studios) == 0 {
		response.Fail(c, apperror.InvalidParameter)
		return
	}
	if h.Movie == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Movie.List(c.Request.Context(), domain.MovieQuery{
		Keyword:      r.Keyword,
		Page:         r.Page,
		Limit:        r.Limit,
		IncludeAdult: r.IncludeAdult,
		Genres:       r.Genres,
		Status:       r.Status,
		Studios:      r.Studios,
	})
	if err == nil && r.Keyword != "" {
		h.recordSearch(c, "movie", r.Keyword, len(out.Items))
	}
	send(c, out, err)
}

func (h *Handler) MovieList(sort string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Pagination
		if !h.bind(c, &r) {
			return
		}
		r.Defaults()
		if h.Movie == nil {
			response.Fail(c, apperror.MetadataUnavailable)
			return
		}
		out, err := h.Movie.List(c.Request.Context(), domain.MovieQuery{
			Page:         r.Page,
			Limit:        r.Limit,
			Sort:         sort,
			IncludeAdult: r.IncludeAdult,
		})
		send(c, out, err)
	}
}

func (h *Handler) MovieDetail(c *gin.Context) {
	var r request.MovieDetail
	if !h.bind(c, &r) {
		return
	}
	if h.Movie == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Movie.Detail(c.Request.Context(), r.MovieID)
	if err == nil && out != nil {
		h.recordView(c, "movie", r.MovieID)
	}
	send(c, out, err)
}

func (h *Handler) MoviePlayback(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.MoviePlayback
		if !h.bind(c, &r) {
			return
		}
		p := domain.PlaybackRequest{AnimeID: r.MovieID, Episode: 1, Quality: r.Quality, Subtitle: r.Subtitle}
		if h.Movie == nil {
			response.Fail(c, apperror.ExtractorUnavailable)
			return
		}
		switch operation {
		case "stream":
			out, err := h.Movie.Stream(c.Request.Context(), p)
			q := r.Quality
			if out != nil && out.Quality != "" {
				q = out.Quality
			}
			h.recordPlayOrDNF(c, "movie", r.MovieID, q, err)
			send(c, out, err)
		case "qualities":
			out, err := h.Movie.Qualities(c.Request.Context(), p)
			send(c, out, err)
		case "subtitles":
			out, err := h.Movie.Subtitles(c.Request.Context(), p)
			send(c, out, err)
		default:
			response.Fail(c, apperror.InvalidParameter)
		}
	}
}

func (h *Handler) Playback(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Playback
		if !h.bind(c, &r) {
			return
		}
		p := domain.PlaybackRequest{AnimeID: r.AnimeID, Episode: r.Episode, Quality: r.Quality, Subtitle: r.Subtitle}
		switch operation {
		case "stream":
			out, err := h.Streaming.Stream(c.Request.Context(), p)
			q := r.Quality
			if out != nil && out.Quality != "" {
				q = out.Quality
			}
			h.recordPlayOrDNF(c, "anime", fmt.Sprintf("%s:ep%d", r.AnimeID, r.Episode), q, err)
			send(c, out, err)
		case "qualities":
			out, err := h.Streaming.Qualities(c.Request.Context(), p)
			send(c, out, err)
		case "subtitles":
			out, err := h.Streaming.Subtitles(c.Request.Context(), p)
			if err == nil {
				h.queueAnimeSubtitles(p, out)
			}
			send(c, out, err)
		case "download":
			out, err := h.Streaming.Download(c.Request.Context(), c.GetString("userId"), p)
			send(c, out, err)
		default:
			response.Fail(c, apperror.InternalError)
		}
	}
}
func (h *Handler) HistoryList(c *gin.Context) {
	var r request.HistoryList
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.List(c.Request.Context(), c.GetString("userId"), r.AnimeID, r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

const adultLookupTimeout = 2 * time.Second

func (h *Handler) lookupIsAdult(ctx context.Context, animeID string) bool {
	if h.Anime == nil {
		return false
	}
	lookupCtx, cancel := context.WithTimeout(ctx, adultLookupTimeout)
	defer cancel()
	if a, aErr := h.Anime.Detail(lookupCtx, animeID); aErr == nil && a != nil {
		return a.IsAdult
	}
	return false
}

func (h *Handler) HistorySave(c *gin.Context) {
	var r request.SaveHistory
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupIsAdult(c.Request.Context(), r.AnimeID)
	err := h.History.Save(c.Request.Context(), c.GetString("userId"), domain.History{AnimeID: r.AnimeID, Episode: r.Episode, PositionSeconds: r.PositionSeconds, DurationSeconds: r.DurationSeconds}, isAdult)
	send(c, nil, err)
}
func (h *Handler) HistoryDelete(c *gin.Context) {
	var r request.Detail
	if !h.bind(c, &r) {
		return
	}
	err := h.History.Delete(c.Request.Context(), c.GetString("userId"), r.AnimeID)
	send(c, nil, err)
}
func (h *Handler) DownloadStatus(c *gin.Context) {
	var r request.DownloadStatus
	if !h.bind(c, &r) {
		return
	}
	out, err := h.History.DownloadStatus(c.Request.Context(), c.GetString("userId"), r.JobID)
	send(c, out, err)
}

func (h *Handler) BookmarkAdd(c *gin.Context) {
	var r request.Bookmark
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupIsAdult(c.Request.Context(), r.AnimeID)
	err := h.History.BookmarkAdd(c.Request.Context(), c.GetString("userId"), r.AnimeID, isAdult)
	send(c, nil, err)
}

func (h *Handler) BookmarkDelete(c *gin.Context) {
	var r request.Bookmark
	if !h.bind(c, &r) {
		return
	}
	err := h.History.BookmarkDelete(c.Request.Context(), c.GetString("userId"), r.AnimeID)
	send(c, nil, err)
}

func (h *Handler) BookmarkStatus(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	var r request.Bookmark
	if !h.bind(c, &r) {
		return
	}
	out, err := h.History.BookmarkStatus(c.Request.Context(), userId, r.AnimeID)
	send(c, out, err)
}

func (h *Handler) BookmarkList(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.BookmarkList(c.Request.Context(), c.GetString("userId"), r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

func (h *Handler) HistoryBulkSave(c *gin.Context) {
	var r request.BulkSaveHistory
	if !h.bind(c, &r) {
		return
	}
	items := make([]domain.History, 0, len(r.Items))
	uniqueIDs := make([]string, 0, len(r.Items))
	seen := make(map[string]struct{}, len(r.Items))
	for _, item := range r.Items {
		items = append(items, domain.History{
			AnimeID:         item.AnimeID,
			Episode:         item.Episode,
			PositionSeconds: item.PositionSeconds,
			DurationSeconds: item.DurationSeconds,
		})
		if _, ok := seen[item.AnimeID]; !ok {
			seen[item.AnimeID] = struct{}{}
			uniqueIDs = append(uniqueIDs, item.AnimeID)
		}
	}
	adultMap := make(map[string]bool, len(uniqueIDs))
	if h.Anime != nil && len(uniqueIDs) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 5)
		for _, aid := range uniqueIDs {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				isAdult := h.lookupIsAdult(c.Request.Context(), id)
				mu.Lock()
				adultMap[id] = isAdult
				mu.Unlock()
			}(aid)
		}
		wg.Wait()
	}
	err := h.History.BulkSave(c.Request.Context(), c.GetString("userId"), items, adultMap)
	send(c, map[string]any{"saved": true, "count": len(items)}, err)
}

func (h *Handler) AuthSession(authSecret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.AuthSession
		if !h.bind(c, &r) {
			return
		}
		if !middleware.CheckAndRecordSessionIPLimit(middleware.RealClientIP(c)) {
			response.Error(c, apperror.New(apperror.RateLimited, nil))
			return
		}
		out, err := h.History.CreateSession(c.Request.Context(), r.UserID, r.DisplayName, authSecret)
		send(c, out, err)
	}
}

func (h *Handler) AuthRegister(c *gin.Context) {
	var r request.Register
	if !h.bind(c, &r) {
		return
	}
	if !middleware.CheckAndRecordRegisterIPLimit(middleware.RealClientIP(c)) {
		response.Error(c, apperror.New(apperror.RateLimited, nil))
		return
	}
	out, err := h.User.Register(c.Request.Context(), usecase.RegisterInput{
		Username:    r.Username,
		Email:       r.Email,
		Password:    r.Password,
		Language:    r.Language,
		GuestUserID: r.GuestUserID,
	})
	send(c, out, err)
}

func (h *Handler) AuthLogin(c *gin.Context) {
	var r request.Login
	if !h.bind(c, &r) {
		return
	}
	idKey := "login:id:" + strings.ToLower(strings.TrimSpace(r.Identifier))
	ipKey := "login:ip:" + middleware.RealClientIP(c)
	// Atomically record attempt before bcrypt to close concurrent brute-force races;
	// refund/reset on successful authentication.
	if !middleware.CheckAndRecordWindowRateLimit(ipKey, 20, 15*time.Minute) {
		response.Error(c, apperror.New(apperror.LimitExceeded, nil))
		return
	}
	if !middleware.CheckAndRecordWindowRateLimit(idKey, 5, 15*time.Minute) {
		middleware.RefundWindowRateLimit(ipKey)
		response.Error(c, apperror.New(apperror.LimitExceeded, nil))
		return
	}
	out, err := h.User.Login(c.Request.Context(), usecase.LoginInput{
		Identifier:  r.Identifier,
		Password:    r.Password,
		GuestUserID: r.GuestUserID,
	})
	if err == nil {
		middleware.ResetLoginAttempts(idKey)
		middleware.RefundWindowRateLimit(ipKey)
	}
	send(c, out, err)
}

func (h *Handler) AuthLogout(c *gin.Context) {
	token := c.GetHeader("Authorization")
	_ = h.User.Logout(c.Request.Context(), token)
	send(c, map[string]any{"loggedOut": true}, nil)
}

func (h *Handler) AuthMe(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	out, err := h.User.Me(c.Request.Context(), userId)
	send(c, out, err)
}

func (h *Handler) AuthPreferences(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	var r request.UpdatePreferences
	if !h.bind(c, &r) {
		return
	}
	showAdult := false
	if r.ShowAdult != nil {
		showAdult = *r.ShowAdult
	}
	confirmAdult := false
	if r.ConfirmAdult != nil {
		confirmAdult = *r.ConfirmAdult
	}
	out, err := h.User.UpdatePreferences(c.Request.Context(), userId, showAdult, r.Language, confirmAdult)
	send(c, out, err)
}

func (h *Handler) AuthChangePassword(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	var r request.ChangePassword
	if !h.bind(c, &r) {
		return
	}
	if !middleware.CheckAndRecordChangePasswordIPLimit(middleware.RealClientIP(c)) {
		response.Error(c, apperror.New(apperror.RateLimited, nil))
		return
	}
	out, err := h.User.ChangePassword(c.Request.Context(), userId, r.OldPassword, r.NewPassword)
	send(c, out, err)
}

func (h *Handler) AuthForgotPassword(c *gin.Context) {
	var r request.ForgotPassword
	if !h.bind(c, &r) {
		return
	}
	if !middleware.CheckAndRecordForgotPasswordIPLimit(middleware.RealClientIP(c)) || !middleware.CheckAndRecordForgotPasswordLimit(r.Email) {
		response.Error(c, apperror.New(apperror.RateLimited, nil))
		return
	}
	err := h.User.ForgotPassword(c.Request.Context(), r.Email)
	send(c, map[string]any{"sent": true}, err)
}

func (h *Handler) AuthResetPassword(c *gin.Context) {
	var r request.ResetPassword
	if !h.bind(c, &r) {
		return
	}
	if !middleware.CheckAndRecordResetPasswordIPLimit(middleware.RealClientIP(c)) {
		response.Error(c, apperror.New(apperror.RateLimited, nil))
		return
	}
	out, err := h.User.ResetPassword(c.Request.Context(), r.Token, r.NewPassword)
	send(c, out, err)
}

var defaultGenres = []string{
	"Action", "Adventure", "Comedy", "Drama", "Ecchi", "Fantasy",
	"Horror", "Mahou Shoujo", "Mecha", "Music", "Mystery", "Psychological",
	"Romance", "Sci-Fi", "Slice of Life", "Sports", "Supernatural", "Thriller",
}

func (h *Handler) Genres(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	send(c, defaultGenres, nil)
}

func (h *Handler) Studios(c *gin.Context) {
	var r request.Studios
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.Anime.Studios(c.Request.Context(), domain.StudioQuery{
		Keyword: strings.TrimSpace(r.Keyword),
		Page:    r.Page,
		Limit:   r.Limit,
	})
	send(c, out, err)
}

func (h *Handler) resolveProxyReferer(rawRef string) (referer, origin, validatedRef string) {
	referer = sources.DefaultReferer
	rawRef = strings.TrimSpace(rawRef)
	if rawRef == "" {
		return referer, "", ""
	}
	if err := h.validateProxyURL(rawRef); err != nil {
		return referer, "", ""
	}
	u, err := url.Parse(rawRef)
	if err != nil || u.Host == "" {
		return referer, "", ""
	}
	return rawRef, u.Scheme + "://" + u.Host, rawRef
}

func (h *Handler) proxyBasePrefix(c *gin.Context) string {
	scheme := "https"
	if c.Request.TLS == nil && c.GetHeader("X-Forwarded-Proto") != "https" && !strings.Contains(c.Request.Host, "agstudio.web.id") && !strings.Contains(c.Request.Host, "pandoria.web.id") {
		scheme = "http"
	}
	host := c.Request.Host
	if xfh := strings.TrimSpace(c.GetHeader("X-Forwarded-Host")); xfh != "" {
		if xfh == "pandoria.web.id" || xfh == "www.pandoria.web.id" || strings.HasSuffix(xfh, ".pandoria.web.id") || xfh == "agstudio.web.id" || strings.HasSuffix(xfh, ".agstudio.web.id") {
			host = xfh
		}
	}
	path := "/stream/proxy?t="
	if strings.HasPrefix(c.Request.URL.Path, "/api/v1/anime/stream/proxy") {
		path = "/api/v1/anime/stream/proxy?t="
	}
	return fmt.Sprintf("%s://%s%s", scheme, host, path)
}

func isM3U8URLPath(rawURL string) bool {
	if parsed, err := url.Parse(rawURL); err == nil {
		return strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8")
	}
	lower := strings.ToLower(rawURL)
	if idx := strings.IndexAny(lower, "?#"); idx != -1 {
		lower = lower[:idx]
	}
	return strings.HasSuffix(lower, ".m3u8")
}

// normalizeM3U8ByteRange fixes broken upstream #EXT-X-BYTERANGE tags where the generator
// emitted totalFileSize@startOffset (e.g. 400381156@399284364) instead of byteLength@startOffset.
func normalizeM3U8ByteRange(line string) string {
	const prefix = "#EXT-X-BYTERANGE:"
	if !strings.HasPrefix(line, prefix) {
		return line
	}
	rest := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	at := strings.IndexByte(rest, '@')
	if at <= 0 || at >= len(rest)-1 {
		return line
	}
	length, err1 := strconv.ParseInt(rest[:at], 10, 64)
	offset, err2 := strconv.ParseInt(rest[at+1:], 10, 64)
	if err1 != nil || err2 != nil {
		return line
	}
	// A single HLS segment is never >50MB; when length > offset and length > 50MB,
	// upstream emitted endOffset@startOffset instead of (endOffset-startOffset)@startOffset.
	if offset > 0 && length > offset && length > 50*1024*1024 {
		return fmt.Sprintf("%s%d@%d", prefix, length-offset, offset)
	}
	return line
}

func (h *Handler) StreamProxy(c *gin.Context) {
	rawToken := strings.TrimSpace(c.Query("t"))
	if rawToken == "" {
		c.String(http.StatusBadRequest, "invalid token")
		return
	}
	payload, err := h.tokenSealer().Open(rawToken)
	if err != nil {
		if errors.Is(err, streamtoken.ErrExpiredToken) {
			c.String(http.StatusForbidden, "stream expired")
			return
		}
		c.String(http.StatusBadRequest, "invalid token")
		return
	}

	targetURL := payload.URL
	if err := h.validateProxyURL(targetURL); err != nil {
		c.String(http.StatusBadRequest, "invalid url")
		return
	}
	referer, origin, validatedRef := h.resolveProxyReferer(payload.Referer)
	audioURL := strings.TrimSpace(payload.Audio)
	if audioURL != "" {
		if err := h.validateProxyURL(audioURL); err != nil {
			c.String(http.StatusBadRequest, "invalid audio url")
			return
		}
	}

	// If opened directly by a human in a web browser, render the instant HTML5 player
	// using ONLY the sealed opaque token (zero upstream URLs in HTML/JS).
	if strings.Contains(c.GetHeader("Accept"), "text/html") && c.Query("raw") != "true" {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, htmlPlayer(c.Request.URL.Path, rawToken))
		return
	}

	childExp := payload.Exp
	if childExp == 0 {
		childExp = time.Now().UTC().Add(streamtoken.DefaultStreamTTL).Unix()
	}

	// When upstream provides a separate demuxed audio M3U8 track, serve a standard HLS master
	// playlist referencing both the audio and video media playlists through sealed tokens.
	if audioURL != "" {
		proxyPrefix := h.proxyBasePrefix(c)
		audioTok, errA := h.tokenSealer().Seal(streamtoken.Payload{URL: audioURL, Referer: validatedRef, Source: payload.Source, Exp: childExp})
		videoTok, errV := h.tokenSealer().Seal(streamtoken.Payload{URL: targetURL, Referer: validatedRef, Source: payload.Source, Exp: childExp})
		if errA != nil || errV != nil {
			c.String(http.StatusInternalServerError, "seal error")
			return
		}
		proxiedAudio := proxyPrefix + audioTok
		proxiedVideo := proxyPrefix + videoTok
		master := fmt.Sprintf(
			"#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",NAME=\"Original\",DEFAULT=YES,AUTOSELECT=YES,URI=\"%s\"\n#EXT-X-STREAM-INF:BANDWIDTH=4000000,AUDIO=\"audio\"\n%s\n",
			proxiedAudio,
			proxiedVideo,
		)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "sandbox")
		c.Header("Content-Type", "application/vnd.apple.mpegurl")
		if c.Request.Method == http.MethodHead {
			c.Status(http.StatusOK)
			return
		}
		c.String(http.StatusOK, master)
		return
	}

	req, err := http.NewRequestWithContext(c.Request.Context(), "GET", targetURL, nil)
	if err != nil {
		c.String(http.StatusBadGateway, "bad target")
		return
	}
	req.Header.Set("Referer", referer)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	if rangeHdr := c.GetHeader("Range"); rangeHdr != "" && payload.Source != "hls" {
		req.Header.Set("Range", rangeHdr)
	}

	client := h.streamClient()
	resp, err := client.Do(req)
	if err != nil {
		c.String(http.StatusBadGateway, "fetch error")
		return
	}

	// If upstream returned 404, probe other standard resolutions (1080, 720, 480, 360, 800)
	if resp.StatusCode == http.StatusNotFound && resPattern.MatchString(targetURL) {
		candidates := []string{"1080", "720", "480", "360", "800"}
		for _, q := range candidates {
			fbURL := resPattern.ReplaceAllString(targetURL, "/"+q+"/")
			if fbURL == targetURL {
				continue
			}
			reqFB, errFB := http.NewRequestWithContext(c.Request.Context(), "GET", fbURL, nil)
			if errFB != nil {
				continue
			}
			reqFB.Header.Set("Referer", referer)
			if origin != "" {
				reqFB.Header.Set("Origin", origin)
			}
			reqFB.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
			if rangeHdr := c.GetHeader("Range"); rangeHdr != "" {
				reqFB.Header.Set("Range", rangeHdr)
			}
			respFB, errDo := client.Do(reqFB)
			if errDo == nil && (respFB.StatusCode == http.StatusOK || respFB.StatusCode == http.StatusPartialContent) {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				resp = respFB
				targetURL = fbURL
				break
			}
			if respFB != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(respFB.Body, 4096))
				respFB.Body.Close()
			}
		}
	}
	defer resp.Body.Close()

	// Preserve upstream 4xx/5xx status (e.g. 403 expired stream token) as safe plain text
	// BEFORE content-type filtering so HTML error pages are never misreported as 415.
	if resp.StatusCode >= http.StatusBadRequest {
		c.Header("X-Content-Type-Options", "nosniff")
		c.String(resp.StatusCode, "upstream error")
		return
	}

	safeCT, allowed := sanitizeStreamContentType(resp.Header.Get("Content-Type"), targetURL)
	var bodyReader io.Reader = resp.Body
	if !allowed {
		// Upstream request is always GET, so we can safely peek up to 512 bytes for both GET and HEAD.
		peekBuf := make([]byte, 512)
		n, _ := io.ReadFull(resp.Body, peekBuf)
		peek := peekBuf[:n]
		if detectedCT, ok := detectDisguisedStreamMedia(peek); ok {
			safeCT = detectedCT
			allowed = true
			bodyReader = io.MultiReader(bytes.NewReader(peek), resp.Body)
		}
		if !allowed {
			c.String(http.StatusUnsupportedMediaType, "unsupported media type")
			return
		}
	}

	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	if safeCT != "" {
		c.Header("Content-Type", safeCT)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		c.Header("Content-Range", cr)
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		c.Header("Accept-Ranges", ar)
	}

	isM3U8 := payload.Source == "hls" || strings.Contains(strings.ToLower(safeCT), "mpegurl") || isM3U8URLPath(targetURL)
	if isM3U8 {
		c.Header("Content-Type", "application/vnd.apple.mpegurl")
	}
	if !isM3U8 {
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			c.Header("Content-Length", cl)
		}
	}

	if c.Request.Method == http.MethodHead {
		c.Status(resp.StatusCode)
		return
	}

	if !isM3U8 {
		// Extend per-response write deadline for large media segments/files.
		rc := http.NewResponseController(c.Writer)
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Minute))
		c.Status(resp.StatusCode)
		_, _ = io.Copy(c.Writer, io.LimitReader(bodyReader, maxStreamProxyBytes))
		return
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(bodyReader, maxM3U8Bytes))
	if err != nil || (payload.Source == "hls" && !bytes.HasPrefix(bytes.TrimSpace(bodyBytes), []byte("#EXTM3U"))) {
		c.Status(http.StatusBadGateway)
		return
	}

	baseURLParsed, _ := url.Parse(targetURL)
	if resp.Request != nil {
		baseURLParsed = resp.Request.URL
	}
	proxyPrefix := h.proxyBasePrefix(c)
	sealedCache := make(map[string]string)
	sealChunk := func(rawURI string) string {
		resolved := strings.TrimSpace(rawURI)
		if resolved == "" {
			return resolved
		}
		if !strings.HasPrefix(resolved, "http://") && !strings.HasPrefix(resolved, "https://") {
			if baseURLParsed != nil {
				if ref, err := url.Parse(resolved); err == nil {
					resolved = baseURLParsed.ResolveReference(ref).String()
				}
			}
		}
		if cached, ok := sealedCache[resolved]; ok {
			return cached
		}
		tok, sealErr := h.tokenSealer().Seal(streamtoken.Payload{
			URL:     resolved,
			Referer: validatedRef,
			Exp:     childExp,
		})
		if sealErr != nil {
			return resolved
		}
		sealed := proxyPrefix + tok
		sealedCache[resolved] = sealed
		return sealed
	}

	scanner := bufio.NewScanner(bytes.NewReader(bodyBytes))
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	var outLines []string
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			outLines = append(outLines, line)
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if strings.HasPrefix(trimmed, "#EXT-X-BYTERANGE:") {
				line = normalizeM3U8ByteRange(trimmed)
			}
			// Rewrite URI="..." inside #EXT-X-KEY, #EXT-X-MAP, #EXT-X-MEDIA, #EXT-X-I-FRAME-STREAM-INF
			// so zero third-party URLs ever leak inside M3U8 directives.
			if strings.Contains(line, `URI="`) {
				line = m3u8URIAttrPattern.ReplaceAllStringFunc(line, func(m string) string {
					sub := m3u8URIAttrPattern.FindStringSubmatch(m)
					if len(sub) != 2 || sub[1] == "" {
						return m
					}
					return `URI="` + sealChunk(sub[1]) + `"`
				})
			}
			outLines = append(outLines, line)
			continue
		}
		outLines = append(outLines, sealChunk(trimmed))
	}
	if err := scanner.Err(); err != nil {
		c.String(http.StatusBadGateway, "playlist parse error")
		return
	}

	c.Status(resp.StatusCode)
	_, _ = c.Writer.WriteString(strings.Join(outLines, "\n"))
}

func (h *Handler) fetchValidSubtitle(ctx context.Context, targetURL, rawRef string) (string, int, error) {
	return h.fetchValidSubtitleDepth(ctx, targetURL, rawRef, 0)
}

// unzipSubtitle returns the best subtitle file inside a ZIP archive: .srt, then .vtt, then .ass/.ssa,
// the largest of the best kind. ok is false when body is not a ZIP or holds no subtitle file.
func unzipSubtitle(body []byte) ([]byte, bool) {
	if len(body) < 4 || !bytes.HasPrefix(body, []byte("PK\x03\x04")) {
		return nil, false
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, false
	}
	rank := map[string]int{".srt": 3, ".vtt": 2, ".ass": 1, ".ssa": 1}
	var best *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 > maxSubtitleBytes {
			continue
		}
		r := rank[strings.ToLower(path.Ext(f.Name))]
		if r == 0 {
			continue
		}
		if best == nil {
			best = f
			continue
		}
		br := rank[strings.ToLower(path.Ext(best.Name))]
		if r > br || (r == br && f.UncompressedSize64 > best.UncompressedSize64) {
			best = f
		}
	}
	if best == nil {
		return nil, false
	}
	rc, err := best.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	out, err := io.ReadAll(io.LimitReader(rc, maxSubtitleBytes))
	if err != nil || len(out) == 0 {
		return nil, false
	}
	return out, true
}

func (h *Handler) fetchValidSubtitleDepth(ctx context.Context, targetURL, rawRef string, depth int) (string, int, error) {
	if err := h.validateProxyURL(targetURL); err != nil {
		return "", http.StatusBadRequest, err
	}
	referer, origin, _ := h.resolveProxyReferer(rawRef)
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if reqErr != nil {
		return "", http.StatusBadGateway, reqErr
	}
	req.Header.Set("Referer", referer)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	var resp *http.Response
	var doErr error
	handled := false
	if dl, ok := h.extSub.(subDLDownloader); ok {
		resp, handled, doErr = dl.DownloadSubDL(req)
	}
	if !handled {
		resp, doErr = h.proxyClient().Do(req)
	}
	if doErr != nil {
		return "", http.StatusBadGateway, doErr
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", resp.StatusCode, nil
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSubtitleBytes))
	if readErr != nil {
		return "", http.StatusBadGateway, readErr
	}
	// Transparently gunzip compressed subtitles (e.g. OpenSubtitles .srt.gz downloads).
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		if gz, gzErr := gzip.NewReader(bytes.NewReader(body)); gzErr == nil {
			unpacked, uErr := io.ReadAll(io.LimitReader(gz, maxSubtitleBytes))
			_ = gz.Close()
			if uErr == nil && len(unpacked) > 0 {
				body = unpacked
			}
		}
	}
	// Unpack zipped subtitles (e.g. SubDL downloads: one .srt/.ass per archive).
	if unpacked, ok := unzipSubtitle(body); ok {
		body = unpacked
	}
	rawText := string(body)
	// Unwrap HLS subtitle playlists (#EXTM3U pointing to .vtt segment(s), e.g. source C).
	if depth == 0 && strings.HasPrefix(strings.TrimSpace(rawText), "#EXTM3U") {
		baseParsed, _ := url.Parse(targetURL)
		var vttParts []string
		for _, line := range strings.Split(rawText, "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			segURL := t
			if !strings.HasPrefix(segURL, "http://") && !strings.HasPrefix(segURL, "https://") && baseParsed != nil {
				if rel, pErr := url.Parse(segURL); pErr == nil {
					segURL = baseParsed.ResolveReference(rel).String()
				}
			}
			segVTT, st, _ := h.fetchValidSubtitleDepth(ctx, segURL, rawRef, depth+1)
			if st == http.StatusOK && segVTT != "" {
				vttParts = append(vttParts, segVTT)
				if len(vttParts) >= 1 {
					// source C VOD subtitle playlists contain a single full-duration .vtt file.
					break
				}
			}
		}
		if len(vttParts) > 0 {
			return vttParts[0], http.StatusOK, nil
		}
		return "", http.StatusBadGateway, nil
	}
	vtt := subtitle.ToWebVTT(rawText)
	if !subtitle.IsValidWebVTT(vtt) {
		return "", http.StatusBadGateway, nil
	}
	return vtt, http.StatusOK, nil
}

func (h *Handler) StreamSubtitle(c *gin.Context) {
	rawToken := strings.TrimSpace(c.Query("t"))
	if rawToken == "" {
		c.String(http.StatusBadRequest, "invalid token")
		return
	}
	payload, err := h.tokenSealer().Open(rawToken)
	if err != nil {
		if errors.Is(err, streamtoken.ErrExpiredToken) {
			c.String(http.StatusForbidden, "subtitle expired")
			return
		}
		c.String(http.StatusBadRequest, "invalid token")
		return
	}

	lang := strings.ToLower(strings.TrimSpace(payload.Lang))
	if lang == "" {
		lang = "id"
	}
	if lang != "id" && lang != "en" {
		c.String(http.StatusBadRequest, "invalid lang")
		return
	}
	if payload.URL != "cache://db" {
		if err := h.validateProxyURL(payload.URL); err != nil {
			c.String(http.StatusBadRequest, "invalid url")
			return
		}
	}

	c.Header("Content-Type", "text/vtt; charset=utf-8")
	c.Header("X-Content-Type-Options", "nosniff")
	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}

	ctx := c.Request.Context()
	canCache := h.subStore != nil && payload.AnimeID != "" && payload.Episode > 0
	strictLanguage := strings.HasPrefix(payload.AnimeID, "mg:") || strings.HasPrefix(payload.AnimeID, "mt:")
	managedAnime := canCache && payload.AnimeSubtitle
	validLanguage := func(vtt, wanted string) bool {
		return subtitle.IsValidWebVTT(vtt) && (!(strictLanguage || managedAnime) || subtitle.MatchesVTTLanguage(vtt, wanted))
	}

	// Layer 0: Permanent PostgreSQL subtitle cache (~5 ms, zero upstream 403/expiry, zero translate 429).
	if canCache {
		if cachedVTT, ok, _ := h.subStore.GetSubtitleContent(ctx, payload.AnimeID, payload.Episode, lang); ok && validLanguage(cachedVTT, lang) {
			c.Header("Cache-Control", "public, max-age=604800, immutable")
			c.String(http.StatusOK, cachedVTT)
			return
		}
		if managedAnime {
			lookupCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			vtt := h.findAnimeSubtitle(lookupCtx, payload.AnimeID, payload.Episode, lang, animeSubtitleCandidates(payload, lang))
			cancel()
			if vtt == "" {
				c.Header("Cache-Control", "no-store")
				c.Header("Retry-After", "30")
				c.String(http.StatusServiceUnavailable, "subtitle not ready")
				return
			}
			c.Header("Cache-Control", "public, max-age=604800, immutable")
			c.String(http.StatusOK, vtt)
			return
		}
		// Only translate the opposite cached language directly in Layer 0 when the token has no
		// native upstream URL for the requested language (i.e. cache://db or payload.Source != lang).
		if payload.URL == "cache://db" || !strings.EqualFold(strings.TrimSpace(payload.Source), lang) {
			otherLang := "en"
			if lang == "en" {
				otherLang = "id"
			}
			if baseVTT, ok, _ := h.subStore.GetSubtitleContent(ctx, payload.AnimeID, payload.Episode, otherLang); ok && validLanguage(baseVTT, otherLang) {
				translated, trErr := h.translator.TranslateVTT(ctx, baseVTT, lang)
				if trErr == nil && validLanguage(translated, lang) {
					_ = h.subStore.SaveSubtitleContent(ctx, payload.AnimeID, payload.Episode, lang, "translated", translated)
					c.Header("Cache-Control", "public, max-age=604800, immutable")
					c.String(http.StatusOK, translated)
					return
				}
				c.Header("Cache-Control", "no-store")
				if !strictLanguage && errors.Is(trErr, subtitle.ErrPartialTranslation) && subtitle.IsValidWebVTT(translated) {
					c.String(http.StatusOK, translated)
					return
				}
				if !strictLanguage && lang == "id" && otherLang == "en" {
					c.String(http.StatusOK, baseVTT)
					return
				}
				c.String(http.StatusBadGateway, "subtitle translation failed")
				return
			}
		}
	}

	// Layer 1: Primary upstream URL + token fallback candidates + host-origin fallback.
	type fetchAttempt struct {
		targetURL string
		referer   string
		srcLang   string
		sourceTag string
	}
	defaultSrcLang := strings.ToLower(strings.TrimSpace(payload.Source))
	if defaultSrcLang == "" {
		defaultSrcLang = "en"
	}

	var attempts []fetchAttempt
	if payload.URL != "" && payload.URL != "cache://db" {
		attempts = append(attempts, fetchAttempt{
			targetURL: payload.URL,
			referer:   payload.Referer,
			srcLang:   defaultSrcLang,
			sourceTag: "stream",
		})
	}
	for _, fb := range payload.Fallback {
		if fb.URL != "" && fb.URL != "cache://db" {
			fbLang := strings.ToLower(strings.TrimSpace(fb.Source))
			if fbLang == "" {
				fbLang = defaultSrcLang
			}
			attempts = append(attempts, fetchAttempt{
				targetURL: fb.URL,
				referer:   fb.Referer,
				srcLang:   fbLang,
				sourceTag: "stream-fallback",
			})
		}
	}
	if payload.URL != "" && payload.URL != "cache://db" {
		if parsed, parseErr := url.Parse(payload.URL); parseErr == nil && parsed.Scheme != "" && parsed.Host != "" {
			hostRef := parsed.Scheme + "://" + parsed.Host + "/"
			if hostRef != payload.Referer {
				attempts = append(attempts, fetchAttempt{
					targetURL: payload.URL,
					referer:   hostRef,
					srcLang:   defaultSrcLang,
					sourceTag: "stream-origin",
				})
			}
		}
	}

	var vtt string
	var fetchedSrcLang string
	var fetchedSourceTag string
	lastStatus := http.StatusNotFound
	for _, att := range attempts {
		got, st, _ := h.fetchValidSubtitle(ctx, att.targetURL, att.referer)
		if st == http.StatusOK && got != "" {
			vtt = got
			fetchedSrcLang = att.srcLang
			fetchedSourceTag = att.sourceTag
			break
		}
		if st > 0 {
			lastStatus = st
		}
	}

	// Layer 2: External fallback (Fribb AniList->IMDB + subtitle addon OpenSubtitles v3) when all stream
	// subtitle URLs failed (403/404/expired) or were unavailable. Prefers native target language first!
	if vtt == "" && h.extSub != nil && payload.AnimeID != "" && payload.Episode > 0 {
		extSubs := h.extSub.Lookup(ctx, payload.AnimeID, payload.Episode)
		var prioritized []fetchAttempt
		for _, es := range extSubs {
			esLang := "en"
			if strings.EqualFold(es.Language, "indonesian") || strings.EqualFold(es.Language, "indonesia") {
				esLang = "id"
			}
			att := fetchAttempt{targetURL: es.URL, referer: es.Referer, srcLang: esLang, sourceTag: "external"}
			if esLang == lang {
				prioritized = append([]fetchAttempt{att}, prioritized...)
			} else {
				prioritized = append(prioritized, att)
			}
		}
		for _, att := range prioritized {
			got, st, _ := h.fetchValidSubtitle(ctx, att.targetURL, att.referer)
			if st == http.StatusOK && got != "" {
				vtt = got
				fetchedSrcLang = att.srcLang
				fetchedSourceTag = att.sourceTag
				break
			}
			if st > 0 {
				lastStatus = st
			}
		}
	}

	if vtt == "" {
		if strictLanguage {
			c.Header("Cache-Control", "no-store")
		}
		c.String(lastStatus, "upstream error")
		return
	}

	if strictLanguage && !subtitle.MatchesVTTLanguage(vtt, fetchedSrcLang) {
		if fetchedSrcLang == "id" {
			fetchedSrcLang = "en"
		} else {
			fetchedSrcLang = "id"
		}
	}

	if canCache && (fetchedSrcLang == "id" || fetchedSrcLang == "en") {
		_ = h.subStore.SaveSubtitleContent(ctx, payload.AnimeID, payload.Episode, fetchedSrcLang, fetchedSourceTag, vtt)
	}

	finalVTT := vtt
	cacheControl := "public, max-age=604800, immutable"
	if lang != fetchedSrcLang {
		translated, trErr := h.translator.TranslateVTT(ctx, vtt, lang)
		if trErr == nil && validLanguage(translated, lang) {
			finalVTT = translated
			if canCache {
				_ = h.subStore.SaveSubtitleContent(ctx, payload.AnimeID, payload.Episode, lang, "translated", finalVTT)
			}
		} else {
			if strictLanguage {
				c.Header("Cache-Control", "no-store")
				c.String(http.StatusBadGateway, "subtitle translation failed")
				return
			}
			// Never poison browser/CDN or permanent DB caches when translation fails or is partial.
			cacheControl = "no-store"
			if errors.Is(trErr, subtitle.ErrPartialTranslation) && subtitle.IsValidWebVTT(translated) {
				finalVTT = translated
			}
		}
	}

	c.Header("Cache-Control", cacheControl)
	c.String(http.StatusOK, finalVTT)
}

func htmlPlayer(proxyPath, sealedToken string) string {
	escapedToken := url.QueryEscape(sealedToken)
	safeProxyAttr := html.EscapeString(proxyPath)
	jsProxyPath, _ := json.Marshal(proxyPath)
	jsToken, _ := json.Marshal(sealedToken)
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>Pandoria Player</title>
  <script src="https://cdn.jsdelivr.net/npm/hls.js@1.5.7/dist/hls.min.js"></script>
  <style>
    * { margin: 0; padding: 0; box-sizing: border-box; }
    body { background: #0b0f19; color: #f3f4f6; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; display: flex; flex-direction: column; align-items: center; justify-content: center; min-height: 100vh; padding: 20px; }
    .player-box { width: 100%%%%; max-width: 960px; background: #111827; border-radius: 12px; overflow: hidden; box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.5); }
    video { width: 100%%%%; height: auto; max-height: 80vh; background: #000; display: block; }
    .bar { padding: 14px 20px; display: flex; justify-content: space-between; align-items: center; font-size: 14px; background: #1f2937; border-top: 1px solid #374151; }
    .badge { background: #3b82f6; color: white; padding: 4px 10px; border-radius: 6px; font-weight: 600; font-size: 12px; }
    .link-btn { color: #9ca3af; text-decoration: none; font-size: 13px; }
    .link-btn:hover { color: #fff; text-decoration: underline; }
  </style>
</head>
<body>
  <div class="player-box">
    <video id="video" controls autoplay playsinline crossorigin="anonymous"></video>
    <div class="bar">
      <div>
        <span><strong>Pandoria Player</strong></span>
        <span class="badge">HLS Active</span>
      </div>
      <a class="link-btn" href="%s?raw=true&t=%s" target="_blank">Raw M3U8</a>
    </div>
  </div>
  <script>
    const video = document.getElementById('video');
    const streamUrl = %s + '?raw=true&t=' + encodeURIComponent(%s);
    if (Hls.isSupported()) {
      const hls = new Hls({ enableWorker: true });
      hls.loadSource(streamUrl);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, function () { video.play().catch(function(){}); });
    } else if (video.canPlayType('application/vnd.apple.mpegurl')) {
      video.src = streamUrl;
      video.addEventListener('loadedmetadata', function () { video.play().catch(function(){}); });
    }
  </script>
</body>
</html>`, safeProxyAttr, escapedToken, string(jsProxyPath), string(jsToken))
}

func (h *Handler) fetchAndServeImage(c *gin.Context, targetURL string, assetKind string) {
	if targetURL == "" {
		c.String(http.StatusNotFound, "image not found")
		return
	}

	accept := c.GetHeader("Accept")
	acceptWebP := strings.Contains(accept, "image/webp") || accept == "" || strings.Contains(accept, "*/*")

	if h.optimizer != nil {
		res, err := h.optimizer.GetOrOptimize(c.Request.Context(), targetURL, assetKind, acceptWebP)
		if err == nil && res != nil {
			if res.Optimized {
				c.Header("Cache-Control", "public, max-age=2592000, s-maxage=2592000, immutable")
			} else {
				c.Header("Cache-Control", "public, max-age=60, s-maxage=60, immutable")
			}
			c.Writer.Header().Add("Vary", "Accept")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("ETag", res.ETag)

			if ifNoneMatch := c.GetHeader("If-None-Match"); ifNoneMatch != "" && (ifNoneMatch == res.ETag || ifNoneMatch == "*") {
				c.Status(http.StatusNotModified)
				return
			}

			c.Header("Content-Type", res.ContentType)
			c.Header("Content-Length", strconv.Itoa(len(res.Data)))
			if c.Request.Method == http.MethodHead {
				c.Status(http.StatusOK)
				return
			}
			_, _ = c.Writer.Write(res.Data)
			return
		}
	}

	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		c.String(http.StatusBadGateway, "bad target")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := h.proxyClient().Do(req)
	if err != nil {
		c.String(http.StatusBadGateway, "fetch error")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		c.Status(resp.StatusCode)
		return
	}

	contentType := resp.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType == "text/html" || mediaType == "image/svg+xml" || mediaType == "application/javascript" || mediaType == "text/javascript" {
		c.String(http.StatusUnsupportedMediaType, "unsupported media type")
		return
	}
	if contentType == "" {
		contentType = "image/jpeg"
	}
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=2592000, immutable")
	c.Writer.Header().Add("Vary", "Accept")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		c.Header("Content-Length", cl)
	}

	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return
	}
	_, _ = io.Copy(c.Writer, io.LimitReader(resp.Body, maxImageFallbackB))
}

func (h *Handler) AnimeImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	asset := c.Param("asset")
	assetKind := "cover"
	if strings.HasPrefix(asset, "banner") {
		assetKind = "banner"
	}
	if raw, ok := wire.GetImageRawURL("anime:" + id + ":" + assetKind); ok && raw != "" {
		h.fetchAndServeImage(c, raw, assetKind)
		return
	}
	anime, err := h.Anime.Detail(c.Request.Context(), id)
	if err != nil || anime == nil {
		c.String(http.StatusNotFound, "anime not found")
		return
	}
	if anime.CoverImage != "" {
		wire.CacheImageRawURL("anime:"+id+":cover", anime.CoverImage)
	}
	if anime.Banner != "" {
		wire.CacheImageRawURL("anime:"+id+":banner", anime.Banner)
	}
	targetURL := anime.CoverImage
	if assetKind == "banner" {
		targetURL = anime.Banner
	}
	h.fetchAndServeImage(c, targetURL, assetKind)
}

func (h *Handler) NovelImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	asset := c.Param("asset")
	assetKind := "cover"
	if strings.HasPrefix(asset, "banner") {
		assetKind = "banner"
	}
	if raw, ok := wire.GetImageRawURL("novel:" + id + ":" + assetKind); ok && raw != "" {
		h.fetchAndServeImage(c, raw, assetKind)
		return
	}
	if h.Novel == nil {
		c.String(http.StatusNotFound, "novel not found")
		return
	}
	novel, err := h.Novel.Detail(c.Request.Context(), id)
	if err != nil || novel == nil {
		c.String(http.StatusNotFound, "novel not found")
		return
	}
	if novel.CoverImage != "" {
		wire.CacheImageRawURL("novel:"+id+":cover", novel.CoverImage)
	}
	if novel.Banner != "" {
		wire.CacheImageRawURL("novel:"+id+":banner", novel.Banner)
	}
	targetURL := novel.CoverImage
	if assetKind == "banner" {
		targetURL = novel.Banner
	}
	h.fetchAndServeImage(c, targetURL, assetKind)
}

func (h *Handler) MovieImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	asset := c.Param("asset")
	assetKind := "cover"
	if strings.HasPrefix(asset, "banner") {
		assetKind = "banner"
	}
	if raw, ok := wire.GetImageRawURL("movie:" + id + ":" + assetKind); ok && raw != "" {
		h.fetchAndServeImage(c, raw, assetKind)
		return
	}
	if h.Movie == nil {
		c.String(http.StatusNotFound, "movie not found")
		return
	}
	movie, err := h.Movie.Detail(c.Request.Context(), id)
	if err != nil || movie == nil {
		c.String(http.StatusNotFound, "movie not found")
		return
	}
	if movie.CoverImage != "" {
		wire.CacheImageRawURL("movie:"+id+":cover", movie.CoverImage)
	}
	if movie.Banner != "" {
		wire.CacheImageRawURL("movie:"+id+":banner", movie.Banner)
	}
	targetURL := movie.CoverImage
	if assetKind == "banner" {
		targetURL = movie.Banner
	}
	h.fetchAndServeImage(c, targetURL, assetKind)
}

func (h *Handler) MediaImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	if raw, ok := wire.GetImageRawURL("media:" + id + ":cover"); ok && raw != "" {
		h.fetchAndServeImage(c, raw, "cover")
		return
	}
	targetURL := ""
	if h.Anime != nil {
		if anime, err := h.Anime.Detail(c.Request.Context(), id); err == nil && anime != nil && anime.CoverImage != "" {
			targetURL = anime.CoverImage
		}
	}
	if targetURL == "" && h.Novel != nil {
		if novel, errN := h.Novel.Detail(c.Request.Context(), id); errN == nil && novel != nil {
			targetURL = novel.CoverImage
		}
	}
	if targetURL != "" {
		wire.CacheImageRawURL("media:"+id+":cover", targetURL)
	}
	h.fetchAndServeImage(c, targetURL, "cover")
}

func (h *Handler) EpisodeImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	epStr := c.Param("ep")
	epStr = strings.TrimSuffix(epStr, ".jpg")
	epStr = strings.TrimSuffix(epStr, ".jpeg")
	epStr = strings.TrimSuffix(epStr, ".png")
	epStr = strings.TrimSuffix(epStr, ".webp")
	epNum, err := strconv.Atoi(epStr)
	if err != nil || epNum <= 0 {
		c.String(http.StatusBadRequest, "invalid episode")
		return
	}
	if raw, ok := wire.GetImageRawURL(fmt.Sprintf("episodes:%s:%d", id, epNum)); ok && raw != "" {
		h.fetchAndServeImage(c, raw, "thumbnail")
		return
	}
	if h.Anime == nil {
		c.String(http.StatusNotFound, "episode not found")
		return
	}
	ep, err := h.Anime.Episode(c.Request.Context(), id, epNum)
	if err != nil || ep == nil {
		c.String(http.StatusNotFound, "episode not found")
		return
	}
	if ep.Thumbnail != "" {
		wire.CacheImageRawURL(fmt.Sprintf("episodes:%s:%d", id, epNum), ep.Thumbnail)
	}
	h.fetchAndServeImage(c, ep.Thumbnail, "thumbnail")
}
