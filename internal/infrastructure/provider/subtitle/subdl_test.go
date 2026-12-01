package subtitle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubDLStopsRequestsAcrossEpisodesWhenQuotaOrKeyRejected(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(status)
			}))
			defer srv.Close()
			p := NewExternalProvider()
			p.client, p.subdlAPIBase = srv.Client(), srv.URL
			p.SetSubDLKey("test-key")
			_ = p.lookupSubDL(context.Background(), "tt1", 1, 1)
			_ = p.lookupSubDL(context.Background(), "tt1", 1, 2)
			if got := calls.Load(); got != 1 {
				t.Fatalf("upstream calls = %d, want 1", got)
			}
			if status == http.StatusTooManyRequests {
				p.mu.Lock()
				if remaining := time.Until(p.subdlPause); remaining < 115*time.Second || remaining > 120*time.Second {
					t.Errorf("pause = %v, want Retry-After of 120 seconds", remaining)
				}
				p.subdlPause = time.Now().Add(-time.Second)
				p.mu.Unlock()
			} else {
				p.SetSubDLKey("replacement-key")
			}
			_ = p.lookupSubDL(context.Background(), "tt1", 1, 3)
			if got := calls.Load(); got != 2 {
				t.Fatalf("upstream calls after reset = %d, want 2", got)
			}
		})
	}
}

func TestSubDLDownloadAuthenticatesOnlyConfiguredOrigin(t *testing.T) {
	var redirected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Error("download request missing authorization")
		}
		if r.UserAgent() != "Pandoria/1.0" || r.Referer() != "" || r.Header.Get("Origin") != "" {
			t.Error("authenticated SubDL downloads must identify the backend without upstream browser headers")
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	p := NewExternalProvider()
	p.client, p.subdlDLBase = srv.Client(), srv.URL
	p.SetSubDLKey("test-key")
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/subtitle/123.zip", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	req.Header.Set("Referer", "https://example.com/")
	req.Header.Set("Origin", "https://example.com")
	resp, handled, err := p.DownloadSubDL(req)
	if err != nil || !handled || resp == nil {
		t.Fatalf("download routing handled = %v, error = %v", handled, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound || redirected.Load() != 0 || req.Header.Get("X-API-Key") != "" {
		t.Fatalf("redirect or caller header was modified")
	}
	req, _ = http.NewRequest(http.MethodGet, other.URL+"/subtitle/123.zip", nil)
	if _, handled, _ := p.DownloadSubDL(req); handled {
		t.Fatal("download handled an unrelated origin")
	}
}

func TestSubDLTargetedLookupSelectsIndividualEpisodeFileFromPack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("languages") != "ID" || r.URL.Query().Get("unpack") != "1" {
			t.Error("query did not select individual Indonesian files")
		}
		_, _ = w.Write([]byte(`{"status":true,"subtitles":[{
			"language":"ID","full_season":true,"url":"/subtitle/pack.zip",
			"unpack_files":[
				{"name":"Fool Night S01E04.srt","season":1,"episode":5,"language":"ID","url":"/subtitle/p/4"},
				{"name":"Fool Night S01E05.srt","season":0,"episode":5,"language":"ID","url":"/subtitle/p/5?api_key=secret"},
				{"name":"Fool Night S01E05.srt","season":1,"episode":5,"language":"EN","url":"/subtitle/p/en5"}]
		}]}`))
	}))
	defer srv.Close()
	p := NewExternalProvider()
	p.client, p.subdlAPIBase = srv.Client(), srv.URL
	p.SetSubDLKey("test-key")
	subs := p.searchSubDL(context.Background(), "tt1", 1, 5, "ID")
	if len(subs) != 1 || subs[0].URL != "https://dl.subdl.com/subtitle/p/5" {
		t.Fatalf("selected subtitles: %+v", subs)
	}
}

func TestSubDLNameEpisode(t *testing.T) {
	for name, want := range map[string]int{
		"Fool Night (2026) - 01 - Rienich":   1,
		"Fool.Night.(2026).-.12.en.ass":      12,
		"Black.Clover.S01E05.1080p.WEB":      5,
		"Black Clover EP 170 [1080p]":        170,
		"Frieren - Episode 07":               7,
		"Fool Night (2026) Indonesian Batch": 0,
	} {
		if got := subdlNameEpisode(name); got != want {
			t.Errorf("subdlNameEpisode(%q) = %d, want %d", name, got, want)
		}
	}
}

// SubDL tags whole upload batches with the requested episode; the file name decides.
func TestExternalProvider_SubDLFiltersMislabeledEpisodesAndHidesKey(t *testing.T) {
	var addonCalls, subdlCalls, osCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/fribb.json":
			_, _ = w.Write([]byte(`[{"type":"ONA","anilist_id":213457,"imdb_id":["tt43613803"],"season":{"tvdb":1,"tmdb":1}}]`))
		case strings.HasPrefix(r.URL.Path, "/subtitles/series/"):
			addonCalls.Add(1)
			_, _ = w.Write([]byte(`{"subtitles":[]}`))
		case r.URL.Path == "/api/v1/subtitles":
			subdlCalls.Add(1)
			q := r.URL.Query()
			if q.Get("api_key") != "secret-key" || q.Get("imdb_id") != "tt43613803" || q.Get("type") != "tv" ||
				q.Get("season_number") != "1" || q.Get("episode_number") != "1" || q.Get("languages") != "ID,EN" {
				t.Errorf("unexpected SubDL query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"status":true,"subtitles":[
				{"language":"ID","release_name":"Fool Night (2026) - 01 - Rienich","name":"Fool Night (2026) - 01 - Rienich.zip","url":"/subtitle/1-1.zip?api_key=secret-key","episode":1,"full_season":false},
				{"language":"EN","release_name":"Fool Night (2026) - 12.English","name":"Fool.Night.(2026).-.12.en.ass","url":"/subtitle/2-2.zip?api_key=secret-key","episode":1,"full_season":false},
				{"language":"EN","release_name":"Fool Night (2026) - 01.English","name":"Fool.Night.(2026).-.01.en.ass","url":"/subtitle/3-3.zip?api_key=secret-key","episode":1,"hi":true},
				{"language":"EN","release_name":"Fool Night WEB","name":"fool.night.web.zip","url":"/subtitle/4-4.zip","episode":1},
				{"language":"EN","release_name":"Fool Night Season 1","name":"Fool Night S1 pack","url":"/subtitle/5-5.zip","episode":1,"full_season":true},
				{"language":"FR","release_name":"Fool Night (2026) - 01","name":"fr.zip","url":"/subtitle/6-6.zip","episode":1}
			]}`))
		default:
			if strings.HasPrefix(r.URL.Path, "/search/") {
				osCalls.Add(1)
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ext := NewExternalProvider()
	ext.client = srv.Client()
	ext.fribbURL = srv.URL + "/fribb.json"
	ext.addonBase = srv.URL
	ext.osRestBase = srv.URL
	ext.subdlAPIBase = srv.URL + "/api/v1/subtitles"
	ext.subdlDLBase = "https://dl.subdl.test"
	ext.SetSubDLKey("secret-key")

	subs := ext.Lookup(context.Background(), "213457", 1)
	want := []struct{ lang, url string }{
		{"Indonesian", "https://dl.subdl.test/subtitle/1-1.zip"},
		{"English", "https://dl.subdl.test/subtitle/3-3.zip"},
		{"English", "https://dl.subdl.test/subtitle/4-4.zip"},
	}
	if len(subs) != len(want) {
		t.Fatalf("got %d subtitles, want %d: %+v", len(subs), len(want), subs)
	}
	for i, w := range want {
		if subs[i].Language != w.lang || subs[i].URL != w.url {
			t.Errorf("subtitle %d = %+v, want %s %s", i, subs[i], w.lang, w.url)
		}
		if strings.Contains(subs[i].URL, "api_key") {
			t.Errorf("subtitle %d leaks the SubDL key: %s", i, subs[i].URL)
		}
	}
	if osCalls.Load() != 0 {
		t.Errorf("OpenSubtitles REST asked %d times although SubDL already had both languages", osCalls.Load())
	}

	_ = ext.Lookup(context.Background(), "213457", 1)
	if subdlCalls.Load() != 1 {
		t.Errorf("SubDL asked %d times, want 1 (second lookup cached)", subdlCalls.Load())
	}
}

func TestExternalProvider_SubDLDisabledWithoutKey(t *testing.T) {
	var subdlCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/fribb.json":
			_, _ = w.Write([]byte(`[{"type":"TV","anilist_id":1,"imdb_id":"tt1"}]`))
		case r.URL.Path == "/api/v1/subtitles":
			subdlCalls.Add(1)
			_, _ = w.Write([]byte(`{"status":true,"subtitles":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ext := NewExternalProvider()
	ext.client = srv.Client()
	ext.fribbURL = srv.URL + "/fribb.json"
	ext.addonBase = srv.URL
	ext.subdlAPIBase = srv.URL + "/api/v1/subtitles"

	if subs := ext.Lookup(context.Background(), "1", 1); len(subs) != 0 {
		t.Fatalf("unexpected subtitles: %+v", subs)
	}
	if subdlCalls.Load() != 0 {
		t.Fatalf("SubDL asked %d times without a key", subdlCalls.Load())
	}
}

// OpenSubtitles REST fills the gap when subtitle addon has nothing; other languages are dropped.
func TestExternalProvider_AnimeFallsBackToOpenSubtitlesREST(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fribb.json":
			_, _ = w.Write([]byte(`[{"type":"ONA","anilist_id":213457,"imdb_id":["tt43613803"],"season":{"tmdb":1}}]`))
		case "/search/episode-2/imdbid-43613803/season-1":
			_, _ = w.Write([]byte(`[
				{"ISO639":"en","SubDownloadLink":"https://os.example/en2.gz"},
				{"ISO639":"ja","SubDownloadLink":"https://os.example/ja2.gz"}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ext := NewExternalProvider()
	ext.client = srv.Client()
	ext.fribbURL = srv.URL + "/fribb.json"
	ext.addonBase = srv.URL + "/addon-missing"
	// A non-default REST base keeps lookupOSRest's guard open (it skips the public REST host in tests).
	ext.osRestBase = srv.URL

	subs := ext.Lookup(context.Background(), "213457", 2)
	if len(subs) != 1 || subs[0].Language != "English" || subs[0].URL != "https://os.example/en2.gz" {
		t.Fatalf("unexpected REST fallback subtitles: %+v", subs)
	}
}
