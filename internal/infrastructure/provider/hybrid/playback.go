package hybrid

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/sources"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/netutil"
	"micro_anime/internal/platform/streamtoken"
)

type StreamExtractor interface {
	Extract(ctx context.Context, title string, episode int) (*sources.ExtractedStream, error)
}

type ExternalSubtitleFinder interface {
	Lookup(ctx context.Context, animeID string, episode int) []domain.Subtitle
}

type PlaybackProvider struct {
	repo        playbackStore
	metadata    domain.MetadataProvider
	extractor   StreamExtractor
	extSub      ExternalSubtitleFinder
	baseURL     string
	sealer      *streamtoken.Sealer
	episodes    episodeResolver
	probeHTTP   *http.Client
	legacyMovie bool
}

// NewMoviePlayback keeps the existing anime-movie resolver behavior.
func NewMoviePlayback(repo *repository.Repository, metadata domain.MetadataProvider, extractor StreamExtractor, baseURL string) *PlaybackProvider {
	p := New(repo, metadata, extractor, baseURL)
	p.legacyMovie = true
	return p
}

func New(repo *repository.Repository, metadata domain.MetadataProvider, extractor StreamExtractor, baseURL string) *PlaybackProvider {
	p := &PlaybackProvider{
		metadata:  metadata,
		extractor: extractor,
		baseURL:   strings.TrimRight(baseURL, "/"),
		sealer:    streamtoken.New(""),
		probeHTTP: netutil.NewHTTPClient(5*time.Second, false),
	}
	if repo != nil {
		p.repo = repo
	}
	return p
}

func (p *PlaybackProvider) SetTokenSealer(s *streamtoken.Sealer) {
	if s != nil {
		p.sealer = s
	}
}

func (p *PlaybackProvider) SetExternalSubtitleProvider(e ExternalSubtitleFinder) {
	p.extSub = e
}

var titleNoisePattern = regexp.MustCompile(`(?i)\s*(\(TV\)|\(20\d\d\)|\(19\d\d\))`)
var seasonSubtitlePattern = regexp.MustCompile(`(?i)^(.*?)\s+Season\s+(\d+)\s*[-:—–]`)

func cleanTitle(raw string) string {
	cleaned := titleNoisePattern.ReplaceAllString(raw, "")
	cleaned = strings.TrimSpace(cleaned)
	return cleaned
}

func titleCandidates(primary string, alts []string) []string {
	seen := make(map[string]bool)
	var candidates []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true

		if m := seasonSubtitlePattern.FindStringSubmatch(s); len(m) > 2 {
			simplified := fmt.Sprintf("%s Season %s", strings.TrimSpace(m[1]), m[2])
			if !seen[simplified] {
				seen[simplified] = true
				candidates = append(candidates, simplified)
			}
		}

		candidates = append(candidates, s)
		c := cleanTitle(s)
		if c != "" && !seen[c] {
			seen[c] = true
			candidates = append(candidates, c)
		}
	}

	add(primary)
	for _, alt := range alts {
		add(alt)
	}
	return candidates
}

var (
	resPattern        = regexp.MustCompile(`/(360|480|720|1080|1440|2160)/`)
	resEncodedPattern = regexp.MustCompile(`(?i)%2F(360|480|720|1080|1440|2160)%2F`)
)

func qualityRank(q string) int {
	clean := strings.TrimSuffix(q, "p")
	n, _ := strconv.Atoi(clean)
	return n
}

func availableQualitiesForMax(maxQ string) []string {
	rank := qualityRank(maxQ)
	if rank >= 1080 || rank == 0 {
		return []string{"1080p", "720p", "480p", "360p"}
	}
	if rank >= 720 {
		return []string{"720p", "480p", "360p"}
	}
	if rank >= 480 {
		return []string{"480p", "360p"}
	}
	return []string{"360p"}
}

func isQualityAvailable(requested, maxQ string) bool {
	if requested == "" || requested == "auto" {
		return true
	}
	reqRank := qualityRank(requested)
	maxRank := qualityRank(maxQ)
	if maxRank == 0 {
		maxRank = 1080
	}
	return reqRank <= maxRank
}

func adjustURLQuality(rawURL, targetQuality string) string {
	if rawURL == "" {
		return rawURL
	}
	targetRes := strings.TrimSuffix(targetQuality, "p")
	if targetQuality == "auto" || targetQuality == "" {
		targetRes = "1080"
	}
	out := resPattern.ReplaceAllString(rawURL, "/"+targetRes+"/")
	out = resEncodedPattern.ReplaceAllString(out, "%2F"+targetRes+"%2F")
	out = strings.Replace(out, "/api/v1/anime/stream/proxy", "/stream/proxy", 1)
	return out
}

func (p *PlaybackProvider) proxyURL(target string) string {
	return p.proxyURLWithOptions(target, "", "")
}

func (p *PlaybackProvider) proxyURLWithOptions(target, referer, audioURL string) string {
	sealer := p.sealer
	if sealer == nil {
		sealer = streamtoken.New("")
	}
	ref := strings.TrimSpace(referer)
	if ref == sources.DefaultReferer {
		ref = ""
	}
	tok, err := sealer.Seal(streamtoken.Payload{
		URL:     strings.TrimSpace(target),
		Referer: ref,
		Audio:   strings.TrimSpace(audioURL),
		Exp:     time.Now().UTC().Add(streamtoken.DefaultStreamTTL).Unix(),
	})
	if err != nil {
		return ""
	}
	if p.baseURL == "" {
		return fmt.Sprintf("/stream/proxy?t=%s", tok)
	}
	return fmt.Sprintf("%s/stream/proxy?t=%s", p.baseURL, tok)
}

func sortedQualityKeys(m map[string]repository.QualitySource) []string {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v.URL != "" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		return qualityRank(keys[i]) > qualityRank(keys[j])
	})
	return keys
}

func selectFromQualityMap(qMap map[string]repository.QualitySource, requested string) (string, repository.QualitySource, bool) {
	if requested != "" && requested != "auto" {
		if src, ok := qMap[requested]; ok && src.URL != "" {
			return requested, src, true
		}
	}
	for _, q := range sortedQualityKeys(qMap) {
		if src, ok := qMap[q]; ok && src.URL != "" {
			return q, src, true
		}
	}
	return "", repository.QualitySource{}, false
}

func isLegacyMirrorURL(u string) bool {
	return sources.IsLegacyMirrorURL(u)
}

func unwrapRawStreamURL(u string) string {
	trimmed := strings.TrimSpace(u)
	if trimmed == "" || !strings.Contains(trimmed, "/stream/proxy") {
		return trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	if raw := strings.TrimSpace(parsed.Query().Get("url")); raw != "" {
		return raw
	}
	return trimmed
}

func extractRawSubURL(u string) string {
	trimmed := strings.TrimSpace(u)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "/stream/subtitle") || strings.Contains(trimmed, "/stream/proxy") {
		if parsed, err := url.Parse(trimmed); err == nil {
			if raw := strings.TrimSpace(parsed.Query().Get("url")); raw != "" {
				return raw
			}
		}
	}
	return trimmed
}

var m3u8SubClient = netutil.NewHTTPClient(10*time.Second, false)

func (p *PlaybackProvider) probeLegacyMirror360p(ctx context.Context, raw1080URL string) (string, bool) {
	url360 := adjustURLQuality(raw1080URL, "360p")
	if url360 == "" || url360 == raw1080URL {
		return "", false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, url360, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	req.Header.Set("Referer", sources.DefaultReferer)
	resp, err := m3u8SubClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", false
	}
	body := string(bodyBytes)
	if !strings.HasPrefix(strings.TrimSpace(body), "#EXTM3U") {
		return "", false
	}
	// If upstream /360/ playlist still references /1080/ segments, it is not a genuine 360p stream.
	if strings.Contains(body, "/1080/") {
		return "", false
	}
	return url360, true
}

func (p *PlaybackProvider) extractSubsFromM3U8(ctx context.Context, m3u8URL, referer string) []domain.Subtitle {
	cleanURL := strings.TrimSpace(m3u8URL)
	if cleanURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	if referer == "" {
		referer = sources.DefaultReferer
	}
	req.Header.Set("Referer", referer)
	resp, err := m3u8SubClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	baseParsed, _ := url.Parse(cleanURL)
	var subs []domain.Subtitle
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 64*1024))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#EXT-X-MEDIA:TYPE=SUBTITLES") {
			lang := "English"
			if strings.Contains(line, `LANGUAGE="id"`) || strings.Contains(line, `NAME="Indonesian"`) || strings.Contains(line, `NAME="Indonesia"`) {
				lang = "Indonesian"
			}
			uriIdx := strings.Index(line, `URI="`)
			if uriIdx != -1 {
				uriRest := line[uriIdx+5:]
				if endIdx := strings.Index(uriRest, `"`); endIdx != -1 {
					subURI := strings.TrimSpace(uriRest[:endIdx])
					if baseParsed != nil && subURI != "" {
						if rel, err := url.Parse(subURI); err == nil {
							subURI = baseParsed.ResolveReference(rel).String()
						}
					}
					subs = append(subs, domain.Subtitle{
						Language: lang,
						URL:      subURI,
						Referer:  referer,
					})
				}
			}
		}
	}
	return subs
}

func (p *PlaybackProvider) sealSubtitleURL(rawURL, referer, lang, source, animeID string, episode int, fallbacks []streamtoken.Alt) string {
	sealer := p.sealer
	if sealer == nil {
		sealer = streamtoken.New("")
	}
	base := p.baseURL
	if base == "" {
		base = "https://pandoria.web.id"
	}
	ref := strings.TrimSpace(referer)
	if ref == sources.DefaultReferer {
		ref = ""
	}
	tok, err := sealer.Seal(streamtoken.Payload{
		URL:           strings.TrimSpace(rawURL),
		Referer:       ref,
		Lang:          lang,
		Source:        source,
		AnimeID:       animeID,
		Episode:       episode,
		AnimeSubtitle: !p.legacyMovie,
		Fallback:      fallbacks,
		Exp:           time.Now().UTC().Add(streamtoken.DefaultSubtitleTTL).Unix(),
	})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s/stream/subtitle?t=%s", base, tok)
}

func (p *PlaybackProvider) buildSubtitles(subs []domain.Subtitle, defaultReferer, animeID string, episode int) []domain.Subtitle {
	type candidate struct {
		url     string
		referer string
		source  string
	}
	var indoCands []candidate
	var engCands []candidate
	seenURL := make(map[string]bool)

	for _, s := range subs {
		rawURL := extractRawSubURL(s.URL)
		if rawURL == "" || (!strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") && rawURL != "cache://db") {
			continue
		}
		if seenURL[rawURL] && rawURL != "cache://db" {
			continue
		}
		seenURL[rawURL] = true
		ref := strings.TrimSpace(s.Referer)
		if ref == "" {
			ref = strings.TrimSpace(defaultReferer)
		}
		if strings.EqualFold(s.Language, "indonesian") || strings.EqualFold(s.Language, "indonesia") {
			indoCands = append(indoCands, candidate{url: rawURL, referer: ref, source: "id"})
		} else {
			engCands = append(engCands, candidate{url: rawURL, referer: ref, source: "en"})
		}
	}

	if len(indoCands) == 0 && len(engCands) == 0 {
		return []domain.Subtitle{}
	}

	buildFallbacks := func(primaryURL string, lists ...[]candidate) []streamtoken.Alt {
		var alts []streamtoken.Alt
		seen := map[string]bool{primaryURL: true, "cache://db": true}
		for _, list := range lists {
			for _, c := range list {
				if seen[c.url] {
					continue
				}
				seen[c.url] = true
				ref := c.referer
				if ref == sources.DefaultReferer {
					ref = ""
				}
				alts = append(alts, streamtoken.Alt{URL: c.url, Referer: ref, Source: c.source})
				if len(alts) >= 3 {
					return alts
				}
			}
		}
		return alts
	}

	var out []domain.Subtitle
	// Indonesian track first (native Indonesian if available, otherwise translated from English)
	if len(indoCands) > 0 {
		primary := indoCands[0]
		alts := buildFallbacks(primary.url, indoCands[1:], engCands)
		if u := p.sealSubtitleURL(primary.url, primary.referer, "id", "id", animeID, episode, alts); u != "" {
			out = append(out, domain.Subtitle{Language: "Indonesian", URL: u})
		}
	} else if len(engCands) > 0 {
		primary := engCands[0]
		alts := buildFallbacks(primary.url, engCands[1:])
		if u := p.sealSubtitleURL(primary.url, primary.referer, "id", "en", animeID, episode, alts); u != "" {
			out = append(out, domain.Subtitle{Language: "Indonesian", URL: u})
		}
	}

	// English track second
	if len(engCands) > 0 {
		primary := engCands[0]
		alts := buildFallbacks(primary.url, engCands[1:])
		if u := p.sealSubtitleURL(primary.url, primary.referer, "en", "en", animeID, episode, alts); u != "" {
			out = append(out, domain.Subtitle{Language: "English", URL: u})
		}
	} else if len(indoCands) > 0 {
		primary := indoCands[0]
		alts := buildFallbacks(primary.url, indoCands[1:])
		if u := p.sealSubtitleURL(primary.url, primary.referer, "en", "id", animeID, episode, alts); u != "" {
			out = append(out, domain.Subtitle{Language: "English", URL: u})
		}
	}

	return out
}

func (p *PlaybackProvider) enrichMissingSubtitles(ctx context.Context, subs []domain.Subtitle, animeID string, episode int) []domain.Subtitle {
	if len(subs) > 0 {
		return subs
	}
	if p.repo != nil {
		if has, err := p.repo.HasAnySubtitle(ctx, animeID, episode); err == nil && has {
			return []domain.Subtitle{
				{Language: "Indonesian", URL: "cache://db"},
				{Language: "English", URL: "cache://db"},
			}
		}
	}
	if p.extSub != nil {
		if extSubs := p.extSub.Lookup(ctx, animeID, episode); len(extSubs) > 0 {
			return extSubs
		}
	}
	return subs
}

func (p *PlaybackProvider) resolve(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	// 1. Check DB cache
	if p.repo != nil {
		if stream, subs, qualityMap, referer, err := p.repo.GetStreamWithQualities(ctx, req.AnimeID, req.Episode); err == nil && stream != nil {
			refreshDue := p.refreshDue(stream.ExpiresAt)
			if refreshDue {
				defer p.refreshEpisode(ctx, req, stream.ExpiresAt)
			}
			effectiveRef := referer
			if len(qualityMap) > 0 {
				if _, chosen, ok := selectFromQualityMap(qualityMap, req.Quality); ok && chosen.Referer != "" {
					effectiveRef = chosen.Referer
				}
			}
			subs = p.enrichMissingSubtitles(ctx, subs, req.AnimeID, req.Episode)
			finalSubs := p.buildSubtitles(subs, effectiveRef, req.AnimeID, req.Episode)
			exp := stream.ExpiresAt
			if exp == "" {
				exp = time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
			}

			// Preferred path: DB stores real distinct quality -> {url, referer, audio} map.
			if len(qualityMap) > 0 {
				avail := sortedQualityKeys(qualityMap)
				actualQ, chosen, ok := selectFromQualityMap(qualityMap, req.Quality)
				if ok {
					ref := chosen.Referer
					if ref == "" {
						ref = referer
					}
					proxied := p.proxyURLWithOptions(chosen.URL, ref, chosen.Audio)
					return &domain.Stream{
						URL:       proxied,
						Quality:   actualQ,
						ExpiresAt: exp,
					}, avail, finalSubs, nil
				}
			}

			// Legacy source A (mirror.example.net): verify once whether /360/ genuinely exists (not 404 or
			// serving /1080/ segments) and persist the honest qualityMap so subsequent requests are instant.
			if isLegacyMirrorURL(stream.URL) {
				raw1080 := unwrapRawStreamURL(stream.URL)
				upgradedMap := map[string]repository.QualitySource{
					"1080p": {URL: raw1080, Referer: sources.DefaultReferer},
				}
				if url360, ok := p.probeLegacyMirror360p(ctx, raw1080); ok {
					upgradedMap["360p"] = repository.QualitySource{URL: url360, Referer: sources.DefaultReferer}
				}
				avail := sortedQualityKeys(upgradedMap)
				actualQ, chosen, _ := selectFromQualityMap(upgradedMap, req.Quality)
				proxied := p.proxyURLWithOptions(chosen.URL, chosen.Referer, "")
				dbStream := &domain.Stream{
					URL:       raw1080,
					Quality:   "1080p",
					ExpiresAt: exp,
				}
				if !refreshDue && !p.refreshDue(exp) {
					_ = p.repo.SaveStreamWithQualities(ctx, req.AnimeID, req.Episode, dbStream, subs, upgradedMap, sources.DefaultReferer)
				}
				return &domain.Stream{
					URL:       proxied,
					Quality:   actualQ,
					ExpiresAt: exp,
				}, avail, finalSubs, nil
			}

			// Legacy single-URL row without qualityMap: unwrap and seal so no upstream URL or old host leaks.
			maxQuality := stream.Quality
			if maxQuality == "" || maxQuality == "auto" {
				maxQuality = "1080p"
			}
			rawLegacy := unwrapRawStreamURL(stream.URL)
			proxiedLegacy := p.proxyURLWithOptions(rawLegacy, referer, "")
			return &domain.Stream{
				URL:       proxiedLegacy,
				Quality:   maxQuality,
				ExpiresAt: exp,
			}, []string{maxQuality}, finalSubs, nil
		}
	}

	var record *episodeSource
	var err error
	if p.legacyMovie {
		record, err = p.extractEpisode(ctx, req, false)
		if err == nil && p.repo != nil {
			_ = p.repo.SaveStreamWithQualities(ctx, req.AnimeID, req.Episode, record.stream, record.subtitles, record.qualities, record.referer)
		}
	} else {
		record, err = p.loadEpisode(ctx, req, "")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	selectedQuality, source, ok := selectFromQualityMap(record.qualities, req.Quality)
	if !ok {
		selectedQuality = record.stream.Quality
		source = repository.QualitySource{URL: unwrapRawStreamURL(record.stream.URL), Referer: record.referer}
	}
	if source.Referer == "" {
		source.Referer = record.referer
	}
	proxied := p.proxyURLWithOptions(source.URL, source.Referer, source.Audio)
	finalSubs := p.buildSubtitles(record.subtitles, source.Referer, req.AnimeID, req.Episode)
	available := sortedQualityKeys(record.qualities)
	if len(available) == 0 {
		available = []string{selectedQuality}
	}
	return &domain.Stream{URL: proxied, Quality: selectedQuality, Format: "hls", ExpiresAt: record.stream.ExpiresAt}, available, finalSubs, nil
}

func (p *PlaybackProvider) extractEpisode(ctx context.Context, req domain.PlaybackRequest, refreshing bool) (*episodeSource, error) {
	if p.extractor == nil {
		return nil, apperror.New(apperror.ExtractorUnavailable, nil)
	}

	// 3. Lookup anime title from metadata
	candidates := []string{req.AnimeID}
	var metadataFound, movie bool
	if p.metadata != nil {
		if anime, err := p.metadata.Detail(ctx, req.AnimeID); err == nil && anime != nil {
			metadataFound = true
			movie = anime.Format == "MOVIE"
			if refreshing && movie {
				return nil, errMovieRefresh
			}
			if anime.Status == "NOT_YET_RELEASED" {
				return nil, apperror.New(apperror.EpisodeNotFound, nil)
			}
			if (anime.Status == "FINISHED" || p.legacyMovie) && anime.TotalEpisodes > 0 && req.Episode > anime.TotalEpisodes {
				return nil, apperror.New(apperror.EpisodeNotFound, nil)
			}
			if titles := titleCandidates(anime.Title, anime.AlternativeTitles); len(titles) > 0 || p.legacyMovie {
				candidates = titles
			}
		}
	}
	if refreshing && !metadataFound {
		if ctx.Err() != nil {
			return nil, playbackExtractionError(ctx.Err())
		}
		return nil, apperror.New(apperror.ExtractorUnavailable, nil)
	}

	// 4. Extract stream trying each candidate title
	var extracted *sources.ExtractedStream
	var extractErr error
	for _, candidate := range candidates {
		if ctx.Err() != nil && !p.legacyMovie {
			return nil, apperror.New(apperror.ExtractorTimeout, nil)
		}
		extracted, extractErr = p.extractor.Extract(ctx, candidate, req.Episode)
		if extractErr == nil && extracted != nil && extracted.Stream != nil {
			break
		}
		if extractErr == nil {
			extractErr = apperror.New(apperror.ExtractorInvalidResponse, nil)
		}
	}
	if extractErr != nil || extracted == nil {
		if p.legacyMovie {
			return nil, apperror.New(apperror.EpisodeNotFound, nil)
		}
		return nil, playbackExtractionError(extractErr)
	}

	// 5. Build clean quality -> {url, referer, audio} map from extracted streams
	qualityMap := make(map[string]repository.QualitySource)
	for q, u := range extracted.QualityStreams {
		if u == "" {
			continue
		}
		ref := extracted.Referer
		if r, ok := extracted.QualityReferers[q]; ok && r != "" {
			ref = r
		}
		aud := ""
		if a, ok := extracted.QualityAudios[q]; ok && a != "" {
			aud = a
		}
		qualityMap[q] = repository.QualitySource{URL: u, Referer: ref, Audio: aud}
	}
	// If legacy mirror.example.net came back with only one URL, expose 360p only when upstream genuinely provides it.
	if len(qualityMap) == 0 && extracted.Stream != nil && extracted.Stream.URL != "" {
		if isLegacyMirrorURL(extracted.Stream.URL) {
			raw1080 := adjustURLQuality(extracted.Stream.URL, "1080p")
			qualityMap["1080p"] = repository.QualitySource{URL: raw1080, Referer: extracted.Referer}
			if url360, ok := p.probeLegacyMirror360p(ctx, raw1080); ok {
				qualityMap["360p"] = repository.QualitySource{URL: url360, Referer: extracted.Referer}
			}
		} else {
			q := extracted.Stream.Quality
			if q == "" || q == "auto" {
				q = "1080p"
			}
			qualityMap[q] = repository.QualitySource{URL: extracted.Stream.URL, Referer: extracted.Referer, Audio: extracted.Audio}
		}
	}

	rawStreamURL := extracted.Stream.URL
	selectedQuality := extracted.Stream.Quality
	selectedRef := extracted.Referer
	preferredQuality := "auto"
	if p.legacyMovie {
		preferredQuality = req.Quality
	}
	if matchedQ, chosen, ok := selectFromQualityMap(qualityMap, preferredQuality); ok {
		rawStreamURL = chosen.URL
		selectedQuality = matchedQ
		if chosen.Referer != "" {
			selectedRef = chosen.Referer
		}
	}
	if !p.legacyMovie && (rawStreamURL == "" || len(qualityMap) == 0) {
		return nil, apperror.New(apperror.ExtractorInvalidResponse, nil)
	}
	if selectedQuality == "" || selectedQuality == "auto" {
		selectedQuality = "1080p"
	}

	subs := append([]domain.Subtitle(nil), extracted.Subtitles...)
	if len(subs) == 0 {
		if strings.Contains(rawStreamURL, "&sub=") {
			subParam := ""
			if idx := strings.Index(rawStreamURL, "&sub="); idx != -1 {
				subParam = rawStreamURL[idx+5:]
				if unescaped, err := url.QueryUnescape(subParam); err == nil && unescaped != "" {
					subParam = unescaped
				}
			}
			if subParam != "" {
				subs = append(subs, domain.Subtitle{
					Language: "English",
					URL:      subParam,
					Referer:  selectedRef,
				})
			}
		} else {
			m3u8Subs := p.extractSubsFromM3U8(ctx, rawStreamURL, selectedRef)
			if len(m3u8Subs) > 0 {
				subs = m3u8Subs
			}
		}
	}

	if !p.legacyMovie {
		for i := range subs {
			if subs[i].Referer == "" {
				subs[i].Referer = selectedRef
			}
		}
	}
	subs = p.enrichMissingSubtitles(ctx, subs, req.AnimeID, req.Episode)

	ttl := 2 * time.Hour
	if isLegacyMirrorURL(rawStreamURL) {
		ttl = 6 * time.Hour
	}
	exp := extracted.Stream.ExpiresAt
	if exp == "" {
		exp = time.Now().UTC().Add(ttl).Format(time.RFC3339)
	}
	return &episodeSource{
		stream:    &domain.Stream{URL: rawStreamURL, Quality: selectedQuality, ExpiresAt: exp},
		subtitles: subs,
		qualities: qualityMap,
		referer:   selectedRef,
		movie:     movie,
	}, nil
}

func (p *PlaybackProvider) ResolveAll(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	stream, qualities, subs, err := p.resolve(ctx, req)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(qualities) == 0 {
		qualities = []string{"1080p", "720p", "480p", "360p"}
	}
	return stream, qualities, subs, nil
}

func (p *PlaybackProvider) Stream(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, error) {
	stream, _, _, err := p.resolve(ctx, req)
	return stream, err
}

func (p *PlaybackProvider) Qualities(ctx context.Context, req domain.PlaybackRequest) ([]string, error) {
	_, qualities, _, err := p.resolve(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(qualities) == 0 {
		return []string{"1080p", "720p", "480p", "360p"}, nil
	}
	return qualities, nil
}

func (p *PlaybackProvider) Subtitles(ctx context.Context, req domain.PlaybackRequest) ([]domain.Subtitle, error) {
	_, _, subs, err := p.resolve(ctx, req)
	if err != nil {
		return nil, err
	}
	return subs, nil
}

func (p *PlaybackProvider) Start(ctx context.Context, userID string, req domain.PlaybackRequest) (*domain.DownloadJob, error) {
	job := &domain.DownloadJob{
		JobID:   uuid.NewString(),
		Status:  "completed",
		AnimeID: req.AnimeID,
		Episode: req.Episode,
	}
	return job, nil
}
