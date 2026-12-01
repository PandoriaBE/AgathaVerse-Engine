package subtitle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/netutil"
)

const (
	defaultFribbURL      = "https://raw.githubusercontent.com/Fribb/anime-lists/master/anime-list-mini.json"
	defaultAddonBase   = "https://subtitle-addon.example"
	defaultOSRestBase    = "https://rest.opensubtitles.org"
	fribbRefreshInterval = 24 * time.Hour
	lookupCacheTTL       = 15 * time.Minute
)

type AnimeMapping struct {
	IMDBID  string
	Season  int
	IsMovie bool
}

type lookupCacheEntry struct {
	subs      []domain.Subtitle
	expiresAt time.Time
}

// ExternalProvider resolves external Indonesian & English subtitles (via Fribb AniList->IMDB
// mapping + subtitle addon OpenSubtitles v3, zero API key required) as a resilient fallback when
// primary stream extractors lack subtitles or fail with 403.
type ExternalProvider struct {
	client      *http.Client
	fribbURL    string
	addonBase string
	osRestBase  string

	subdlKey     string
	subdlAPIBase string
	subdlDLBase  string
	subdlSlot    chan struct{}
	subdlPause   time.Time
	subdlStatus  int

	mu          sync.RWMutex
	mappings    map[string]AnimeMapping
	loadedAt    time.Time
	lookupCache map[string]lookupCacheEntry

	loadGroup   singleflight.Group
	lookupGroup singleflight.Group
}

func NewExternalProvider() *ExternalProvider {
	return &ExternalProvider{
		client:       netutil.NewHTTPClient(10*time.Second, false),
		fribbURL:     defaultFribbURL,
		addonBase:  defaultAddonBase,
		osRestBase:   defaultOSRestBase,
		subdlAPIBase: defaultSubDLAPIBase,
		subdlDLBase:  defaultSubDLDLBase,
		subdlSlot:    make(chan struct{}, 1),
		lookupCache:  make(map[string]lookupCacheEntry),
	}
}

type fribbEntry struct {
	Type      string          `json:"type"`
	AniListID int             `json:"anilist_id"`
	IMDBID    json.RawMessage `json:"imdb_id"`
	Season    *struct {
		TMDB int `json:"tmdb"`
		TVDB int `json:"tvdb"`
	} `json:"season"`
}

func parseIMDBID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return strings.TrimSpace(single)
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return strings.TrimSpace(arr[0])
	}
	return ""
}

func (p *ExternalProvider) ensureMappings(ctx context.Context) (map[string]AnimeMapping, error) {
	p.mu.RLock()
	if len(p.mappings) > 0 && time.Since(p.loadedAt) < fribbRefreshInterval {
		m := p.mappings
		p.mu.RUnlock()
		return m, nil
	}
	p.mu.RUnlock()

	val, err, _ := p.loadGroup.Do("fribb", func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(loadCtx, http.MethodGet, p.fribbURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 Pandoria/1.0")
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fribb status %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
		if err != nil {
			return nil, err
		}
		var entries []fribbEntry
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, err
		}
		out := make(map[string]AnimeMapping, len(entries))
		for _, e := range entries {
			if e.AniListID <= 0 {
				continue
			}
			imdb := parseIMDBID(e.IMDBID)
			if imdb == "" {
				continue
			}
			season := 1
			if e.Season != nil {
				if e.Season.TMDB > 0 {
					season = e.Season.TMDB
				} else if e.Season.TVDB > 0 {
					season = e.Season.TVDB
				}
			}
			isMovie := strings.EqualFold(e.Type, "MOVIE")
			out[strconv.Itoa(e.AniListID)] = AnimeMapping{
				IMDBID:  imdb,
				Season:  season,
				IsMovie: isMovie,
			}
		}
		p.mu.Lock()
		p.mappings = out
		p.loadedAt = time.Now()
		p.mu.Unlock()
		return out, nil
	})
	if err != nil {
		p.mu.RLock()
		existing := p.mappings
		p.mu.RUnlock()
		if len(existing) > 0 {
			return existing, nil
		}
		return nil, err
	}
	return val.(map[string]AnimeMapping), nil
}

type addonSubResponse struct {
	Subtitles []struct {
		URL  string `json:"url"`
		Lang string `json:"lang"`
	} `json:"subtitles"`
}

// Lookup returns external Indonesian (preferred) and English subtitle URLs for an AniList anime & episode.
// Sources are asked in order until both languages are present: subtitle addon OpenSubtitles v3, SubDL (when a
// key is set; strong Indonesian coverage), then OpenSubtitles legacy REST (a larger index than subtitle addon,
// e.g. Netflix ONAs). Only Indonesian and English are kept, because playback labels every
// non-Indonesian candidate as English.
func (p *ExternalProvider) Lookup(ctx context.Context, animeID string, episode int) []domain.Subtitle {
	return p.LookupMissing(ctx, animeID, episode, "ID,EN")
}

// LookupMissing asks for only the requested native language or both.
func (p *ExternalProvider) LookupMissing(ctx context.Context, animeID string, episode int, languages string) []domain.Subtitle {
	animeID = strings.TrimSpace(animeID)
	if animeID == "" || episode <= 0 {
		return nil
	}
	keep := func(s []domain.Subtitle) []domain.Subtitle {
		var out []domain.Subtitle
		for _, track := range s {
			if (languages != "EN" && strings.EqualFold(track.Language, "Indonesian")) ||
				(languages != "ID" && strings.EqualFold(track.Language, "English")) {
				out = append(out, track)
			}
		}
		return out
	}
	complete := func(s []domain.Subtitle) bool {
		return (languages == "EN" || hasLangInSubs(s, "Indonesian")) &&
			(languages == "ID" || hasLangInSubs(s, "English"))
	}
	subs := keep(p.lookupAnimeAddon(ctx, animeID, episode))
	if complete(subs) {
		return subs
	}
	m, ok := p.animeMapping(ctx, animeID)
	if !ok {
		return subs
	}
	subdlEpisode := episode
	if m.IsMovie && episode == 1 {
		subdlEpisode = 0
	}
	if languages == "ID,EN" {
		switch {
		case hasLangInSubs(subs, "Indonesian"):
			subs = mergeUniqueSubtitles(subs, p.searchSubDL(ctx, m.IMDBID, m.Season, subdlEpisode, "EN"))
		case hasLangInSubs(subs, "English"):
			subs = mergeUniqueSubtitles(subs, p.searchSubDL(ctx, m.IMDBID, m.Season, subdlEpisode, "ID"))
		default:
			subs = mergeUniqueSubtitles(subs, p.lookupSubDL(ctx, m.IMDBID, m.Season, subdlEpisode))
		}
	} else {
		subs = mergeUniqueSubtitles(subs, p.searchSubDL(ctx, m.IMDBID, m.Season, subdlEpisode, languages))
	}
	if complete(subs) {
		return subs
	}
	return mergeUniqueSubtitles(subs, keep(p.lookupAnimeOSRest(ctx, m, episode)))
}

func (p *ExternalProvider) animeMapping(ctx context.Context, animeID string) (AnimeMapping, bool) {
	mapCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	mappings, err := p.ensureMappings(mapCtx)
	cancel()
	if err != nil {
		return AnimeMapping{}, false
	}
	m, ok := mappings[animeID]
	return m, ok && m.IMDBID != ""
}

func (p *ExternalProvider) lookupAnimeOSRest(ctx context.Context, m AnimeMapping, episode int) []domain.Subtitle {
	digits := strings.TrimPrefix(strings.ToLower(m.IMDBID), "tt")
	if digits == "" {
		return nil
	}
	var cacheKey, path string
	if m.IsMovie && episode == 1 {
		cacheKey = "osrest:imdb:" + digits
		path = "/search/imdbid-" + url.PathEscape(digits)
	} else {
		season := max(m.Season, 1)
		cacheKey = fmt.Sprintf("osrest:tv:%s:%d:%d", digits, season, episode)
		path = fmt.Sprintf("/search/episode-%d/imdbid-%s/season-%d", episode, url.PathEscape(digits), season)
	}
	return onlyIndonesianOrEnglish(p.lookupOSRest(ctx, cacheKey, path))
}

func onlyIndonesianOrEnglish(subs []domain.Subtitle) []domain.Subtitle {
	var out []domain.Subtitle
	for _, s := range subs {
		if hasLangInSubs([]domain.Subtitle{s}, "Indonesian") || hasLangInSubs([]domain.Subtitle{s}, "English") {
			out = append(out, s)
		}
	}
	return out
}

func (p *ExternalProvider) lookupAnimeAddon(ctx context.Context, animeID string, episode int) []domain.Subtitle {
	cacheKey := fmt.Sprintf("%s:%d", animeID, episode)
	p.mu.RLock()
	if entry, ok := p.lookupCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		p.mu.RUnlock()
		return entry.subs
	}
	p.mu.RUnlock()

	val, err, _ := p.lookupGroup.Do(cacheKey, func() (any, error) {
		lookupCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		mappings, err := p.ensureMappings(lookupCtx)
		if err != nil {
			return nil, err
		}
		m, ok := mappings[animeID]
		if !ok || m.IMDBID == "" {
			return []domain.Subtitle(nil), nil
		}
		var targetURL string
		if m.IsMovie && episode == 1 {
			targetURL = fmt.Sprintf("%s/subtitles/movie/%s.json", strings.TrimRight(p.addonBase, "/"), m.IMDBID)
		} else {
			season := m.Season
			if season <= 0 {
				season = 1
			}
			targetURL = fmt.Sprintf("%s/subtitles/series/%s:%d:%d.json", strings.TrimRight(p.addonBase, "/"), m.IMDBID, season, episode)
		}
		req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 Pandoria/1.0")
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return []domain.Subtitle(nil), nil
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return nil, err
		}
		var parsed addonSubResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}

		var indSubs []domain.Subtitle
		var engSubs []domain.Subtitle
		seen := make(map[string]bool)
		for _, item := range parsed.Subtitles {
			u := strings.TrimSpace(item.URL)
			if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
				continue
			}
			seen[u] = true
			lang := strings.ToLower(strings.TrimSpace(item.Lang))
			switch lang {
			case "ind", "id":
				if len(indSubs) < 2 {
					indSubs = append(indSubs, domain.Subtitle{Language: "Indonesian", URL: u})
				}
			case "eng", "en":
				if len(engSubs) < 2 {
					engSubs = append(engSubs, domain.Subtitle{Language: "English", URL: u})
				}
			}
		}
		result := append(indSubs, engSubs...)
		p.mu.Lock()
		if len(p.lookupCache) > 2000 {
			now := time.Now()
			for k, v := range p.lookupCache {
				if now.After(v.expiresAt) {
					delete(p.lookupCache, k)
				}
			}
		}
		p.lookupCache[cacheKey] = lookupCacheEntry{subs: result, expiresAt: time.Now().Add(lookupCacheTTL)}
		p.mu.Unlock()
		return result, nil
	})
	if err != nil || val == nil {
		return nil
	}
	return val.([]domain.Subtitle)
}

// LookupMovieByIMDB returns external Indonesian (preferred), English, and fallback subtitle URLs
// from subtitle addon OpenSubtitles v3 and OpenSubtitles legacy REST for a movie IMDb ID (e.g. "tt6751668").
func (p *ExternalProvider) LookupMovieByIMDB(ctx context.Context, imdbID string) []domain.Subtitle {
	imdbID = strings.TrimSpace(imdbID)
	if imdbID == "" {
		return nil
	}
	targetURL := fmt.Sprintf("%s/subtitles/movie/%s.json", strings.TrimRight(p.addonBase, "/"), imdbID)
	subs := p.lookupAddonURL(ctx, "imdb:"+imdbID, targetURL)
	if !hasLangInSubs(subs, "Indonesian") || !hasLangInSubs(subs, "English") {
		digits := strings.TrimPrefix(strings.ToLower(imdbID), "tt")
		if digits != "" {
			osSubs := p.lookupOSRest(ctx, "osrest:imdb:"+digits, "/search/imdbid-"+url.PathEscape(digits))
			subs = mergeUniqueSubtitles(subs, osSubs)
		}
	}
	return subs
}

// LookupMovieByQuery searches OpenSubtitles legacy REST by title when IMDb lookup returned nothing.
func (p *ExternalProvider) LookupMovieByQuery(ctx context.Context, title string) []domain.Subtitle {
	q := strings.TrimSpace(title)
	if q == "" {
		return nil
	}
	return p.lookupOSRest(ctx, "osrest:q:"+strings.ToLower(q), "/search/query-"+url.PathEscape(strings.ToLower(q)))
}

// LookupSeriesByIMDB returns external Indonesian (preferred), English, and fallback subtitle URLs
// from subtitle addon OpenSubtitles v3 and OpenSubtitles legacy REST for a TV/K-Drama episode.
func (p *ExternalProvider) LookupSeriesByIMDB(ctx context.Context, imdbID string, season, episode int) []domain.Subtitle {
	imdbID = strings.TrimSpace(imdbID)
	if imdbID == "" || season <= 0 || episode <= 0 {
		return nil
	}
	cacheKey := fmt.Sprintf("imdb_tv:%s:%d:%d", imdbID, season, episode)
	targetURL := fmt.Sprintf("%s/subtitles/series/%s:%d:%d.json", strings.TrimRight(p.addonBase, "/"), imdbID, season, episode)
	subs := p.lookupAddonURL(ctx, cacheKey, targetURL)
	if !hasLangInSubs(subs, "Indonesian") || !hasLangInSubs(subs, "English") {
		digits := strings.TrimPrefix(strings.ToLower(imdbID), "tt")
		if digits != "" {
			path := fmt.Sprintf("/search/episode-%d/imdbid-%s/season-%d", episode, url.PathEscape(digits), season)
			osSubs := p.lookupOSRest(ctx, fmt.Sprintf("osrest:tv:%s:%d:%d", digits, season, episode), path)
			subs = mergeUniqueSubtitles(subs, osSubs)
		}
	}
	return subs
}

func hasLangInSubs(subs []domain.Subtitle, lang string) bool {
	for _, s := range subs {
		if strings.EqualFold(strings.TrimSpace(s.Language), lang) {
			return true
		}
	}
	return false
}

func mergeUniqueSubtitles(primary, secondary []domain.Subtitle) []domain.Subtitle {
	if len(secondary) == 0 {
		return primary
	}
	seen := make(map[string]bool, len(primary)+len(secondary))
	out := make([]domain.Subtitle, 0, len(primary)+len(secondary))
	for _, s := range primary {
		if u := strings.TrimSpace(s.URL); u != "" && !seen[u] {
			seen[u] = true
			out = append(out, s)
		}
	}
	for _, s := range secondary {
		if u := strings.TrimSpace(s.URL); u != "" && !seen[u] {
			seen[u] = true
			out = append(out, s)
		}
	}
	return out
}

func isPreferredFallbackSubLang(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "may", "msa", "ms", "tur", "tr", "spa", "es", "por", "pob", "pt", "pb", "fre", "fra", "fr", "ger", "deu", "de", "ara", "ar", "ita", "it", "nld", "nl":
		return true
	default:
		return false
	}
}

func (p *ExternalProvider) lookupOSRest(ctx context.Context, cacheKey, path string) []domain.Subtitle {
	if p.osRestBase == "" || (p.addonBase != defaultAddonBase && p.osRestBase == defaultOSRestBase) {
		return nil
	}
	p.mu.RLock()
	if entry, ok := p.lookupCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		p.mu.RUnlock()
		return entry.subs
	}
	p.mu.RUnlock()

	val, err, _ := p.lookupGroup.Do(cacheKey, func() (any, error) {
		lookupCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
		defer cancel()
		targetURL := strings.TrimRight(p.osRestBase, "/") + path
		req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "TemporaryUserAgent")
		req.Header.Set("Accept", "application/json")
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return []domain.Subtitle(nil), nil
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return nil, err
		}
		var rows []struct {
			ISO639          string `json:"ISO639"`
			SubLanguageID   string `json:"SubLanguageID"`
			SubDownloadLink string `json:"SubDownloadLink"`
		}
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, err
		}
		var indSubs, engSubs, prefOther, anyOther []domain.Subtitle
		seen := make(map[string]bool)
		for _, item := range rows {
			u := strings.TrimSpace(item.SubDownloadLink)
			if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
				continue
			}
			seen[u] = true
			lang := strings.ToLower(strings.TrimSpace(item.ISO639))
			if lang == "" {
				lang = strings.ToLower(strings.TrimSpace(item.SubLanguageID))
			}
			switch lang {
			case "id", "ind":
				if len(indSubs) < 3 {
					indSubs = append(indSubs, domain.Subtitle{Language: "Indonesian", URL: u})
				}
			case "en", "eng":
				if len(engSubs) < 3 {
					engSubs = append(engSubs, domain.Subtitle{Language: "English", URL: u})
				}
			default:
				if isPreferredFallbackSubLang(lang) {
					if len(prefOther) < 2 {
						prefOther = append(prefOther, domain.Subtitle{Language: lang, URL: u})
					}
				} else if len(anyOther) < 2 {
					anyOther = append(anyOther, domain.Subtitle{Language: lang, URL: u})
				}
			}
		}
		result := append(indSubs, engSubs...)
		if len(result) == 0 {
			result = append(prefOther, anyOther...)
		}
		p.mu.Lock()
		p.lookupCache[cacheKey] = lookupCacheEntry{subs: result, expiresAt: time.Now().Add(lookupCacheTTL)}
		p.mu.Unlock()
		return result, nil
	})
	if err != nil || val == nil {
		return nil
	}
	return val.([]domain.Subtitle)
}

func (p *ExternalProvider) lookupAddonURL(ctx context.Context, cacheKey, targetURL string) []domain.Subtitle {
	p.mu.RLock()
	if entry, ok := p.lookupCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		p.mu.RUnlock()
		return entry.subs
	}
	p.mu.RUnlock()

	val, err, _ := p.lookupGroup.Do(cacheKey, func() (any, error) {
		lookupCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 Pandoria/1.0")
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return []domain.Subtitle(nil), nil
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return nil, err
		}
		var parsed addonSubResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		var indSubs []domain.Subtitle
		var engSubs []domain.Subtitle
		var prefOther []domain.Subtitle
		var anyOther []domain.Subtitle
		seen := make(map[string]bool)
		for _, item := range parsed.Subtitles {
			u := strings.TrimSpace(item.URL)
			if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
				continue
			}
			seen[u] = true
			lang := strings.ToLower(strings.TrimSpace(item.Lang))
			switch lang {
			case "ind", "id":
				if len(indSubs) < 3 {
					indSubs = append(indSubs, domain.Subtitle{Language: "Indonesian", URL: u})
				}
			case "eng", "en":
				if len(engSubs) < 3 {
					engSubs = append(engSubs, domain.Subtitle{Language: "English", URL: u})
				}
			default:
				if isPreferredFallbackSubLang(lang) {
					if len(prefOther) < 2 {
						prefOther = append(prefOther, domain.Subtitle{Language: lang, URL: u})
					}
				} else if len(anyOther) < 2 {
					anyOther = append(anyOther, domain.Subtitle{Language: lang, URL: u})
				}
			}
		}
		result := append(indSubs, engSubs...)
		if len(result) == 0 {
			result = append(prefOther, anyOther...)
		}
		p.mu.Lock()
		if len(p.lookupCache) > 2000 {
			now := time.Now()
			for k, v := range p.lookupCache {
				if now.After(v.expiresAt) {
					delete(p.lookupCache, k)
				}
			}
		}
		p.lookupCache[cacheKey] = lookupCacheEntry{subs: result, expiresAt: time.Now().Add(lookupCacheTTL)}
		p.mu.Unlock()
		return result, nil
	})
	if err != nil || val == nil {
		return nil
	}
	return val.([]domain.Subtitle)
}
