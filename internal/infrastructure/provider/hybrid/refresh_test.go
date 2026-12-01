package hybrid

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/sources"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/apperror"
)

type refreshExtractorFunc func(context.Context, string, int) (*sources.ExtractedStream, error)

func (f refreshExtractorFunc) Extract(ctx context.Context, title string, episode int) (*sources.ExtractedStream, error) {
	return f(ctx, title, episode)
}

type refreshMetadata struct {
	dummyMetadata
	anime domain.Anime
}

func (m refreshMetadata) Detail(context.Context, string) (*domain.Anime, error) {
	return &m.anime, nil
}

func TestPlaybackReturnsENFForEpisodeOutsideKnownRange(t *testing.T) {
	p := New(nil, refreshMetadata{anime: domain.Anime{Title: "Anime", Status: "FINISHED", TotalEpisodes: 12}},
		refreshExtractorFunc(func(context.Context, string, int) (*sources.ExtractedStream, error) {
			t.Error("extractor must not run for an episode outside the known range")
			return nil, nil
		}), "")
	_, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 13})
	if got := apperror.Map(err).Code; got != apperror.EpisodeNotFound {
		t.Fatalf("playback code = %s, want ENF", got)
	}
}

type refreshMemoryStore struct {
	mu      sync.Mutex
	record  *episodeSource
	saves   int
	saveErr error
}

func (s *refreshMemoryStore) GetStreamWithQualities(context.Context, string, int) (*domain.Stream, []domain.Subtitle, map[string]repository.QualitySource, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record == nil {
		return nil, nil, nil, "", nil
	}
	exp, _ := time.Parse(time.RFC3339, s.record.stream.ExpiresAt)
	if !exp.After(time.Now()) {
		return nil, nil, nil, "", nil
	}
	stream := *s.record.stream
	return &stream, s.record.subtitles, s.record.qualities, s.record.referer, nil
}

func (s *refreshMemoryStore) SaveStreamWithQualities(_ context.Context, _ string, _ int, stream *domain.Stream, subs []domain.Subtitle, qualities map[string]repository.QualitySource, referer string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveErr != nil {
		return s.saveErr
	}
	s.record = &episodeSource{stream: stream, subtitles: subs, qualities: qualities, referer: referer}
	s.saves++
	return nil
}

func (s *refreshMemoryStore) HasAnySubtitle(context.Context, string, int) (bool, error) {
	return false, nil
}

func existingEpisode(source, expiry string) *episodeSource {
	return &episodeSource{
		stream:    &domain.Stream{URL: source, Quality: "1080p", ExpiresAt: expiry},
		qualities: map[string]repository.QualitySource{"1080p": {URL: source}},
	}
}

func testEpisodeStream(s *httptest.Server, expiry string) *sources.ExtractedStream {
	return &sources.ExtractedStream{
		Stream: &domain.Stream{URL: s.URL + "/1080.m3u8", Quality: "1080p", ExpiresAt: expiry},
		QualityStreams: map[string]string{
			"1080p": s.URL + "/1080.m3u8",
			"720p":  s.URL + "/720.m3u8",
		},
		Subtitles: []domain.Subtitle{{Language: "English", URL: "https://media.example.net/episode.vtt"}},
		Referer:   "https://media.example.net/",
	}
}

func waitForRefresh(t *testing.T, p *PlaybackProvider) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for p.episodes.refreshing.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if p.episodes.refreshing.Load() {
		t.Fatal("background refresh did not finish")
	}
}

func TestAnimeRefreshKeepsValidCacheUntilReplacementIsVerified(t *testing.T) {
	for _, tc := range []struct {
		name            string
		code            int
		saveErr         error
		brokenAlternate bool
	}{
		{name: "valid segment", code: http.StatusPartialContent},
		{name: "broken alternate omitted", code: http.StatusPartialContent, brokenAlternate: true},
		{name: "failed segment", code: http.StatusForbidden},
		{name: "failed cache write", code: http.StatusPartialContent, saveErr: fmt.Errorf("store unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed := make(chan struct{})
			probing := make(chan struct{}, 1)
			var calls atomic.Int32
			var ranges atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Referer") != "https://media.example.net/" || r.Header.Get("Origin") != "https://media.example.net" {
					t.Errorf("probe headers do not match proxy: %v", r.Header)
				}
				switch r.URL.Path {
				case "/1080.m3u8", "/720.m3u8":
					segment := "segment.bin"
					if r.URL.Path == "/720.m3u8" && tc.brokenAlternate {
						segment = "broken.bin"
					}
					fmt.Fprintf(w, "#EXTM3U\n#EXTINF:4,\n#EXT-X-BYTERANGE:2048@4096\n%s\n", segment)
				case "/segment.bin", "/broken.bin":
					if r.Header.Get("Range") == "bytes=4096-5119" {
						ranges.Add(1)
					}
					w.Header().Set("Content-Range", "bytes 4096-5119/20000")
					if r.URL.Path == "/broken.bin" {
						w.WriteHeader(http.StatusForbidden)
					} else {
						w.WriteHeader(tc.code)
					}
					_, _ = w.Write(make([]byte, 1024))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			oldExpiry := time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339)
			newExpiry := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
			store := &refreshMemoryStore{record: existingEpisode("https://media.example.net/old.m3u8", oldExpiry), saveErr: tc.saveErr}
			p := New(nil, dummyMetadata{}, refreshExtractorFunc(func(ctx context.Context, _ string, _ int) (*sources.ExtractedStream, error) {
				calls.Add(1)
				probing <- struct{}{}
				select {
				case <-allowed:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return testEpisodeStream(server, newExpiry), nil
			}), "https://pandoria.web.id")
			p.repo = store
			p.probeHTTP = server.Client()
			ctx := context.Background()
			req := domain.PlaybackRequest{AnimeID: "20", Episode: 1}
			first, err := p.Stream(ctx, req)
			if err != nil || first.ExpiresAt != oldExpiry {
				t.Fatalf("cached stream unavailable while refreshing: %v, %v", first, err)
			}
			select {
			case <-probing:
			case <-time.After(2 * time.Second):
				t.Fatal("refresh did not begin")
			}
			req.Quality = "720p"
			second, err := p.Stream(ctx, req)
			if err != nil || second.ExpiresAt != oldExpiry || calls.Load() != 1 {
				t.Fatalf("second quality waited or started duplicate refresh: %v, %v", second, err)
			}
			close(allowed)
			waitForRefresh(t, p)
			got, _, qualities, _, _ := store.GetStreamWithQualities(ctx, "20", 1)
			if tc.code == http.StatusPartialContent && tc.saveErr == nil {
				if ranges.Load() != 2 || got.ExpiresAt != newExpiry || store.saves != 1 {
					t.Fatalf("verified refresh not saved: %v, saves=%d, ranges=%d", got, store.saves, ranges.Load())
				}
				if _, exists := qualities["720p"]; exists == tc.brokenAlternate {
					t.Fatalf("saved incorrect alternate quality: %v", qualities)
				}
			} else {
				if got.ExpiresAt != oldExpiry || store.saves != 0 {
					t.Fatalf("failed probe replaced valid stream: %v, saves=%d", got, store.saves)
				}
				if code, ok := p.episodes.backoff("20:1"); !ok || code != apperror.ExtractorUnavailable {
					t.Fatalf("expected retry cooldown after failed probe, got %s", code)
				}
			}
		})
	}
}

func TestColdPlaybackSharesSourceAcrossQualities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/segment.bin" {
			w.Header().Set("Content-Range", "bytes 0-1023/20000")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(make([]byte, 1024))
			return
		}
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:4,\nsegment.bin\n")
	}))
	defer server.Close()
	var calls atomic.Int32
	p := New(nil, dummyMetadata{}, refreshExtractorFunc(func(context.Context, string, int) (*sources.ExtractedStream, error) {
		calls.Add(1)
		return testEpisodeStream(server, time.Now().Add(2*time.Hour).UTC().Format(time.RFC3339)), nil
	}), "https://pandoria.web.id")
	p.probeHTTP = server.Client()
	p.repo = &refreshMemoryStore{}
	var wg sync.WaitGroup
	for _, quality := range []string{"1080p", "720p"} {
		wg.Go(func() {
			s, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1, Quality: quality})
			if err != nil || s.Quality != quality {
				t.Errorf("stream for %s = %v, %v", quality, s, err)
				return
			}
			proxy, _ := url.Parse(s.URL)
			payload, err := p.sealer.Open(proxy.Query().Get("t"))
			if err != nil || payload.URL != server.URL+"/"+quality[:len(quality)-1]+".m3u8" {
				t.Errorf("incorrect source selected for %s: %v, %v", quality, payload, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("extractor called %d times, want 1", calls.Load())
	}
}

func TestPlaybackPreservesTemporaryExtractorError(t *testing.T) {
	var calls atomic.Int32
	meta := refreshMetadata{anime: domain.Anime{Title: "Anime", Status: "RELEASING", TotalEpisodes: 12}}
	p := New(nil, meta, refreshExtractorFunc(func(context.Context, string, int) (*sources.ExtractedStream, error) {
		calls.Add(1)
		return nil, apperror.New(apperror.ExtractorTimeout, context.DeadlineExceeded)
	}), "https://pandoria.web.id")
	p.repo = &refreshMemoryStore{record: existingEpisode("https://media.example.net/expired.m3u8",
		time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))}
	for i := 0; i < 2; i++ {
		stream, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 13})
		if got := apperror.Map(err).Code; stream != nil || got != apperror.ExtractorTimeout {
			t.Fatalf("playback = %v, code = %s, want %s", stream, got, apperror.ExtractorTimeout)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("extractor called %d times during cooldown, want 1", calls.Load())
	}
}

func TestMoviePlaybackKeepsLegacyBehavior(t *testing.T) {
	p := NewMoviePlayback(nil, dummyMetadata{}, refreshExtractorFunc(func(context.Context, string, int) (*sources.ExtractedStream, error) {
		return nil, apperror.New(apperror.ExtractorTimeout, context.DeadlineExceeded)
	}), "")
	_, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if got := apperror.Map(err).Code; got != apperror.EpisodeNotFound {
		t.Fatalf("movie playback code = %s, want legacy ENF", got)
	}
	if p.refreshDue(time.Now().Add(time.Minute).UTC().Format(time.RFC3339)) {
		t.Fatal("movie playback unexpectedly enabled anime background refresh")
	}
}

func TestAnimeRefreshLeavesMovieRecordAlone(t *testing.T) {
	expiry := time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339)
	store := &refreshMemoryStore{record: existingEpisode("https://media.example.net/movie.m3u8", expiry)}
	var calls atomic.Int32
	meta := refreshMetadata{anime: domain.Anime{Title: "Movie", Format: "MOVIE"}}
	p := New(nil, meta, refreshExtractorFunc(func(context.Context, string, int) (*sources.ExtractedStream, error) {
		calls.Add(1)
		return nil, nil
	}), "")
	p.repo = store
	stream, err := p.Stream(context.Background(), domain.PlaybackRequest{AnimeID: "20", Episode: 1})
	if err != nil || stream.ExpiresAt != expiry {
		t.Fatalf("movie stream changed: %v, %v", stream, err)
	}
	waitForRefresh(t, p)
	if calls.Load() != 0 || store.saves != 0 {
		t.Fatalf("anime refresh touched a movie: extract=%d save=%d", calls.Load(), store.saves)
	}
}

func TestAnimeProbeRejectsErrorBodyAndTruncatedRange(t *testing.T) {
	for _, tc := range []struct {
		contentType string
		body        string
	}{
		{"application/json", `{"error":"stream unavailable"}`},
		{"application/octet-stream", "\x47\x00"},
	} {
		resp := httptest.NewRecorder()
		resp.Header().Set("Content-Type", tc.contentType)
		resp.Header().Set("Content-Range", "bytes 0-1023/20000")
		resp.WriteHeader(http.StatusPartialContent)
		resp.WriteString(tc.body)
		got := resp.Result()
		if verifyEpisodeSegment(got, 0, 1024) {
			t.Errorf("bad segment passed verification: %s", tc.contentType)
		}
		got.Body.Close()
	}
}
