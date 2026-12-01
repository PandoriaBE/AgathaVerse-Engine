//go:build internet

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"micro_anime/internal/app"
	"micro_anime/internal/config"
	"micro_anime/internal/infrastructure/provider/anilist"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLiveAniList(t *testing.T) {
	client := anilist.New("https://graphql.anilist.co", 15*time.Second)
	anime, err := client.Detail(context.Background(), "20")
	if err != nil {
		t.Fatal(err)
	}
	if anime.AnimeID != "20" || anime.Title == "" {
		t.Fatal(anime)
	}
}

func TestLiveHTTPMetadata(t *testing.T) {
	t.Setenv("EXTRACTOR_ENABLED", "false")
	t.Setenv("APP_ENV", "development")
	t.Setenv("REDIS_ENABLED", "false")
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	server, cleanup, err := app.Bootstrap(context.Background(), c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, tc := range []struct{ path, body string }{{"search", `{"keyword":"naruto","page":1,"limit":2}`}, {"detail", `{"animeId":"20"}`}, {"trending", `{"limit":2}`}, {"recent", `{"limit":2}`}, {"episodes", `{"animeId":"20"}`}} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/anime/"+tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			server.Handler.ServeHTTP(w, req)
			var out map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || len(out) != 3 || out["responseCode"] != "00" {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestLiveSoloLevelingResolved(t *testing.T) {
	t.Setenv("EXTRACTOR_ENABLED", "false")
	t.Setenv("APP_ENV", "development")
	t.Setenv("REDIS_ENABLED", "false")
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	server, cleanup, err := app.Bootstrap(context.Background(), c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	// 1. Check Solo Leveling Season 1 detail has duration: 24 and enriched relations
	{
		req := httptest.NewRequest("POST", "/api/v1/anime/detail", bytes.NewBufferString(`{"animeId":"151807"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		var out struct {
			ResponseCode string `json:"responseCode"`
			ResponseData struct {
				Duration  int `json:"duration"`
				Relations []struct {
					ID            int    `json:"id"`
					Type          string `json:"type"`
					Format        string `json:"format"`
					TotalChapters int    `json:"totalChapters"`
					CoverImage    string `json:"coverImage"`
				} `json:"relations"`
			} `json:"responseData"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.ResponseCode != "00" {
			t.Fatalf("expected 00, got %s: %s", out.ResponseCode, w.Body.String())
		}
		if out.ResponseData.Duration != 24 {
			t.Errorf("expected duration 24, got %d", out.ResponseData.Duration)
		}
		foundManga := false
		for _, rel := range out.ResponseData.Relations {
			if rel.ID == 105398 {
				foundManga = true
				if !strings.HasSuffix(rel.CoverImage, "/images/media/105398/cover.jpg") {
					t.Errorf("expected wrapped relation coverImage, got %s", rel.CoverImage)
				}
				if rel.TotalChapters != 201 {
					t.Errorf("expected relation totalChapters 201, got %d", rel.TotalChapters)
				}
				if rel.Format != "MANHWA" {
					t.Errorf("expected format MANHWA, got %s", rel.Format)
				}
			}
		}
		if !foundManga {
			t.Errorf("expected to find relation 105398")
		}

		// Verify image proxy returns 200
		reqImg := httptest.NewRequest("GET", "/images/anime/151807/cover.jpg", nil)
		wImg := httptest.NewRecorder()
		server.Handler.ServeHTTP(wImg, reqImg)
		if wImg.Code != 200 || !strings.HasPrefix(wImg.Header().Get("Content-Type"), "image/") {
			t.Fatalf("expected 200 and image/* for anime cover proxy, got %d %s", wImg.Code, wImg.Header().Get("Content-Type"))
		}
	}

	// 2. Check Solo Leveling Season 1 episodes: must return Episode 1 in asc order
	{
		req := httptest.NewRequest("POST", "/api/v1/anime/episodes", bytes.NewBufferString(`{"animeId":"151807","order":"asc"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		var out struct {
			ResponseCode string `json:"responseCode"`
			ResponseData struct {
				Items []struct {
					Episode         int    `json:"episode"`
					Title           string `json:"title"`
					Thumbnail       string `json:"thumbnail"`
					DurationSeconds int    `json:"durationSeconds"`
					AiredAt         string `json:"airedAt"`
				} `json:"items"`
			} `json:"responseData"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.ResponseCode != "00" {
			t.Fatalf("expected 00, got %s: %s", out.ResponseCode, w.Body.String())
		}
		if len(out.ResponseData.Items) == 0 {
			t.Fatalf("expected episodes for Solo Leveling S1, got 0")
		}
		ep1 := out.ResponseData.Items[0]
		if ep1.Episode != 1 {
			t.Fatalf("expected episode 1 first in asc order, got %d", ep1.Episode)
		}
		if ep1.Title == "" {
			t.Errorf("expected episode 1 title to not be empty")
		}
		if !strings.HasSuffix(ep1.Thumbnail, "/images/episodes/151807/1.jpg") {
			t.Errorf("expected wrapped thumbnail, got %s", ep1.Thumbnail)
		}
		if ep1.DurationSeconds <= 0 {
			t.Errorf("expected episode 1 durationSeconds > 0, got %d", ep1.DurationSeconds)
		}

		// Verify episode thumbnail proxy returns 200
		reqEpImg := httptest.NewRequest("GET", "/images/episodes/151807/1.jpg", nil)
		wEpImg := httptest.NewRecorder()
		server.Handler.ServeHTTP(wEpImg, reqEpImg)
		if wEpImg.Code != 200 || !strings.HasPrefix(wEpImg.Header().Get("Content-Type"), "image/") {
			t.Fatalf("expected 200 and image/* for episode thumbnail proxy, got %d %s", wEpImg.Code, wEpImg.Header().Get("Content-Type"))
		}
	}

	// 3. Check Episode Detail for Season 1 Episode 1: must return 00 (not ENF)
	{
		req := httptest.NewRequest("POST", "/api/v1/anime/episode/detail", bytes.NewBufferString(`{"animeId":"151807","episode":1}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		var out struct {
			ResponseCode string `json:"responseCode"`
			ResponseData struct {
				Episode int `json:"episode"`
			} `json:"responseData"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.ResponseCode != "00" || out.ResponseData.Episode != 1 {
			t.Fatalf("expected 00 and episode 1, got code %s: %s", out.ResponseCode, w.Body.String())
		}
	}

	// 4. Check Novel Detail 105398: totalChapters must be 201
	{
		req := httptest.NewRequest("POST", "/api/v1/novel/detail", bytes.NewBufferString(`{"novelId":"105398"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, req)
		var out struct {
			ResponseCode string `json:"responseCode"`
			ResponseData struct {
				TotalChapters int `json:"totalChapters"`
			} `json:"responseData"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.ResponseCode != "00" {
			t.Fatalf("expected 00, got %s: %s", out.ResponseCode, w.Body.String())
		}
		if out.ResponseData.TotalChapters != 201 {
			t.Errorf("expected novel 105398 totalChapters 201, got %d", out.ResponseData.TotalChapters)
		}
	}
}
