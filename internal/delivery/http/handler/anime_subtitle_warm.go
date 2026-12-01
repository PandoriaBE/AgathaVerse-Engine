package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/subtitle"
	"micro_anime/internal/platform/streamtoken"
)

const (
	animeSubtitleQueueSize = 16
	animeSubtitleRetry     = 2 * time.Minute
	animeSubtitleJobLimit  = 55 * time.Second
)

type subDLDownloader interface {
	DownloadSubDL(*http.Request) (*http.Response, bool, error)
}

type missingSubtitleFinder interface {
	LookupMissing(context.Context, string, int, string) []domain.Subtitle
}

type animeSubtitleJob struct {
	request domain.PlaybackRequest
	tracks  []domain.Subtitle
}

type animeSubtitleEpisode struct {
	id      string
	episode int
}

type animeSubtitleJobs struct {
	mu      sync.Mutex
	queue   chan animeSubtitleJob
	retryAt map[animeSubtitleEpisode]time.Time
	fetch   singleflight.Group
}

func (h *Handler) queueAnimeSubtitles(request domain.PlaybackRequest, tracks []domain.Subtitle) {
	if h.subStore == nil || h.extSub == nil || h.bgCtx == nil {
		return
	}
	h.animeSubs.mu.Lock()
	defer h.animeSubs.mu.Unlock()
	if h.bgCtx.Err() != nil {
		return
	}
	if h.animeSubs.queue == nil {
		h.animeSubs.queue = make(chan animeSubtitleJob, animeSubtitleQueueSize)
		h.animeSubs.retryAt = make(map[animeSubtitleEpisode]time.Time)
		h.bgWG.Add(1)
		go h.runAnimeSubtitleQueue()
	}
	now := time.Now()
	if len(h.animeSubs.retryAt) >= 512 {
		for key, until := range h.animeSubs.retryAt {
			if !until.IsZero() && !now.Before(until) {
				delete(h.animeSubs.retryAt, key)
			}
		}
		if len(h.animeSubs.retryAt) >= 512 {
			return
		}
	}
	key := animeSubtitleEpisode{id: request.AnimeID, episode: request.Episode}
	if until, known := h.animeSubs.retryAt[key]; known && (until.IsZero() || now.Before(until)) {
		return
	}
	select {
	case h.animeSubs.queue <- animeSubtitleJob{request: request, tracks: tracks}:
		h.animeSubs.retryAt[key] = time.Time{}
	default:
		// The next subtitle-list request can try submitting again.
	}
}

func (h *Handler) runAnimeSubtitleQueue() {
	defer h.bgWG.Done()
	for h.bgCtx.Err() == nil {
		select {
		case <-h.bgCtx.Done():
			return
		case job := <-h.animeSubs.queue:
			ctx, cancel := context.WithTimeout(h.bgCtx, animeSubtitleJobLimit)
			h.warmAnimeSubtitles(ctx, job)
			cancel()
			h.animeSubs.mu.Lock()
			h.animeSubs.retryAt[animeSubtitleEpisode{id: job.request.AnimeID, episode: job.request.Episode}] = time.Now().Add(animeSubtitleRetry)
			h.animeSubs.mu.Unlock()
		}
	}
}

func (h *Handler) warmAnimeSubtitles(ctx context.Context, job animeSubtitleJob) {
	id, episode := job.request.AnimeID, job.request.Episode
	candidates := map[string][]domain.Subtitle{}
	for _, track := range job.tracks {
		link, err := url.Parse(track.URL)
		if err != nil {
			continue
		}
		payload, err := h.tokenSealer().Open(link.Query().Get("t"))
		if err != nil || payload.AnimeID != id || payload.Episode != episode {
			continue
		}
		candidates[payload.Lang] = append(candidates[payload.Lang], animeSubtitleCandidates(payload, payload.Lang)...)
	}
	found := map[string]string{}
	for _, lang := range []string{"en", "id"} {
		lookupCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		found[lang] = h.findAnimeSubtitle(lookupCtx, id, episode, lang, candidates[lang])
		cancel()
	}
	for _, pair := range [][2]string{{"id", "en"}, {"en", "id"}} {
		wanted, source := pair[0], pair[1]
		if found[wanted] != "" || found[source] == "" || ctx.Err() != nil {
			continue
		}
		translated, err := h.translator.TranslateVTT(ctx, found[source], wanted)
		if err == nil && validAnimeSubtitle(translated, wanted) {
			h.saveAnimeSubtitle(ctx, id, episode, wanted, "translated", translated)
		}
	}
}

func animeSubtitleCandidates(payload streamtoken.Payload, lang string) []domain.Subtitle {
	var candidates []domain.Subtitle
	if payload.URL != "cache://db" && strings.EqualFold(payload.Source, lang) {
		candidates = append(candidates, domain.Subtitle{Language: lang, URL: payload.URL, Referer: payload.Referer})
	}
	for _, fallback := range payload.Fallback {
		if strings.EqualFold(fallback.Source, lang) {
			candidates = append(candidates, domain.Subtitle{Language: lang, URL: fallback.URL, Referer: fallback.Referer})
		}
	}
	if len(candidates) > 0 && candidates[0].URL == payload.URL {
		target, err := url.Parse(payload.URL)
		if err == nil && target.Host != "" && !strings.EqualFold(target.Hostname(), "dl.subdl.com") {
			origin := target.Scheme + "://" + target.Host + "/"
			if origin != payload.Referer {
				candidates = append(candidates, domain.Subtitle{Language: lang, URL: payload.URL, Referer: origin})
			}
		}
	}
	return candidates
}

func validAnimeSubtitle(vtt, lang string) bool {
	return subtitle.IsValidWebVTT(vtt) && subtitle.MatchesVTTLanguage(vtt, lang)
}

func (h *Handler) findAnimeSubtitle(ctx context.Context, id string, episode int, lang string, candidates []domain.Subtitle) string {
	key := id + ":" + strconv.Itoa(episode) + ":" + lang
	done := h.animeSubs.fetch.DoChan(key, func() (any, error) {
		cached, ok, err := h.subStore.GetSubtitleContent(ctx, id, episode, lang)
		if err != nil {
			return "", err
		}
		if ok && validAnimeSubtitle(cached, lang) {
			return cached, nil
		}
		if vtt := h.fetchAnimeSubtitle(ctx, candidates, lang); vtt != "" {
			h.saveAnimeSubtitle(ctx, id, episode, lang, "stream", vtt)
			return vtt, nil
		}
		var external []domain.Subtitle
		if finder, ok := h.extSub.(missingSubtitleFinder); ok {
			external = finder.LookupMissing(ctx, id, episode, strings.ToUpper(lang))
		} else if h.extSub != nil {
			external = h.extSub.Lookup(ctx, id, episode)
		}
		if vtt := h.fetchAnimeSubtitle(ctx, external, lang); vtt != "" {
			h.saveAnimeSubtitle(ctx, id, episode, lang, "external", vtt)
			return vtt, nil
		}
		return "", nil
	})
	select {
	case result := <-done:
		vtt, _ := result.Val.(string)
		return vtt
	case <-ctx.Done():
		return ""
	}
}

func (h *Handler) fetchAnimeSubtitle(ctx context.Context, tracks []domain.Subtitle, lang string) string {
	for _, t := range tracks {
		if t.URL == "" || t.URL == "cache://db" || ctx.Err() != nil {
			continue
		}
		name := strings.ToLower(t.Language)
		if name != lang && !(lang == "id" && (name == "indonesian" || name == "indonesia")) && !(lang == "en" && name == "english") {
			continue
		}
		vtt, status, _ := h.fetchValidSubtitle(ctx, t.URL, t.Referer)
		if status == http.StatusOK && validAnimeSubtitle(vtt, lang) {
			return vtt
		}
	}
	return ""
}

func (h *Handler) saveAnimeSubtitle(ctx context.Context, id string, episode int, lang, source, vtt string) {
	if existing, ok, err := h.subStore.GetSubtitleContent(ctx, id, episode, lang); err == nil && ok && validAnimeSubtitle(existing, lang) {
		return
	}
	if err := h.subStore.SaveSubtitleContent(ctx, id, episode, lang, source, vtt); err != nil {
		slog.Warn("anime subtitle cache write failed", "animeId", id, "episode", episode, "lang", lang)
	}
}
