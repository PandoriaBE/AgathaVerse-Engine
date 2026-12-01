package handler

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/delivery/http/dto/request"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/response"
)

func (h *Handler) lookupNovelIsAdult(ctx context.Context, novelID string) bool {
	if h.Novel == nil {
		return false
	}
	lookupCtx, cancel := context.WithTimeout(ctx, adultLookupTimeout)
	defer cancel()
	if n, err := h.Novel.Detail(lookupCtx, novelID); err == nil && n != nil {
		return n.IsAdult
	}
	return false
}

func (h *Handler) lookupMoviegatIsAdult(ctx context.Context, movieID, mediaType string) bool {
	if h.Moviegat == nil {
		return false
	}
	lookupCtx, cancel := context.WithTimeout(ctx, adultLookupTimeout)
	defer cancel()
	if m, err := h.Moviegat.DetailWithType(lookupCtx, movieID, mediaType); err == nil && m != nil {
		return m.IsAdult
	}
	return false
}

// --- Novel History & Bookmarks ---

func (h *Handler) NovelHistoryList(c *gin.Context) {
	var r request.NovelHistoryList
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.NovelHistoryList(c.Request.Context(), c.GetString("userId"), r.NovelID, r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

func (h *Handler) NovelHistorySave(c *gin.Context) {
	var r request.NovelHistorySave
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupNovelIsAdult(c.Request.Context(), r.NovelID)
	err := h.History.NovelHistorySave(c.Request.Context(), c.GetString("userId"), domain.NovelHistory{
		NovelID:       r.NovelID,
		ChapterNumber: r.ChapterNumber,
		Progress:      r.Progress,
	}, isAdult)
	send(c, nil, err)
}

func (h *Handler) NovelHistoryBulkSave(c *gin.Context) {
	var r request.NovelHistoryBulkSave
	if !h.bind(c, &r) {
		return
	}
	items := make([]domain.NovelHistory, 0, len(r.Items))
	uniqueIDs := make([]string, 0, len(r.Items))
	seen := make(map[string]struct{}, len(r.Items))
	for _, it := range r.Items {
		items = append(items, domain.NovelHistory{
			NovelID:       it.NovelID,
			ChapterNumber: it.ChapterNumber,
			Progress:      it.Progress,
		})
		if _, ok := seen[it.NovelID]; !ok {
			seen[it.NovelID] = struct{}{}
			uniqueIDs = append(uniqueIDs, it.NovelID)
		}
	}
	adultMap := make(map[string]bool, len(uniqueIDs))
	if h.Novel != nil && len(uniqueIDs) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 5)
		for _, nid := range uniqueIDs {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if h.lookupNovelIsAdult(c.Request.Context(), id) {
					mu.Lock()
					adultMap[id] = true
					mu.Unlock()
				}
			}(nid)
		}
		wg.Wait()
	}
	err := h.History.NovelHistoryBulkSave(c.Request.Context(), c.GetString("userId"), items, adultMap)
	send(c, nil, err)
}

func (h *Handler) NovelHistoryDelete(c *gin.Context) {
	var r request.NovelDetail
	if !h.bind(c, &r) {
		return
	}
	err := h.History.NovelHistoryDelete(c.Request.Context(), c.GetString("userId"), r.NovelID)
	send(c, nil, err)
}

func (h *Handler) NovelBookmarkAdd(c *gin.Context) {
	var r request.NovelBookmark
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupNovelIsAdult(c.Request.Context(), r.NovelID)
	err := h.History.NovelBookmarkAdd(c.Request.Context(), c.GetString("userId"), r.NovelID, isAdult)
	send(c, nil, err)
}

func (h *Handler) NovelBookmarkDelete(c *gin.Context) {
	var r request.NovelBookmark
	if !h.bind(c, &r) {
		return
	}
	err := h.History.NovelBookmarkDelete(c.Request.Context(), c.GetString("userId"), r.NovelID)
	send(c, nil, err)
}

func (h *Handler) NovelBookmarkList(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.NovelBookmarkList(c.Request.Context(), c.GetString("userId"), r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

func (h *Handler) NovelBookmarkStatus(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	var r request.NovelBookmark
	if !h.bind(c, &r) {
		return
	}
	out, err := h.History.NovelBookmarkStatus(c.Request.Context(), userId, r.NovelID)
	send(c, out, err)
}

// --- Moviegat History & Bookmarks ---

func (h *Handler) MoviegatHistoryList(c *gin.Context) {
	var r request.MoviegatHistoryList
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.MoviegatHistoryList(c.Request.Context(), c.GetString("userId"), r.MovieID, r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

func (h *Handler) MoviegatHistorySave(c *gin.Context) {
	var r request.MoviegatHistorySave
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupMoviegatIsAdult(c.Request.Context(), r.MovieID, r.MediaType)
	err := h.History.MoviegatHistorySave(c.Request.Context(), c.GetString("userId"), domain.MoviegatHistory{
		MovieID:         r.MovieID,
		MediaType:       r.MediaType,
		Season:          r.Season,
		Episode:         r.Episode,
		PositionSeconds: r.PositionSeconds,
		DurationSeconds: r.DurationSeconds,
	}, isAdult)
	send(c, nil, err)
}

func (h *Handler) MoviegatHistoryBulkSave(c *gin.Context) {
	var r request.MoviegatHistoryBulkSave
	if !h.bind(c, &r) {
		return
	}
	items := make([]domain.MoviegatHistory, 0, len(r.Items))
	type idKey struct{ id, mt string }
	unique := make([]idKey, 0, len(r.Items))
	seen := make(map[string]struct{}, len(r.Items))
	for _, it := range r.Items {
		items = append(items, domain.MoviegatHistory{
			MovieID:         it.MovieID,
			MediaType:       it.MediaType,
			Season:          it.Season,
			Episode:         it.Episode,
			PositionSeconds: it.PositionSeconds,
			DurationSeconds: it.DurationSeconds,
		})
		if _, ok := seen[it.MovieID]; !ok {
			seen[it.MovieID] = struct{}{}
			unique = append(unique, idKey{id: it.MovieID, mt: it.MediaType})
		}
	}
	adultMap := make(map[string]bool, len(unique))
	if h.Moviegat != nil && len(unique) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 5)
		for _, k := range unique {
			wg.Add(1)
			go func(ik idKey) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if h.lookupMoviegatIsAdult(c.Request.Context(), ik.id, ik.mt) {
					mu.Lock()
					adultMap[ik.id] = true
					mu.Unlock()
				}
			}(k)
		}
		wg.Wait()
	}
	err := h.History.MoviegatHistoryBulkSave(c.Request.Context(), c.GetString("userId"), items, adultMap)
	send(c, nil, err)
}

func (h *Handler) MoviegatHistoryDelete(c *gin.Context) {
	var r request.MoviegatDetail
	if !h.bind(c, &r) {
		return
	}
	err := h.History.MoviegatHistoryDelete(c.Request.Context(), c.GetString("userId"), r.MovieID)
	send(c, nil, err)
}

func (h *Handler) MoviegatBookmarkAdd(c *gin.Context) {
	var r request.MoviegatBookmark
	if !h.bind(c, &r) {
		return
	}
	isAdult := h.lookupMoviegatIsAdult(c.Request.Context(), r.MovieID, r.MediaType)
	err := h.History.MoviegatBookmarkAdd(c.Request.Context(), c.GetString("userId"), r.MovieID, r.MediaType, isAdult)
	send(c, nil, err)
}

func (h *Handler) MoviegatBookmarkDelete(c *gin.Context) {
	var r request.MoviegatBookmark
	if !h.bind(c, &r) {
		return
	}
	err := h.History.MoviegatBookmarkDelete(c.Request.Context(), c.GetString("userId"), r.MovieID)
	send(c, nil, err)
}

func (h *Handler) MoviegatBookmarkList(c *gin.Context) {
	var r request.Pagination
	if !h.bind(c, &r) {
		return
	}
	r.Defaults()
	out, err := h.History.MoviegatBookmarkList(c.Request.Context(), c.GetString("userId"), r.Page, r.Limit, r.IncludeAdult)
	send(c, out, err)
}

func (h *Handler) MoviegatBookmarkStatus(c *gin.Context) {
	userId := c.GetString("userId")
	if userId == "" {
		response.Error(c, apperror.New(apperror.AuthenticationFailed, nil))
		return
	}
	var r request.MoviegatBookmark
	if !h.bind(c, &r) {
		return
	}
	out, err := h.History.MoviegatBookmarkStatus(c.Request.Context(), userId, r.MovieID)
	send(c, out, err)
}
