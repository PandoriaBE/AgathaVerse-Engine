package subtitle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"micro_anime/internal/domain"
)

const (
	defaultSubDLAPIBase = "https://api.subdl.com/api/v1/subtitles"
	defaultSubDLDLBase  = "https://dl.subdl.com"
	subdlHitTTL         = 6 * time.Hour
	subdlMissTTL        = 30 * time.Minute
	subdlPerLanguage    = 2
	subdlDefaultPause   = 30 * time.Minute
)

// SetSubDLKey enables SubDL (api.subdl.com) as an anime subtitle source. An empty key disables it.
func (p *ExternalProvider) SetSubDLKey(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.subdlKey = strings.TrimSpace(key)
	p.subdlStatus = 0
	p.subdlPause = time.Time{}
}

type subdlResponse struct {
	Status    bool `json:"status"`
	Subtitles []struct {
		subdlFile
		FullSeason bool        `json:"full_season"`
		Files      []subdlFile `json:"unpack_files"`
	} `json:"subtitles"`
}

type subdlFile struct {
	ReleaseName string `json:"release_name"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	URL         string `json:"url"`
	Season      int    `json:"season"`
	Episode     *int   `json:"episode"`
	HI          bool   `json:"hi"`
}

var subdlSeasonPattern = regexp.MustCompile(`(?i)\bs(\d{1,2})[\s._-]*e\d`)

// Episode markers in release/file names, most specific first. SubDL's own episode field is unreliable
// (a whole batch of "- 08" … "- 12" uploads can all be tagged episode 1), so names win when they say.
var subdlEpisodePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bs\d{1,2}[\s._-]*e(\d{1,4})\b`),
	regexp.MustCompile(`(?i)\b(?:ep(?:isode)?|e)[\s._-]*(\d{1,4})\b`),
	regexp.MustCompile(`(?:^|[\s._])-[\s._]*(\d{1,4})(?:[\s._\-\[\(v]|$)`),
}

// subdlNameEpisode returns the episode number a release or file name states, or 0 when it states none.
func subdlNameEpisode(names ...string) int {
	for _, re := range subdlEpisodePatterns {
		for _, n := range names {
			if m := re.FindStringSubmatch(n); len(m) > 1 {
				if ep, err := strconv.Atoi(m[1]); err == nil && ep > 0 {
					return ep
				}
			}
		}
	}
	return 0
}

// lookupSubDL returns Indonesian and English SubDL subtitles for an IMDb title; episode <= 0 means a movie.
func (p *ExternalProvider) lookupSubDL(ctx context.Context, imdbID string, season, episode int) []domain.Subtitle {
	return p.searchSubDL(ctx, imdbID, season, episode, "ID,EN")
}

func (p *ExternalProvider) searchSubDL(ctx context.Context, imdbID string, season, episode int, languages string) []domain.Subtitle {
	if imdbID == "" {
		return nil
	}
	cacheKey := fmt.Sprintf("subdl:%s:%d:%d:%s", imdbID, season, episode, languages)
	p.mu.RLock()
	if entry, ok := p.lookupCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		p.mu.RUnlock()
		return entry.subs
	}
	p.mu.RUnlock()

	val, err, _ := p.lookupGroup.Do(cacheKey, func() (any, error) {
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		q := url.Values{}
		q.Set("imdb_id", imdbID)
		q.Set("languages", languages)
		q.Set("subs_per_page", "30")
		q.Set("unpack", "1")
		if episode > 0 {
			q.Set("type", "tv")
			q.Set("season_number", strconv.Itoa(max(season, 1)))
			q.Set("episode_number", strconv.Itoa(episode))
		} else {
			q.Set("type", "movie")
		}
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.subdlAPIBase+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		resp, err := p.doSubDL(req, "search")
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return nil, fmt.Errorf("subdl status %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return nil, err
		}
		var parsed subdlResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		if !parsed.Status {
			return nil, errors.New("subdl search unsuccessful")
		}

		type ranked struct {
			sub      domain.Subtitle
			verified bool
			hi       bool
		}
		var cands []ranked
		seen := map[string]bool{}
		files := make([]subdlFile, 0, len(parsed.Subtitles))
		for _, s := range parsed.Subtitles {
			if len(s.Files) == 0 {
				if !s.FullSeason {
					files = append(files, s.subdlFile)
				}
				continue
			}
			for _, f := range s.Files {
				if f.Language == "" {
					f.Language = s.Language
				}
				if f.Episode == nil && len(s.Files) == 1 && !s.FullSeason {
					f.Episode = s.Episode
				}
				f.HI = f.HI || s.HI
				files = append(files, f)
			}
		}
		for _, s := range files {
			var lang string
			switch strings.ToUpper(strings.TrimSpace(s.Language)) {
			case "ID":
				if languages == "EN" {
					continue
				}
				lang = "Indonesian"
			case "EN":
				if languages == "ID" {
					continue
				}
				lang = "English"
			default:
				continue
			}
			dl := p.subdlDownloadURL(s.URL)
			if dl == "" || seen[dl] {
				continue
			}
			verified := true
			if episode > 0 {
				namedSeason := s.Season
				for _, name := range []string{s.Name, s.ReleaseName} {
					if match := subdlSeasonPattern.FindStringSubmatch(name); len(match) > 1 {
						namedSeason, _ = strconv.Atoi(match[1])
						break
					}
				}
				if namedSeason > 0 && namedSeason != max(season, 1) {
					continue
				}
				switch named := subdlNameEpisode(s.Name, s.ReleaseName); {
				case named > 0:
					if named != episode {
						continue
					}
				case s.Episode != nil && *s.Episode == episode:
					verified = false
				default:
					continue
				}
			}
			seen[dl] = true
			cands = append(cands, ranked{sub: domain.Subtitle{Language: lang, URL: dl}, verified: verified, hi: s.HI})
		}
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].verified != cands[j].verified {
				return cands[i].verified
			}
			return !cands[i].hi && cands[j].hi
		})
		var ind, eng []domain.Subtitle
		for _, c := range cands {
			if c.sub.Language == "Indonesian" && len(ind) < subdlPerLanguage {
				ind = append(ind, c.sub)
			} else if c.sub.Language == "English" && len(eng) < subdlPerLanguage {
				eng = append(eng, c.sub)
			}
		}
		result := append(ind, eng...)
		ttl := subdlHitTTL
		if len(result) == 0 {
			ttl = subdlMissTTL
		}
		p.mu.Lock()
		p.lookupCache[cacheKey] = lookupCacheEntry{subs: result, expiresAt: time.Now().Add(ttl)}
		p.mu.Unlock()
		return result, nil
	})
	if err != nil || val == nil {
		return nil
	}
	return val.([]domain.Subtitle)
}

// DownloadSubDL applies the key only to the configured SubDL origin. Client tokens contain only the path.
func (p *ExternalProvider) DownloadSubDL(req *http.Request) (*http.Response, bool, error) {
	base, err := url.Parse(p.subdlDLBase)
	if err != nil || req.URL.Scheme != base.Scheme || !strings.EqualFold(req.URL.Host, base.Host) ||
		!strings.HasPrefix(req.URL.Path, "/subtitle/") {
		return nil, false, nil
	}
	p.mu.RLock()
	hasKey := p.subdlKey != ""
	p.mu.RUnlock()
	if !hasKey {
		return nil, false, nil
	}
	resp, err := p.doSubDL(req, "download")
	return resp, true, err
}

func (p *ExternalProvider) doSubDL(req *http.Request, operation string) (*http.Response, error) {
	select {
	case p.subdlSlot <- struct{}{}:
		defer func() { <-p.subdlSlot }()
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	p.mu.RLock()
	key, status, pause := p.subdlKey, p.subdlStatus, p.subdlPause
	p.mu.RUnlock()
	switch {
	case key == "":
		return nil, errors.New("subdl key not configured")
	case status == http.StatusUnauthorized || time.Now().Before(pause):
		return nil, fmt.Errorf("subdl paused after HTTP %d", status)
	}

	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", "Pandoria/1.0")
	if operation == "search" {
		q := req.URL.Query()
		q.Set("api_key", key)
		req.URL.RawQuery = q.Encode()
	} else {
		req.Header.Set("X-API-Key", key)
		req.Header.Del("Referer")
		req.Header.Del("Origin")
	}
	client := *p.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("subdl transport failure")
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		now := time.Now()
		until := now.Add(subdlDefaultPause)
		if resp.StatusCode == http.StatusTooManyRequests {
			if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds >= 0 {
				until = now.Add(time.Duration(seconds) * time.Second)
			} else if next, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil && next.After(now) {
				until = next
			} else if unix, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && unix > now.Unix() {
				until = time.Unix(unix, 0)
			}
		}
		p.mu.Lock()
		if p.subdlKey == key {
			p.subdlStatus, p.subdlPause = resp.StatusCode, until
		}
		p.mu.Unlock()
		if resp.StatusCode == http.StatusUnauthorized {
			slog.Warn("subdl key rejected", "operation", operation, "httpStatus", resp.StatusCode)
		} else {
			slog.Warn("subdl temporarily paused", "operation", operation, "httpStatus", resp.StatusCode, "retryAt", until)
		}
	}
	return resp, nil
}

// Strip any query parameters before sealing a download URL into a client token.
func (p *ExternalProvider) subdlDownloadURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.HasPrefix(u.Path, "/subtitle/") {
		return ""
	}
	return strings.TrimRight(p.subdlDLBase, "/") + u.Path
}
