package hybrid

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/sources"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/streamtoken"
	"net/url"
	"strings"
	"testing"
)

type dummyMetadata struct{}

func (dummyMetadata) List(context.Context, domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{}, nil
}
func (dummyMetadata) Detail(context.Context, string) (*domain.Anime, error) {
	return &domain.Anime{AnimeID: "20", Title: "Naruto"}, nil
}
func (dummyMetadata) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, nil
}

func TestPlaybackProvider_UnavailableExtractor(t *testing.T) {
	p := New(nil, dummyMetadata{}, nil, "https://agstudio.web.id")
	_, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if err == nil {
		t.Fatal("expected error with nil extractor and empty db")
	}

	job, err := p.Start(context.Background(), "user1", domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if err != nil || job.Status != "completed" {
		t.Fatalf("unexpected job result: %v, %v", job, err)
	}
}

func TestProxyURL(t *testing.T) {
	sealer := streamtoken.New("test-secret")
	p := New(nil, dummyMetadata{}, nil, "https://pandoria.web.id")
	p.SetTokenSealer(sealer)
	got := p.proxyURL("https://cdn.example.com/stream.m3u8")
	if !strings.HasPrefix(got, "https://pandoria.web.id/stream/proxy?t=") {
		t.Fatalf("expected sealed proxyURL prefix, got %q", got)
	}
	if strings.Contains(got, "cdn.example.com") || strings.Contains(got, "url=") {
		t.Fatalf("proxyURL leaked upstream host or plaintext url param: %q", got)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := sealer.Open(parsed.Query().Get("t"))
	if err != nil || payload.URL != "https://cdn.example.com/stream.m3u8" {
		t.Fatalf("unexpected sealed payload: %+v, err=%v", payload, err)
	}

	pEmpty := New(nil, dummyMetadata{}, nil, "")
	pEmpty.SetTokenSealer(sealer)
	gotEmpty := pEmpty.proxyURL("https://cdn.example.com/stream.m3u8")
	if !strings.HasPrefix(gotEmpty, "/stream/proxy?t=") || strings.Contains(gotEmpty, "cdn.example.com") {
		t.Fatalf("expected relative sealed proxyURL, got %q", gotEmpty)
	}
}

type fallbackMetadata struct{}

func (fallbackMetadata) List(context.Context, domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{}, nil
}
func (fallbackMetadata) Detail(context.Context, string) (*domain.Anime, error) {
	return &domain.Anime{
		AnimeID:           "16498",
		Title:             "Shingeki no Kyojin (TV)",
		AlternativeTitles: []string{"Attack on Titan", "進撃の巨人"},
	}, nil
}
func (fallbackMetadata) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, nil
}

type mockExtractor struct {
	attempted []string
}

func (m *mockExtractor) Extract(ctx context.Context, title string, episode int) (*sources.ExtractedStream, error) {
	m.attempted = append(m.attempted, title)
	if title == "Attack on Titan" {
		return &sources.ExtractedStream{
			Stream: &domain.Stream{
				URL:     "https://cdn.example.com/aot.m3u8",
				Quality: "1080p",
			},
			Qualities: []string{"1080p", "720p"},
			Referer:   "https://origin.example.net/",
		}, nil
	}
	return nil, apperror.New(apperror.ExtractorInvalidResponse, nil)
}

func TestPlaybackProvider_MultiTitleFallback(t *testing.T) {
	sealer := streamtoken.New("test-secret")
	mock := &mockExtractor{}
	p := New(nil, fallbackMetadata{}, mock, "https://pandoria.web.id")
	p.SetTokenSealer(sealer)
	stream, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "16498", Episode: 1})
	if err != nil {
		t.Fatalf("expected success with fallback title, got error: %v", err)
	}
	if stream == nil || !strings.HasPrefix(stream.URL, "https://pandoria.web.id/stream/proxy?t=") || strings.Contains(stream.URL, "cdn.example.com") {
		t.Fatalf("unexpected or leaking stream result: %v", stream)
	}
	parsed, _ := url.Parse(stream.URL)
	payload, err := sealer.Open(parsed.Query().Get("t"))
	if err != nil || payload.URL != "https://cdn.example.com/aot.m3u8" {
		t.Fatalf("expected sealed aot.m3u8 payload, got %+v err=%v", payload, err)
	}
	// Verify that the first title was attempted before falling back to the second
	if len(mock.attempted) < 2 {
		t.Fatalf("expected multiple title attempts, got: %v", mock.attempted)
	}
}

func TestAdjustURLQuality(t *testing.T) {
	raw := "https://mirror.example.net/p/scxqicy/8rpzrvje26/7scthryc6w/nz3gcl79lm63a3/480/index.m3u8"
	got1080 := adjustURLQuality(raw, "1080p")
	if !strings.Contains(got1080, "/1080/") {
		t.Fatalf("expected /1080/ in url, got: %s", got1080)
	}

	got720 := adjustURLQuality(raw, "720p")
	if !strings.Contains(got720, "/720/") {
		t.Fatalf("expected /720/ in url, got: %s", got720)
	}

	// Encoded proxy url preserves encoded query params while updating resolution
	encoded := "https://agstudio.web.id/api/v1/anime/stream/proxy?url=https%3A%2F%2Fmirror.example.net%2Fp%2F480%2Findex.m3u8"
	gotProxied := adjustURLQuality(encoded, "1080p")
	if !strings.Contains(gotProxied, "%2F1080%2F") || strings.Contains(gotProxied, "/api/v1/anime/stream/proxy") {
		t.Fatalf("expected clean proxy and %%2F1080%%2F, got: %s", gotProxied)
	}
}

type qualityExtractor struct{}

func (qualityExtractor) Extract(ctx context.Context, title string, episode int) (*sources.ExtractedStream, error) {
	return &sources.ExtractedStream{
		Stream: &domain.Stream{
			URL:     "https://cdn.example.com/1080.m3u8",
			Quality: "1080p",
		},
		Qualities: []string{"1080p", "720p", "480p"},
		QualityStreams: map[string]string{
			"1080p": "https://cdn.example.com/1080.m3u8",
			"720p":  "https://cdn.example.com/720.m3u8",
			"480p":  "https://cdn.example.com/480.m3u8",
		},
	}, nil
}

func TestPlaybackProvider_QualitySelection(t *testing.T) {
	sealer := streamtoken.New("test-secret")
	p := New(nil, dummyMetadata{}, qualityExtractor{}, "https://pandoria.web.id")
	p.SetTokenSealer(sealer)

	// 1. Default / auto picks 1080p
	streamDefault, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if err != nil || streamDefault.Quality != "1080p" {
		t.Fatalf("expected 1080p as default, got: %v, err: %v", streamDefault, err)
	}

	// 2. Request 720p specifically
	stream720, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1, Quality: "720p"})
	if err != nil || stream720.Quality != "720p" {
		t.Fatalf("expected 720p stream, got: %v, err: %v", stream720, err)
	}
	if strings.Contains(stream720.URL, "cdn.example.com") {
		t.Fatalf("720p stream URL leaked upstream host: %s", stream720.URL)
	}
	parsed720, _ := url.Parse(stream720.URL)
	payload720, err := sealer.Open(parsed720.Query().Get("t"))
	if err != nil || payload720.URL != "https://cdn.example.com/720.m3u8" {
		t.Fatalf("expected sealed 720.m3u8 payload, got %+v err=%v", payload720, err)
	}

	// 3. Qualities returns available resolutions
	qualities, err := p.Qualities(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if err != nil || len(qualities) < 3 || qualities[0] != "1080p" {
		t.Fatalf("expected qualities starting with 1080p, got: %v, err: %v", qualities, err)
	}
}

func TestBuildSubtitles_PropagatesPerSubRefererAndSealsOpaqueURL(t *testing.T) {
	sealer := streamtoken.New("test-secret")
	p := New(nil, dummyMetadata{}, nil, "https://pandoria.web.id")
	p.SetTokenSealer(sealer)

	// Empty subtitles returns empty slice (no fake placeholder)
	if empty := p.buildSubtitles(nil, "https://cdn-a.example.net/", "151807", 2); len(empty) != 0 {
		t.Fatalf("expected empty slice when no subtitles exist, got %+v", empty)
	}

	// Cross-server subtitle keeps its own referer (cdn-b.example.net) rather than video's (cdn-a.example.net)
	subs := p.buildSubtitles([]domain.Subtitle{
		{Language: "English", URL: "https://cdn-d.example.net/sub/eng-2.vtt", Referer: "https://cdn-b.example.net/"},
		{Language: "English", URL: "https://cdn-a.example.net/sub/alt.vtt", Referer: "https://cdn-a.example.net/"},
	}, "https://cdn-a.example.net/", "151807", 2)
	if len(subs) != 2 || subs[0].Language != "Indonesian" || subs[1].Language != "English" {
		t.Fatalf("expected [Indonesian, English], got %+v", subs)
	}
	for idx, s := range subs {
		if !strings.HasPrefix(s.URL, "https://pandoria.web.id/stream/subtitle?t=") {
			t.Fatalf("expected sealed subtitle url, got %s", s.URL)
		}
		if strings.Contains(s.URL, "cdn-d.example") || strings.Contains(s.URL, "cdn-b.example") || strings.Contains(s.URL, "cdn-a.example") {
			t.Fatalf("subtitle URL leaked upstream host: %s", s.URL)
		}
		parsed, _ := url.Parse(s.URL)
		payload, err := sealer.Open(parsed.Query().Get("t"))
		if err != nil {
			t.Fatalf("failed to open sealed sub token: %v", err)
		}
		wantLang := "id"
		if idx == 1 {
			wantLang = "en"
		}
		if payload.URL != "https://cdn-d.example.net/sub/eng-2.vtt" || payload.Referer != "https://cdn-b.example.net/" || payload.Lang != wantLang || payload.AnimeID != "151807" || payload.Episode != 2 || len(payload.Fallback) != 1 {
			t.Fatalf("unexpected sealed sub payload: %+v", payload)
		}
	}

	unwrapped := unwrapRawStreamURL("https://agstudio.web.id/stream/proxy?url=https://mirror.example.net/p/a/1080/index.m3u8&sub=foo")
	if unwrapped != "https://mirror.example.net/p/a/1080/index.m3u8" {
		t.Fatalf("unexpected unwrapped stream url: %q", unwrapped)
	}
}
