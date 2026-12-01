package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/streamtoken"
)

const testEnglish = "WEBVTT\n\n00:00:01.000 --> 00:00:04.000\nYou have the key and this is what you have.\n"
const testIndonesian = "WEBVTT\n\n00:00:01.000 --> 00:00:04.000\nKamu sudah punya kunci yang harus kamu simpan.\n"

type animeSubtitleTestStore map[string]string

func (s animeSubtitleTestStore) GetSubtitleContent(_ context.Context, _ string, _ int, lang string) (string, bool, error) {
	v, ok := s[lang]
	return v, ok, nil
}

func (s animeSubtitleTestStore) SaveSubtitleContent(_ context.Context, _ string, _ int, lang, _, content string) error {
	s[lang] = content
	return nil
}

type animeSubtitleTestFinder struct {
	url   string
	langs []string
}

func (f *animeSubtitleTestFinder) Lookup(context.Context, string, int) []domain.Subtitle {
	return []domain.Subtitle{{Language: "Indonesian", URL: f.url}}
}

func (f *animeSubtitleTestFinder) LookupMissing(ctx context.Context, animeID string, episode int, languages string) []domain.Subtitle {
	f.langs = append(f.langs, languages)
	return f.Lookup(ctx, animeID, episode)
}

func TestAnimeSubtitleDownloadsMissingNativeTrackAndCachesIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testIndonesian))
	}))
	defer srv.Close()
	h := New(nil, nil, nil, nil, nil, nil)
	defer h.Close()
	h.SetAllowPrivateProxy(true)
	finder := &animeSubtitleTestFinder{url: srv.URL}
	store := animeSubtitleTestStore{"en": testEnglish}
	h.SetSubtitleFallback(store, finder)
	token, err := h.SealStreamToken(streamtoken.Payload{URL: "cache://db", AnimeID: "213457", Episode: 5, Lang: "id", Source: "en", AnimeSubtitle: true})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/stream/subtitle?t="+token, nil)
		h.StreamSubtitle(c)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Kamu sudah") {
			t.Fatalf("HTTP %d, body %q", rec.Code, rec.Body.String())
		}
	}
	if len(finder.langs) != 1 || finder.langs[0] != "ID" || !strings.Contains(store["id"], "Kamu sudah") {
		t.Fatalf("targeted lookups %v, stored ID %q", finder.langs, store["id"])
	}
}

type notifyingAnimeSubtitleStore struct {
	mu    sync.Mutex
	cache animeSubtitleTestStore
	saved chan string
}

func (s *notifyingAnimeSubtitleStore) GetSubtitleContent(_ context.Context, _ string, _ int, lang string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.cache[lang]
	return v, ok, nil
}

func (s *notifyingAnimeSubtitleStore) SaveSubtitleContent(_ context.Context, _ string, _ int, lang, _, content string) error {
	s.mu.Lock()
	s.cache[lang] = content
	s.mu.Unlock()
	s.saved <- lang
	return nil
}

func TestAnimeSubtitleQueueFillsOnlyMissingLanguage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testIndonesian))
	}))
	defer srv.Close()
	h := New(nil, nil, nil, nil, nil, nil)
	h.SetAllowPrivateProxy(true)
	finder := &animeSubtitleTestFinder{url: srv.URL}
	store := &notifyingAnimeSubtitleStore{cache: animeSubtitleTestStore{"en": testEnglish}, saved: make(chan string, 2)}
	h.SetSubtitleFallback(store, finder)
	defer h.Close()
	request := domain.PlaybackRequest{AnimeID: "97940", Episode: 2}
	h.queueAnimeSubtitles(request, nil)
	h.queueAnimeSubtitles(request, nil)
	select {
	case lang := <-store.saved:
		if lang != "id" {
			t.Fatalf("saved %q, want id", lang)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing subtitle was not saved")
	}
	h.Close()
	if len(finder.langs) != 1 || finder.langs[0] != "ID" {
		t.Fatalf("provider called for %v, want ID once", finder.langs)
	}
}

func TestAnimeSubtitleDoesNotReturnEnglishAsIndonesian(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testEnglish))
	}))
	defer srv.Close()
	h := New(nil, nil, nil, nil, nil, nil)
	defer h.Close()
	h.SetAllowPrivateProxy(true)
	store := animeSubtitleTestStore{"en": testEnglish}
	h.SetSubtitleFallback(store, &animeSubtitleTestFinder{url: srv.URL})
	token, err := h.SealStreamToken(streamtoken.Payload{URL: "cache://db", AnimeID: "213457", Episode: 9, Lang: "id", Source: "en", AnimeSubtitle: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/stream/subtitle?t="+token, nil)
	h.StreamSubtitle(c)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Cache-Control") != "no-store" || store["id"] != "" {
		t.Fatalf("HTTP %d, cache %q, stored ID %q", rec.Code, rec.Header().Get("Cache-Control"), store["id"])
	}
}
