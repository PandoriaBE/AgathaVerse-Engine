package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/platform/streamtoken"
)

type cachedEnglishUnderID struct{}

func (cachedEnglishUnderID) GetSubtitleContent(_ context.Context, _ string, _ int, lang string) (string, bool, error) {
	if lang == "id" {
		return "WEBVTT\n\n00:00:01.000 --> 00:00:04.000\n" + strings.Repeat("What have you done with the money? ", 5), true, nil
	}
	return "", false, nil
}

func (cachedEnglishUnderID) SaveSubtitleContent(context.Context, string, int, string, string, string) error {
	return nil
}

func TestMoviegatSubtitleRejectsWrongLanguageInCache(t *testing.T) {
	h := New(nil, nil, nil, nil, nil, nil)
	defer h.Close()
	h.SetSubtitleFallback(cachedEnglishUnderID{}, nil)
	token, err := h.SealStreamToken(streamtoken.Payload{URL: "cache://db", AnimeID: "mg:211505", Episode: 1, Lang: "id", Source: "id"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/stream/subtitle?t="+token, nil)
	h.StreamSubtitle(c)
	if rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "WEBVTT") {
		t.Fatalf("served invalid subtitle: HTTP %d, cache = %q, body = %q", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
}
