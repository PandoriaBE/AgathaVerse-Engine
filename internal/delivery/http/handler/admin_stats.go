package handler

import (
	"errors"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/response"
)

func (h *Handler) SetUserAnalytics(ua *observability.UserAnalytics) {
	h.userAnalytics = ua
}

func (h *Handler) SetDailyAnalytics(da *observability.DailyAnalytics) {
	h.dailyAnalytics = da
}

func (h *Handler) clientPlatform(c *gin.Context) string {
	if p := c.GetString("clientPlatform"); p != "" {
		return p
	}
	return observability.DetectPlatform(
		c.GetHeader("X-Client-Platform"),
		c.GetHeader("Origin"),
		c.GetHeader("Referer"),
		c.GetHeader("User-Agent"),
		c.RemoteIP(),
	)
}

func (h *Handler) recordSearch(c *gin.Context, module, keyword string, total int) {
	if h.dailyAnalytics == nil || strings.TrimSpace(keyword) == "" || h.clientPlatform(c) == "bot" {
		return
	}
	h.dailyAnalytics.RecordSearch(module, keyword, total)
}

func (h *Handler) recordView(c *gin.Context, module, itemID string) {
	if h.dailyAnalytics == nil || strings.TrimSpace(itemID) == "" {
		return
	}
	p := h.clientPlatform(c)
	if p == "bot" {
		return
	}
	h.dailyAnalytics.RecordContentView(module, itemID, p)
}

func (h *Handler) recordPlayOrDNF(c *gin.Context, module, itemID, quality string, err error) {
	if h.dailyAnalytics == nil || strings.TrimSpace(itemID) == "" {
		return
	}
	p := h.clientPlatform(c)
	if p == "bot" {
		return
	}
	if err == nil {
		h.dailyAnalytics.RecordContentPlay(module, itemID, quality)
		return
	}
	if apperror.Map(err).Code == apperror.DataNotFound {
		h.dailyAnalytics.RecordDNF(module, itemID, p)
	}
}

func (h *Handler) AdminUserStats(c *gin.Context) {
	if h.userAnalytics == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	snap, err := h.userAnalytics.Snapshot(c.Request.Context())
	send(c, snap, err)
}

type adminStatsRangeReq struct {
	Days  int `json:"days"`
	Limit int `json:"limit"`
}

func (h *Handler) bindOptionalAdminStatsReq(c *gin.Context) (adminStatsRangeReq, bool) {
	var r adminStatsRangeReq
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&r); err != nil && !errors.Is(err, io.EOF) {
			response.Fail(c, apperror.InvalidParameter)
			return r, false
		}
	}
	if r.Days == 0 {
		r.Days = 7
	}
	if r.Days < 1 || r.Days > 90 {
		response.Fail(c, apperror.InvalidParameter)
		return r, false
	}
	if r.Limit == 0 {
		r.Limit = 20
	}
	if r.Limit < 1 || r.Limit > 100 {
		response.Fail(c, apperror.InvalidParameter)
		return r, false
	}
	return r, true
}

func (h *Handler) AdminOverviewStats(c *gin.Context) {
	if h.dailyAnalytics == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	req, ok := h.bindOptionalAdminStatsReq(c)
	if !ok {
		return
	}
	out, err := h.dailyAnalytics.Overview(c.Request.Context(), req.Days)
	send(c, out, err)
}

func (h *Handler) AdminContentStats(c *gin.Context) {
	if h.dailyAnalytics == nil {
		response.Fail(c, apperror.DatabaseUnavailable)
		return
	}
	req, ok := h.bindOptionalAdminStatsReq(c)
	if !ok {
		return
	}
	out, err := h.dailyAnalytics.Content(c.Request.Context(), req.Days, req.Limit)
	send(c, out, err)
}
