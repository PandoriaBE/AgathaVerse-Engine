package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/delivery/http/dto/request"
	wire "micro_anime/internal/delivery/http/dto/response"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/response"
	"micro_anime/internal/usecase"
)

func (h *Handler) MoviegatSearch(c *gin.Context) {
	var r request.MoviegatSearch
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	r.Keyword = strings.TrimSpace(r.Keyword)
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	sortParam := r.Sort
	if sortParam == "" && r.Keyword == "" {
		sortParam = "popularity"
	}
	mediaType := r.MediaType
	if mediaType == "" && strings.EqualFold(r.Region, "kdrama") {
		mediaType = "tv"
	}
	out, err := h.Moviegat.List(c.Request.Context(), domain.MoviegatQuery{
		Keyword:      r.Keyword,
		MediaType:    mediaType,
		Region:       r.Region,
		Country:      r.Country,
		Genres:       r.Genres,
		Year:         r.Year,
		Sort:         sortParam,
		Page:         r.Page,
		Limit:        r.Limit,
		IncludeAdult: r.IncludeAdult,
	})
	if err == nil && r.Keyword != "" {
		h.recordSearch(c, "moviegat", r.Keyword, len(out.Items))
	}
	send(c, out, err)
}

func (h *Handler) MoviegatKDrama(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Moviegat.List(c.Request.Context(), domain.MoviegatQuery{
		MediaType:    "tv",
		Region:       "kdrama",
		Sort:         "popularity",
		Page:         r.Page,
		Limit:        r.Limit,
		IncludeAdult: r.IncludeAdult,
	})
	send(c, out, err)
}

func (h *Handler) MoviegatSeries(c *gin.Context) {
	var r request.MoviegatSearch
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	r.Keyword = strings.TrimSpace(r.Keyword)
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	sortParam := r.Sort
	if sortParam == "" && r.Keyword == "" {
		sortParam = "popularity"
	}
	out, err := h.Moviegat.List(c.Request.Context(), domain.MoviegatQuery{
		Keyword:      r.Keyword,
		MediaType:    "tv",
		Region:       r.Region,
		Country:      r.Country,
		Genres:       r.Genres,
		Year:         r.Year,
		Sort:         sortParam,
		Page:         r.Page,
		Limit:        r.Limit,
		IncludeAdult: r.IncludeAdult,
	})
	if err == nil && r.Keyword != "" {
		h.recordSearch(c, "moviegat_series", r.Keyword, len(out.Items))
	}
	send(c, out, err)
}

func (h *Handler) MoviegatEpisodes(c *gin.Context) {
	var r request.MoviegatEpisodes
	if !h.bind(c, &r) {
		return
	}
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	season := r.Season
	if season <= 0 {
		season = 1
	}
	out, err := h.Moviegat.Episodes(c.Request.Context(), r.MovieID, season)
	send(c, out, err)
}

func (h *Handler) MoviegatRegion(region string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Pagination
		if !h.bind(c, &r) {
			return
		}
		r.Defaults()
		if h.Moviegat == nil {
			response.Fail(c, apperror.MetadataUnavailable)
			return
		}
		out, err := h.Moviegat.List(c.Request.Context(), domain.MoviegatQuery{
			MediaType:    "movie",
			Region:       region,
			Sort:         "popularity",
			Page:         r.Page,
			Limit:        r.Limit,
			IncludeAdult: r.IncludeAdult,
		})
		send(c, out, err)
	}
}

func (h *Handler) MoviegatList(sort string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.Pagination
		if !h.bind(c, &r) {
			return
		}
		r.Defaults()
		if h.Moviegat == nil {
			response.Fail(c, apperror.MetadataUnavailable)
			return
		}
		out, err := h.Moviegat.List(c.Request.Context(), domain.MoviegatQuery{
			MediaType:    "movie",
			Sort:         sort,
			Page:         r.Page,
			Limit:        r.Limit,
			IncludeAdult: r.IncludeAdult,
		})
		send(c, out, err)
	}
}

func (h *Handler) MoviegatGenres(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Moviegat.Genres(c.Request.Context())
	send(c, out, err)
}

func (h *Handler) MoviegatDetail(c *gin.Context) {
	var r request.MoviegatDetail
	if !h.bind(c, &r) {
		return
	}
	if h.Moviegat == nil {
		response.Fail(c, apperror.MetadataUnavailable)
		return
	}
	out, err := h.Moviegat.DetailWithType(c.Request.Context(), r.MovieID, r.MediaType)
	if err == nil && out != nil {
		mod := "moviegat"
		if strings.EqualFold(r.MediaType, "tv") {
			mod = "moviegat_series"
		}
		h.recordView(c, mod, r.MovieID)
	}
	send(c, out, err)
}

func (h *Handler) MoviegatPlayback(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var r request.MoviegatPlayback
		if !h.bind(c, &r) {
			return
		}
		if h.Moviegat == nil {
			response.Fail(c, apperror.MetadataUnavailable)
			return
		}
		isTV := strings.EqualFold(r.MediaType, "tv") || r.Season > 0 || r.Episode > 0
		switch operation {
		case "stream":
			if isTV {
				out, err := h.Moviegat.SeriesStream(c.Request.Context(), r.MovieID, r.Season, r.Episode, r.Quality)
				q := r.Quality
				if out != nil && out.Quality != "" {
					q = out.Quality
				}
				h.recordPlayOrDNF(c, "moviegat_series", fmt.Sprintf("%s:s%de%d", r.MovieID, max(1, r.Season), max(1, r.Episode)), q, err)
				send(c, out, err)
				return
			}
			out, err := h.Moviegat.Stream(c.Request.Context(), r.MovieID, r.Quality)
			q := r.Quality
			if out != nil && out.Quality != "" {
				q = out.Quality
			}
			h.recordPlayOrDNF(c, "moviegat", r.MovieID, q, err)
			send(c, out, err)
		case "qualities":
			if isTV {
				out, err := h.Moviegat.SeriesQualities(c.Request.Context(), r.MovieID, r.Season, r.Episode)
				send(c, out, err)
				return
			}
			out, err := h.Moviegat.Qualities(c.Request.Context(), r.MovieID)
			send(c, out, err)
		case "subtitles":
			if isTV {
				out, err := h.Moviegat.SeriesSubtitles(c.Request.Context(), r.MovieID, r.Season, r.Episode)
				send(c, out, err)
				return
			}
			out, err := h.Moviegat.Subtitles(c.Request.Context(), r.MovieID)
			send(c, out, err)
		default:
			response.Fail(c, apperror.InvalidParameter)
		}
	}
}

func (h *Handler) MoviegatStreamSave(c *gin.Context) {
	var r request.MoviegatStreamSave
	if !h.bind(c, &r) {
		return
	}
	if h.Moviegat == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	qMap := make(map[string]domain.MoviegatQualitySource, len(r.QualityStreams))
	for k, v := range r.QualityStreams {
		qMap[k] = domain.MoviegatQualitySource{
			URL:     v.URL,
			Referer: v.Referer,
			Audio:   v.Audio,
		}
	}
	subs := make([]domain.Subtitle, 0, len(r.Subtitles))
	for _, s := range r.Subtitles {
		subs = append(subs, domain.Subtitle{
			Language: s.Language,
			URL:      s.URL,
			Referer:  s.Referer,
		})
	}
	rec := &domain.MoviegatStreamRecord{
		MovieID:        r.MovieID,
		Season:         r.Season,
		Episode:        r.Episode,
		StreamURL:      r.StreamURL,
		Quality:        r.Quality,
		QualityStreams: qMap,
		Subtitles:      subs,
		Referer:        r.Referer,
		ExpiresAt:      r.ExpiresAt,
	}
	isTV := strings.EqualFold(r.MediaType, "tv") || r.Season > 0 || r.Episode > 0
	if isTV {
		err := h.Moviegat.SaveSeriesStream(c.Request.Context(), rec)
		season := r.Season
		if season <= 0 {
			season = 1
		}
		episode := r.Episode
		if episode <= 0 {
			episode = 1
		}
		send(c, map[string]any{"saved": true, "movieId": r.MovieID, "mediaType": "tv", "season": season, "episode": episode}, err)
		return
	}
	err := h.Moviegat.SaveStream(c.Request.Context(), rec)
	send(c, map[string]any{"saved": true, "movieId": r.MovieID, "mediaType": "movie"}, err)
}

func (h *Handler) MoviegatImageProxy(c *gin.Context) {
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
	if raw, ok := wire.GetImageRawURL("moviegat:" + id + ":" + assetKind); ok && raw != "" {
		h.fetchAndServeImage(c, raw, assetKind)
		return
	}
	if h.Moviegat == nil {
		c.String(http.StatusNotFound, "movie not found")
		return
	}
	item, err := h.Moviegat.DetailWithType(c.Request.Context(), id, "movie")
	if err != nil || item == nil {
		item, err = h.Moviegat.DetailWithType(c.Request.Context(), id, "tv")
	}
	if err != nil || item == nil {
		c.String(http.StatusNotFound, "movie not found")
		return
	}
	if item.CoverImage != "" {
		wire.CacheImageRawURL("moviegat:"+id+":cover", item.CoverImage)
	}
	if item.Banner != "" {
		wire.CacheImageRawURL("moviegat:"+id+":banner", item.Banner)
	}
	targetURL := item.CoverImage
	if assetKind == "banner" {
		targetURL = item.Banner
	}
	h.fetchAndServeImage(c, targetURL, assetKind)
}

func (h *Handler) MoviegatEpisodeImageProxy(c *gin.Context) {
	id := c.Param("id")
	if !usecase.ValidID(id) {
		c.String(http.StatusBadRequest, "invalid id")
		return
	}
	season, errS := strconv.Atoi(c.Param("season"))
	epStr := c.Param("ep")
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
		epStr = strings.TrimSuffix(epStr, ext)
	}
	epNum, errE := strconv.Atoi(epStr)
	if errS != nil || errE != nil || season <= 0 || epNum <= 0 {
		c.String(http.StatusBadRequest, "invalid episode")
		return
	}
	cacheKey := fmt.Sprintf("moviegat-ep:%s:%d:%d", id, season, epNum)
	if raw, ok := wire.GetImageRawURL(cacheKey); ok && raw != "" {
		h.fetchAndServeImage(c, raw, "thumbnail")
		return
	}
	if h.Moviegat == nil {
		c.String(http.StatusNotFound, "episode not found")
		return
	}
	eps, err := h.Moviegat.Episodes(c.Request.Context(), id, season)
	if err != nil {
		c.String(http.StatusNotFound, "episode not found")
		return
	}
	var targetURL string
	for _, ep := range eps {
		if ep.Thumbnail != "" {
			wire.CacheImageRawURL(fmt.Sprintf("moviegat-ep:%s:%d:%d", id, season, ep.Episode), ep.Thumbnail)
		}
		if ep.Episode == epNum {
			targetURL = ep.Thumbnail
		}
	}
	h.fetchAndServeImage(c, targetURL, "thumbnail")
}
