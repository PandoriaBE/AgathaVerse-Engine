package http

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"micro_anime/internal/delivery/http/handler"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/infrastructure/provider"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/streamtoken"
	"micro_anime/internal/usecase"
)

func mustSeal(t *testing.T, h *handler.Handler, p streamtoken.Payload) string {
	t.Helper()
	tok, err := h.SealStreamToken(p)
	if err != nil {
		t.Fatalf("SealStreamToken failed: %v", err)
	}
	return tok
}

func TestStreamProxy_RefererPropagationAndUpstream403Passthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://cdn-b.example.net/" {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<html><body><h1>403 Forbidden</h1></body></html>"))
			return
		}
		switch r.URL.Path {
		case "/index.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4.0,\nseg-001.jpg\n"))
		case "/key.bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("0123456789abcdef"))
		case "/seg-001.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("ts-segment-bytes"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	defer h.Close()

	r := NewRouter(h, Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:       observability.New(),
		AuthSecret:    testSecret,
		Timeout:       2 * time.Second,
		BodyLimit:     4096,
		RatePerMinute: 1000,
		CORSOrigins:   []string{"https://pandoria.web.id"},
	})

	// 0. Plaintext ?url= MUST be rejected with 400 (no open-proxy or upstream leak)
	reqPlain := httptest.NewRequest("GET", "/stream/proxy?url="+url.QueryEscape(upstream.URL+"/index.m3u8"), nil)
	wPlain := httptest.NewRecorder()
	r.ServeHTTP(wPlain, reqPlain)
	if wPlain.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on plaintext ?url=, got %d", wPlain.Code)
	}

	// 1. Without matching ref -> upstream returns 403 text/html -> proxy MUST return 403 plain text (NOT 415, NOT HTML)
	tokNoRef := mustSeal(t, h, streamtoken.Payload{URL: upstream.URL + "/index.m3u8"})
	req403 := httptest.NewRequest("GET", "/stream/proxy?t="+tokNoRef, nil)
	w403 := httptest.NewRecorder()
	r.ServeHTTP(w403, req403)
	if w403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 passthrough on upstream HTML 403, got %d body=%q", w403.Code, w403.Body.String())
	}
	if strings.Contains(w403.Body.String(), "<html>") {
		t.Fatalf("expected plain text error without upstream HTML, got %q", w403.Body.String())
	}

	// 2. With sealed Referer -> upstream returns 200 M3U8, ALL URIs (KEY, MAP, segment) are sealed ?t= with ZERO upstream host leak
	tokOK := mustSeal(t, h, streamtoken.Payload{URL: upstream.URL + "/index.m3u8?sig=abc", Referer: "https://cdn-b.example.net/"})
	reqOK := httptest.NewRequest("GET", "/stream/proxy?t="+tokOK, nil)
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid sealed ref, got %d body=%q", wOK.Code, wOK.Body.String())
	}
	m3u8Body := wOK.Body.String()
	if strings.Contains(m3u8Body, "key.bin") || strings.Contains(m3u8Body, "init.mp4") || strings.Contains(m3u8Body, "seg-001.jpg") || strings.Contains(m3u8Body, "cdn-b.example.net") || strings.Contains(m3u8Body, "?url=") {
		t.Fatalf("M3U8 leaked raw upstream URI/referer:\n%s", m3u8Body)
	}
	if strings.Count(m3u8Body, "/stream/proxy?t=") < 3 {
		t.Fatalf("expected KEY, MAP, and segment URIs all rewritten to sealed /stream/proxy?t=, got:\n%s", m3u8Body)
	}

	// 3. Fetching the rewritten segment URL succeeds with exact bytes
	var segProxyURI string
	for _, line := range strings.Split(m3u8Body, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			segProxyURI = line
			break
		}
	}
	parsedSeg, err := url.Parse(segProxyURI)
	if err != nil {
		t.Fatalf("invalid seg proxy uri %q: %v", segProxyURI, err)
	}
	reqSeg := httptest.NewRequest("GET", parsedSeg.RequestURI(), nil)
	wSeg := httptest.NewRecorder()
	r.ServeHTTP(wSeg, reqSeg)
	if wSeg.Code != http.StatusOK || wSeg.Body.String() != "ts-segment-bytes" {
		t.Fatalf("expected 200 ts-segment-bytes, got %d %q", wSeg.Code, wSeg.Body.String())
	}
}

func TestStreamProxy_DemuxedAudioMasterPlaylist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var upstreamURL string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://cdn-a.example.net/" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/video/playlist.m3u8":
			w.Header().Set("Content-Type", "application/x-mpegURL")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\nseg-v001.jpg\n"))
		case "/audio/playlist.m3u8":
			w.Header().Set("Content-Type", "application/x-mpegURL")
			protoRel := strings.TrimPrefix(upstreamURL, "http:") + "/audio/seg-a001.jpg"
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\n" + protoRel + "\n"))
		case "/audio/seg-a001.jpg":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("audio-ts-bytes"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	upstreamURL = upstream.URL

	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	defer h.Close()

	r := NewRouter(h, Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:       observability.New(),
		AuthSecret:    testSecret,
		Timeout:       2 * time.Second,
		BodyLimit:     4096,
		RatePerMinute: 1000,
		CORSOrigins:   []string{"https://pandoria.web.id"},
	})

	masterTok := mustSeal(t, h, streamtoken.Payload{
		URL:     upstream.URL + "/video/playlist.m3u8",
		Referer: "https://cdn-a.example.net/",
		Audio:   upstream.URL + "/audio/playlist.m3u8",
	})

	// 1. Master playlist synthesis with sealed child tokens (ZERO upstream URL leak)
	masterReq := httptest.NewRequest("GET", "/stream/proxy?t="+masterTok, nil)
	masterRec := httptest.NewRecorder()
	r.ServeHTTP(masterRec, masterReq)
	if masterRec.Code != http.StatusOK {
		t.Fatalf("expected 200 master playlist, got %d body=%q", masterRec.Code, masterRec.Body.String())
	}
	if ct := masterRec.Header().Get("Content-Type"); !strings.Contains(ct, "mpegurl") {
		t.Fatalf("expected mpegurl content-type, got %q", ct)
	}
	body := masterRec.Body.String()
	if !strings.Contains(body, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio"`) || !strings.Contains(body, `#EXT-X-STREAM-INF:BANDWIDTH=4000000,AUDIO="audio"`) {
		t.Fatalf("unexpected master playlist body:\n%s", body)
	}
	if strings.Contains(body, "cdn-a.example") || strings.Contains(body, "playlist.m3u8") || strings.Contains(body, "?url=") {
		t.Fatalf("master playlist leaked upstream URL:\n%s", body)
	}

	// Extract child audio URI from URI="..."
	start := strings.Index(body, `URI="`)
	if start < 0 {
		t.Fatalf("missing audio URI in master playlist:\n%s", body)
	}
	rest := body[start+len(`URI="`):]
	end := strings.Index(rest, `"`)
	audioProxyURI := rest[:end]
	parsedAudioProxy, err := url.Parse(audioProxyURI)
	if err != nil {
		t.Fatalf("invalid audio proxy URI %q: %v", audioProxyURI, err)
	}

	// 2. Fetch child audio playlist and verify protocol-relative segment URL sealed cleanly
	audioReq := httptest.NewRequest("GET", parsedAudioProxy.RequestURI(), nil)
	audioRec := httptest.NewRecorder()
	r.ServeHTTP(audioRec, audioReq)
	if audioRec.Code != http.StatusOK {
		t.Fatalf("expected 200 child audio playlist, got %d body=%q", audioRec.Code, audioRec.Body.String())
	}
	if strings.Contains(audioRec.Body.String(), "seg-a001.jpg") {
		t.Fatalf("child audio playlist leaked raw segment URL:\n%s", audioRec.Body.String())
	}
	var segProxyURI string
	for _, line := range strings.Split(audioRec.Body.String(), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			segProxyURI = line
			break
		}
	}
	if !strings.Contains(segProxyURI, "/stream/proxy?t=") {
		t.Fatalf("expected sealed audio segment URI, got %q", segProxyURI)
	}

	// 3. Fetch rewritten audio segment
	parsedSeg, _ := url.Parse(segProxyURI)
	segReq := httptest.NewRequest("GET", parsedSeg.RequestURI(), nil)
	segRec := httptest.NewRecorder()
	r.ServeHTTP(segRec, segReq)
	if segRec.Code != http.StatusOK || segRec.Body.String() != "audio-ts-bytes" {
		t.Fatalf("expected 200 audio-ts-bytes, got %d %q", segRec.Code, segRec.Body.String())
	}

	// 4. SSRF protection on sealed private audio URL when private proxy is disabled
	h.SetAllowPrivateProxy(false)
	ssrfTok := mustSeal(t, h, streamtoken.Payload{
		URL:   "https://example.com/v.m3u8",
		Audio: "http://127.0.0.1/audio.m3u8",
	})
	ssrfReq := httptest.NewRequest("GET", "/stream/proxy?t="+ssrfTok, nil)
	ssrfRec := httptest.NewRecorder()
	r.ServeHTTP(ssrfRec, ssrfReq)
	if ssrfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on private audio URL, got %d body=%q", ssrfRec.Code, ssrfRec.Body.String())
	}
}

func TestStreamProxy_DisguisedMPEGTSAndSubtitleRefererAndQualities(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Build a valid 3-packet MPEG-TS payload (0x47 sync byte every 188 bytes)
	mpegTS := make([]byte, 188*3)
	mpegTS[0] = 0x47
	mpegTS[1] = 0x40
	mpegTS[2] = 0x11
	mpegTS[3] = 0x11
	mpegTS[188] = 0x47
	mpegTS[376] = 0x47

	var upstreamURL string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/seg-001.html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(mpegTS)
		case "/seg-002.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write(mpegTS)
		case "/real-xss.html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body><script>alert(1)</script></body></html>"))
		case "/real-xss.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte("alert('xss');"))
		case "/sub-ref.srt":
			if r.Header.Get("Referer") != "https://cdn-b.example.net/" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("1\n00:00:01,000 --> 00:00:02,500\nHello world\n"))
		case "/sub-primary-403.vtt":
			w.WriteHeader(http.StatusForbidden)
		case "/sub-selfhost.vtt":
			if r.Header.Get("Referer") != upstreamURL+"/" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "text/vtt")
			_, _ = w.Write([]byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nSelf host ok\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	upstreamURL = upstream.URL

	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	defer h.Close()

	r := NewRouter(h, Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:       observability.New(),
		AuthSecret:    testSecret,
		Timeout:       2 * time.Second,
		BodyLimit:     4096,
		RatePerMinute: 1000,
		CORSOrigins:   []string{"https://pandoria.web.id"},
	})

	// #4a: Disguised MPEG-TS .html and .js segments MUST pass on BOTH GET and HEAD
	for _, pth := range []string{"/seg-001.html", "/seg-002.js"} {
		tok := mustSeal(t, h, streamtoken.Payload{URL: upstream.URL + pth})
		req := httptest.NewRequest("GET", "/stream/proxy?t="+tok, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/octet-stream" {
			t.Fatalf("expected 200 application/octet-stream for %s, got %d ct=%q", pth, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") != "sandbox" {
			t.Fatalf("missing security headers on %s", pth)
		}
		if len(rec.Body.Bytes()) != len(mpegTS) || rec.Body.Bytes()[0] != 0x47 {
			t.Fatalf("corrupted MPEG-TS payload on %s: len=%d", pth, len(rec.Body.Bytes()))
		}
		headReq := httptest.NewRequest("HEAD", "/stream/proxy?t="+tok, nil)
		headRec := httptest.NewRecorder()
		r.ServeHTTP(headRec, headReq)
		if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
			t.Fatalf("expected 200 empty body on HEAD disguised MPEG-TS %s, got %d len=%d", pth, headRec.Code, headRec.Body.Len())
		}
	}

	// #4b: Real HTML and JS payloads MUST STILL be blocked with 415
	for _, pth := range []string{"/real-xss.html", "/real-xss.js"} {
		tok := mustSeal(t, h, streamtoken.Payload{URL: upstream.URL + pth})
		req := httptest.NewRequest("GET", "/stream/proxy?raw=true&t="+tok, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("expected 415 for real %s, got %d", pth, rec.Code)
		}
	}

	// #5a: Plain ?url= on /stream/subtitle MUST be rejected with 400
	subPlain := httptest.NewRequest("GET", "/stream/subtitle?url="+url.QueryEscape(upstream.URL+"/sub-ref.srt")+"&lang=en", nil)
	subPlainRec := httptest.NewRecorder()
	r.ServeHTTP(subPlainRec, subPlain)
	if subPlainRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on plaintext /stream/subtitle?url=, got %d", subPlainRec.Code)
	}

	// #5b: StreamSubtitle converts SRT->WEBVTT, skips translation when lang==source (en), and handles HEAD
	subTok := mustSeal(t, h, streamtoken.Payload{
		URL:     upstream.URL + "/sub-ref.srt",
		Referer: "https://cdn-b.example.net/",
		Lang:    "en",
		Source:  "en",
	})
	subHead := httptest.NewRequest("HEAD", "/stream/subtitle?t="+subTok, nil)
	subHeadRec := httptest.NewRecorder()
	r.ServeHTTP(subHeadRec, subHead)
	if subHeadRec.Code != http.StatusOK || subHeadRec.Body.Len() != 0 {
		t.Fatalf("expected 200 empty HEAD /stream/subtitle, got %d len=%d", subHeadRec.Code, subHeadRec.Body.Len())
	}
	subReq := httptest.NewRequest("GET", "/stream/subtitle?t="+subTok, nil)
	subRec := httptest.NewRecorder()
	r.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK || !strings.HasPrefix(subRec.Body.String(), "WEBVTT") || !strings.Contains(subRec.Body.String(), "00:00:01.000 --> 00:00:02.500") {
		t.Fatalf("expected converted WEBVTT subtitle, got %d body=%q", subRec.Code, subRec.Body.String())
	}

	// #5c: StreamSubtitle falls back to payload.Fallback when primary 403s
	fbTok := mustSeal(t, h, streamtoken.Payload{
		URL:     upstream.URL + "/sub-primary-403.vtt",
		Referer: "https://cdn-a.example.net/",
		Lang:    "en",
		Source:  "en",
		Fallback: []streamtoken.Alt{
			{URL: upstream.URL + "/sub-ref.srt", Referer: "https://cdn-b.example.net/"},
		},
	})
	fbReq := httptest.NewRequest("GET", "/stream/subtitle?t="+fbTok, nil)
	fbRec := httptest.NewRecorder()
	r.ServeHTTP(fbRec, fbReq)
	if fbRec.Code != http.StatusOK || !strings.Contains(fbRec.Body.String(), "Hello world") {
		t.Fatalf("expected 200 fallback subtitle, got %d body=%q", fbRec.Code, fbRec.Body.String())
	}

	// #5d: StreamSubtitle retries with host origin when explicit referer is empty and default referer 403s
	selfTok := mustSeal(t, h, streamtoken.Payload{
		URL:    upstream.URL + "/sub-selfhost.vtt",
		Lang:   "en",
		Source: "en",
	})
	selfReq := httptest.NewRequest("GET", "/stream/subtitle?t="+selfTok, nil)
	selfRec := httptest.NewRecorder()
	r.ServeHTTP(selfRec, selfReq)
	if selfRec.Code != http.StatusOK || !strings.Contains(selfRec.Body.String(), "Self host ok") {
		t.Fatalf("expected 200 self-host fallback subtitle, got %d body=%q", selfRec.Code, selfRec.Body.String())
	}

	// #6: 540p, 240p, 144p pass DTO validation (must NOT fail with IVP)
	for _, q := range []string{"540p", "240p", "144p"} {
		req := httptest.NewRequest("POST", "/api/v1/anime/stream", strings.NewReader(`{"animeId":"151807","episode":2,"quality":"`+q+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), `"responseCode":"IVP"`) {
			t.Fatalf("quality %s was unexpectedly rejected with IVP: %s", q, rec.Body.String())
		}
	}
}

type memSubStore struct {
	data map[string]string
}

func (m *memSubStore) GetSubtitleContent(_ context.Context, animeID string, episode int, lang string) (string, bool, error) {
	v, ok := m.data[animeID+":"+strconv.Itoa(episode)+":"+lang]
	return v, ok, nil
}

func (m *memSubStore) SaveSubtitleContent(_ context.Context, animeID string, episode int, lang, _, content string) error {
	m.data[animeID+":"+strconv.Itoa(episode)+":"+lang] = content
	return nil
}

type mockExtSubFinder struct {
	subs []domain.Subtitle
}

func (m mockExtSubFinder) Lookup(_ context.Context, _ string, _ int) []domain.Subtitle {
	return m.subs
}

func TestStreamSubtitle_PermanentDBCacheAndExternalFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)

	upstreamAlive := true
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ep1.ass":
			if !upstreamAlive {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("[Events]\nDialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,Hello from ASS\n"))
		case "/dead-primary.vtt":
			w.WriteHeader(http.StatusForbidden)
		case "/ext-id.srt":
			_, _ = w.Write([]byte("1\n00:00:02,000 --> 00:00:04,000\nSubtitle Indonesia Asli\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	store := &memSubStore{data: make(map[string]string)}
	ext := mockExtSubFinder{subs: []domain.Subtitle{
		{Language: "Indonesian", URL: upstream.URL + "/ext-id.srt"},
	}}

	u := provider.Unavailable{}
	repo := repository.New(nil)
	p := testProvider{}
	h := handler.New(usecase.NewAnimeService(p, p, nil), usecase.NewHistoryService(repo), usecase.NewStreamingService(u, u), usecase.NewNovelService(nil, nil), usecase.NewMovieService(nil, nil), usecase.NewUserService(repo, testSecret))
	h.SetAllowPrivateProxy(true)
	h.SetSubtitleFallback(store, ext)
	defer h.Close()

	r := NewRouter(h, Options{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:       observability.New(),
		AuthSecret:    testSecret,
		Timeout:       2 * time.Second,
		BodyLimit:     4096,
		RatePerMinute: 1000,
		CORSOrigins:   []string{"https://pandoria.web.id"},
	})

	// 1. First request fetches .ass, converts to WEBVTT, and saves permanently into DB store
	tok1 := mustSeal(t, h, streamtoken.Payload{
		URL:     upstream.URL + "/ep1.ass",
		Lang:    "en",
		Source:  "en",
		AnimeID: "151807",
		Episode: 1,
	})
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest("GET", "/stream/subtitle?t="+tok1, nil))
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), "Hello from ASS") {
		t.Fatalf("expected 200 converted ASS, got %d body=%q", rec1.Code, rec1.Body.String())
	}

	// 2. Kill upstream (now returns 403) -> permanent DB cache MUST still serve 200 WEBVTT!
	upstreamAlive = false
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, httptest.NewRequest("GET", "/stream/subtitle?t="+tok1, nil))
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "Hello from ASS") {
		t.Fatalf("expected 200 from permanent DB cache after upstream died, got %d body=%q", rec2.Code, rec2.Body.String())
	}

	// 3. Dead primary (403) + empty DB -> external fallback serves native Indonesian SRT->VTT and saves permanently
	tok3 := mustSeal(t, h, streamtoken.Payload{
		URL:     upstream.URL + "/dead-primary.vtt",
		Lang:    "id",
		Source:  "en",
		AnimeID: "21",
		Episode: 1100,
	})
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, httptest.NewRequest("GET", "/stream/subtitle?t="+tok3, nil))
	if rec3.Code != http.StatusOK || !strings.Contains(rec3.Body.String(), "Subtitle Indonesia Asli") {
		t.Fatalf("expected 200 from external native Indonesian fallback, got %d body=%q", rec3.Code, rec3.Body.String())
	}
	if _, saved := store.data["21:1100:id"]; !saved {
		t.Fatalf("expected external fallback subtitle to be saved permanently in DB store")
	}
}
