package usecase

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/subtitle"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/streamtoken"
)

type MoviegatSubtitleStore interface {
	GetSubtitleContent(ctx context.Context, animeID string, episode int, lang string) (string, bool, error)
}

type MoviegatExternalSubtitleFinder interface {
	LookupMovieByIMDB(ctx context.Context, imdbID string) []domain.Subtitle
	LookupSeriesByIMDB(ctx context.Context, imdbID string, season, episode int) []domain.Subtitle
}

type moviegatQuerySubtitleFinder interface {
	LookupMovieByQuery(ctx context.Context, title string) []domain.Subtitle
}

type moviegatAvailabilityChecker interface {
	IsMovieStreamUnavailable(movieID string) bool
	IsSeriesEpisodeStreamUnavailable(seriesID string, season, episode int) bool
}

type moviegatNegativeCacheClearer interface {
	ClearMovieNegativeCache(movieID string)
	ClearSeriesEpisodeNegativeCache(seriesID string, season, episode int)
}

type cacheTTLSetter interface {
	SetWithTTL(ctx context.Context, key string, value any, ttl time.Duration)
}

type cacheKeyDeleter interface {
	Delete(ctx context.Context, key string)
}

const moviegatNegativeCacheTTL = 2 * time.Hour

func movieNegKey(movieID string) string {
	return "micro_anime:v1:moviegat_neg:movie:" + strings.TrimSpace(movieID)
}

func seriesEpNegKey(seriesID string, season, episode int) string {
	if season < 1 {
		season = 1
	}
	if episode < 1 {
		episode = 1
	}
	return fmt.Sprintf("micro_anime:v1:moviegat_neg:series:%s:%d:%d", strings.TrimSpace(seriesID), season, episode)
}

func (s *MoviegatService) markUnavailable(ctx context.Context, key string) {
	if s.cache == nil || key == "" {
		return
	}
	if ts, ok := s.cache.(cacheTTLSetter); ok {
		ts.SetWithTTL(ctx, key, true, moviegatNegativeCacheTTL)
		return
	}
	s.cache.Set(ctx, key, true)
}

func (s *MoviegatService) clearUnavailable(ctx context.Context, key string) {
	if s.cache == nil || key == "" {
		return
	}
	if d, ok := s.cache.(cacheKeyDeleter); ok {
		d.Delete(ctx, key)
	}
}

func (s *MoviegatService) isMovieUnavailable(ctx context.Context, movieID string) bool {
	if checker, ok := s.resolver.(moviegatAvailabilityChecker); ok && checker.IsMovieStreamUnavailable(movieID) {
		return true
	}
	if s.cache != nil {
		var neg bool
		if s.cache.Get(ctx, movieNegKey(movieID), &neg) && neg {
			return true
		}
	}
	return false
}

func (s *MoviegatService) isSeriesEpisodeUnavailable(ctx context.Context, seriesID string, season, episode int) bool {
	if checker, ok := s.resolver.(moviegatAvailabilityChecker); ok && checker.IsSeriesEpisodeStreamUnavailable(seriesID, season, episode) {
		return true
	}
	if s.cache != nil {
		var neg bool
		if s.cache.Get(ctx, seriesEpNegKey(seriesID, season, episode), &neg) && neg {
			return true
		}
	}
	return false
}

func applyMoviegatStreamStatus(item *domain.Moviegat, inDB, hasResolver, unavailable bool) {
	if inDB {
		item.HasStream = true
		item.StreamStatus = domain.StreamStatusReady
		return
	}
	if hasResolver && !unavailable && isAiredContent(item.ReleaseDate, item.Year, item.Status) {
		item.HasStream = true
		item.StreamStatus = domain.StreamStatusOnDemand
		return
	}
	item.HasStream = false
	item.StreamStatus = domain.StreamStatusUnavailable
}

func applyMoviegatEpisodeStreamStatus(ep *domain.MoviegatEpisode, inDB, hasResolver, unavailable bool) {
	if inDB {
		ep.HasStream = true
		ep.StreamStatus = domain.StreamStatusReady
		return
	}
	if hasResolver && !unavailable && (ep.AiredAt == "" || isAiredContent(ep.AiredAt, 0, "")) {
		ep.HasStream = true
		ep.StreamStatus = domain.StreamStatusOnDemand
		return
	}
	ep.HasStream = false
	ep.StreamStatus = domain.StreamStatusUnavailable
}

type MoviegatService struct {
	catalog          domain.MoviegatCatalogProvider
	streams          domain.MoviegatStreamRepository
	resolver         domain.MoviegatStreamResolver
	subStore         MoviegatSubtitleStore
	extSub           MoviegatExternalSubtitleFinder
	sealer           *streamtoken.Sealer
	baseURL          string
	cache            domain.Cache
	group            singleflight.Group
	sdUpgradeMu      sync.Mutex
	sdUpgradeChecked map[string]time.Time
	hdQueue          *movieHDQueue
	streamSaveMu     sync.Mutex
}

func NewMoviegatService(
	catalog domain.MoviegatCatalogProvider,
	streams domain.MoviegatStreamRepository,
	subStore MoviegatSubtitleStore,
	extSub MoviegatExternalSubtitleFinder,
	sealer *streamtoken.Sealer,
	baseURL string,
	cache domain.Cache,
) *MoviegatService {
	if sealer == nil {
		sealer = streamtoken.New("")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://pandoria.web.id"
	}
	return &MoviegatService{
		catalog:          catalog,
		streams:          streams,
		subStore:         subStore,
		extSub:           extSub,
		sealer:           sealer,
		baseURL:          base,
		cache:            cache,
		sdUpgradeChecked: make(map[string]time.Time),
	}
}

func (s *MoviegatService) SetResolver(r domain.MoviegatStreamResolver) {
	s.resolver = r
}

type textlessPosterProvider interface {
	TextlessPosterURL(ctx context.Context, mediaType, id string) (string, error)
}

func (s *MoviegatService) TextlessPosterURL(ctx context.Context, mediaType, id string) (string, error) {
	if s == nil || s.catalog == nil {
		return "", nil
	}
	tp, ok := s.catalog.(textlessPosterProvider)
	if !ok {
		return "", nil
	}
	return tp.TextlessPosterURL(ctx, mediaType, id)
}

func isAiredContent(releaseDate string, year int, status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PLANNED", "IN_PRODUCTION", "POST_PRODUCTION", "RUMORED", "UPCOMING":
		return false
	}
	rd := strings.TrimSpace(releaseDate)
	if rd != "" {
		if t, err := time.Parse("2006-01-02", rd); err == nil {
			return !t.After(time.Now())
		}
	}
	if year > 0 {
		return year <= time.Now().Year()
	}
	return false
}

func validMoviegatRegion(r string) bool {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "", "id", "asia", "global", "kdrama":
		return true
	default:
		return false
	}
}

func validMoviegatMediaType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "movie", "tv":
		return true
	default:
		return false
	}
}

func validMoviegatSort(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "popularity", "trending", "recent", "score":
		return true
	default:
		return false
	}
}

var searchSpellingReplacements = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)\bhoror\b`), "horror"},
	{regexp.MustCompile(`(?i)\bkomedi\b`), "comedy"},
	{regexp.MustCompile(`(?i)\baksi\b`), "action"},
	{regexp.MustCompile(`(?i)\bromantis\b`), "romance"},
	{regexp.MustCompile(`(?i)\bfantasi\b`), "fantasy"},
	{regexp.MustCompile(`(?i)\banimasi\b`), "animation"},
}

var (
	prepWordRegex   = regexp.MustCompile(`(?i)\b(di|ke|dari|pada)\b`)
	multiSpaceRegex = regexp.MustCompile(`\s+`)
)

func stripPrepositions(kw string) string {
	cleaned := prepWordRegex.ReplaceAllString(kw, " ")
	cleaned = strings.TrimSpace(multiSpaceRegex.ReplaceAllString(cleaned, " "))
	return cleaned
}

func normalizedSearchKeyword(kw string) string {
	out := kw
	for _, pair := range searchSpellingReplacements {
		out = pair.re.ReplaceAllString(out, pair.repl)
	}
	return out
}

func (s *MoviegatService) List(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	if s.catalog == nil {
		return domain.Page[domain.Moviegat]{}, apperror.New(apperror.MetadataUnavailable, nil)
	}
	if !validPage(q.Page, q.Limit) ||
		len(q.Keyword) > 200 || strings.ContainsAny(q.Keyword, "\x00\r\n") ||
		!validMoviegatMediaType(q.MediaType) ||
		!validMoviegatRegion(q.Region) ||
		!validMoviegatSort(q.Sort) ||
		(q.Year != 0 && (q.Year < 1900 || q.Year > 2100)) {
		return domain.Page[domain.Moviegat]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	q.MediaType = strings.ToLower(strings.TrimSpace(q.MediaType))
	q.Region = strings.ToLower(strings.TrimSpace(q.Region))
	q.Sort = strings.ToLower(strings.TrimSpace(q.Sort))
	q.Country = strings.ToUpper(strings.TrimSpace(q.Country))

	k := fmt.Sprintf("micro_anime:v1:moviegat_list:%x", sha256.Sum256([]byte(fmt.Sprintf("%+v", q))))
	var out domain.Page[domain.Moviegat]
	found := s.cache != nil && s.cache.Get(ctx, k, &out)
	if !found {
		res, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (domain.Page[domain.Moviegat], error) {
			r, err := s.catalog.List(c, q)
			if err == nil && len(r.Items) == 0 && strings.TrimSpace(q.Keyword) != "" {
				// 1. Try stripping prepositions (e.g. "Petaka di Gunung Welirang" -> "Petaka Gunung Welirang")
				if stripped := stripPrepositions(q.Keyword); stripped != "" && stripped != q.Keyword {
					qPrep := q
					qPrep.Keyword = stripped
					if rPrep, errPrep := s.catalog.List(c, qPrep); errPrep == nil && len(rPrep.Items) > 0 {
						r = rPrep
					}
				}
				// 2. Try spelling normalization if still empty
				if len(r.Items) == 0 {
					if norm := normalizedSearchKeyword(q.Keyword); norm != q.Keyword {
						qNorm := q
						qNorm.Keyword = norm
						if rNorm, errNorm := s.catalog.List(c, qNorm); errNorm == nil && len(rNorm.Items) > 0 {
							r = rNorm
						}
					}
				}
			}
			if err == nil && s.cache != nil && (len(r.Items) > 0 || strings.TrimSpace(q.Keyword) == "") {
				s.cache.Set(c, k, r)
			}
			return r, err
		})
		if err != nil {
			return domain.Page[domain.Moviegat]{}, err
		}
		out = res
	}

	// Copy items slice and enrich live hasStream / streamStatus from DB & negative cache.
	if len(out.Items) > 0 {
		copied := make([]domain.Moviegat, len(out.Items))
		copy(copied, out.Items)
		var hasMap map[string]bool
		if s.streams != nil {
			ids := make([]string, 0, len(copied))
			for _, item := range copied {
				ids = append(ids, item.MovieID)
			}
			var err error
			if q.MediaType == "tv" {
				hasMap, err = s.streams.ListMoviegatSeriesStreamIDs(ctx, ids)
			} else {
				hasMap, err = s.streams.ListMoviegatStreamIDs(ctx, ids)
			}
			if err != nil {
				hasMap = nil
			}
		}
		for i := range copied {
			inDB := hasMap[copied[i].MovieID]
			unavailable := false
			if !inDB && q.MediaType != "tv" && copied[i].MediaType != "tv" {
				unavailable = s.isMovieUnavailable(ctx, copied[i].MovieID)
			}
			applyMoviegatStreamStatus(&copied[i], inDB, s.resolver != nil, unavailable)
		}
		out.Items = copied
	}
	return out, nil
}

func (s *MoviegatService) Detail(ctx context.Context, id string) (*domain.Moviegat, error) {
	return s.DetailWithType(ctx, id, "movie")
}

func (s *MoviegatService) DetailWithType(ctx context.Context, id, mediaType string) (*domain.Moviegat, error) {
	if s.catalog == nil {
		return nil, apperror.New(apperror.MetadataUnavailable, nil)
	}
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if mt == "" {
		mt = "movie"
	}
	if !validMoviegatMediaType(mt) {
		return nil, apperror.New(apperror.InvalidParameter, nil)
	}
	k := fmt.Sprintf("micro_anime:v1:moviegat_detail:%s:%s", mt, id)
	var cached domain.Moviegat
	var res *domain.Moviegat
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		cp := cached
		res = &cp
	} else {
		fetched, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.Moviegat, error) {
			var r *domain.Moviegat
			var err error
			if mt == "tv" {
				r, err = s.catalog.DetailTV(c, id)
			} else {
				r, err = s.catalog.Detail(c, id)
			}
			if err == nil && r != nil && s.cache != nil {
				s.cache.Set(c, k, *r)
			}
			return r, err
		})
		if err != nil {
			return nil, err
		}
		if fetched != nil {
			cp := *fetched
			res = &cp
		}
	}
	if res != nil {
		inDB := false
		if s.streams != nil {
			var has bool
			var err error
			if mt == "tv" {
				has, err = s.streams.HasMoviegatSeriesStream(ctx, id)
			} else {
				has, err = s.streams.HasMoviegatStream(ctx, id)
			}
			if err == nil && has {
				inDB = true
			}
		}
		unavailable := false
		if !inDB && mt != "tv" {
			unavailable = s.isMovieUnavailable(ctx, id)
		}
		applyMoviegatStreamStatus(res, inDB, s.resolver != nil, unavailable)
	}
	return res, nil
}

func (s *MoviegatService) Episodes(ctx context.Context, seriesID string, season int) ([]domain.MoviegatEpisode, error) {
	if s.catalog == nil {
		return nil, apperror.New(apperror.MetadataUnavailable, nil)
	}
	if !ValidID(seriesID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if season <= 0 {
		season = 1
	}
	if season > 1000 {
		return nil, apperror.New(apperror.InvalidParameter, nil)
	}
	k := fmt.Sprintf("micro_anime:v1:moviegat_tv_eps:%s:%d", seriesID, season)
	var eps []domain.MoviegatEpisode
	if s.cache == nil || !s.cache.Get(ctx, k, &eps) {
		fetched, err := doSingleflight(ctx, &s.group, k, func(c context.Context) ([]domain.MoviegatEpisode, error) {
			r, err := s.catalog.TVEpisodes(c, seriesID, season)
			if err == nil && s.cache != nil {
				s.cache.Set(c, k, r)
			}
			return r, err
		})
		if err != nil {
			return nil, err
		}
		eps = fetched
	}
	copied := make([]domain.MoviegatEpisode, len(eps))
	copy(copied, eps)
	if len(copied) > 0 {
		var hasMap map[int]bool
		if s.streams != nil {
			if m, err := s.streams.ListMoviegatSeriesStreamEpisodes(ctx, seriesID, season); err == nil {
				hasMap = m
			}
		}
		for i := range copied {
			inDB := hasMap[copied[i].Episode]
			unavailable := !inDB && s.isSeriesEpisodeUnavailable(ctx, seriesID, season, copied[i].Episode)
			applyMoviegatEpisodeStreamStatus(&copied[i], inDB, s.resolver != nil, unavailable)
		}
	}
	return copied, nil
}

func (s *MoviegatService) Genres(ctx context.Context) ([]string, error) {
	if s.catalog == nil {
		return nil, apperror.New(apperror.MetadataUnavailable, nil)
	}
	const k = "micro_anime:v1:moviegat_genres"
	var out []string
	if s.cache != nil && s.cache.Get(ctx, k, &out) && len(out) > 0 {
		return out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) ([]string, error) {
		res, err := s.catalog.Genres(c)
		if err == nil && len(res) > 0 && s.cache != nil {
			s.cache.Set(c, k, res)
		}
		return res, err
	})
}

var moviegatQualityRank = map[string]int{
	"2160p": 100,
	"1440p": 90,
	"1080p": 80,
	"800p":  70,
	"720p":  60,
	"540p":  50,
	"480p":  40,
	"360p":  30,
	"240p":  20,
	"144p":  10,
}

func sortedQualities(rec *domain.MoviegatStreamRecord) []string {
	if rec == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for q, src := range rec.QualityStreams {
		if strings.TrimSpace(src.URL) == "" {
			continue
		}
		q = strings.ToLower(strings.TrimSpace(q))
		if q != "" && !seen[q] {
			seen[q] = true
			out = append(out, q)
		}
	}
	if len(out) == 0 && strings.TrimSpace(rec.StreamURL) != "" {
		q := strings.ToLower(strings.TrimSpace(rec.Quality))
		if q == "" {
			q = "1080p"
		}
		out = append(out, q)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := moviegatQualityRank[out[i]], moviegatQualityRank[out[j]]
		if ri != rj {
			return ri > rj
		}
		return out[i] > out[j]
	})
	return out
}

func recordNeedsHDUpgrade(rec *domain.MoviegatStreamRecord) bool {
	if rec == nil {
		return false
	}
	qs := sortedQualities(rec)
	if len(qs) == 0 {
		return false
	}
	return moviegatQualityRank[qs[0]] < moviegatQualityRank["720p"]
}

func (s *MoviegatService) shouldTrySDUpgrade(key string) bool {
	if s.resolver == nil || s.catalog == nil {
		return false
	}
	now := time.Now()
	s.sdUpgradeMu.Lock()
	defer s.sdUpgradeMu.Unlock()
	if s.sdUpgradeChecked == nil {
		s.sdUpgradeChecked = make(map[string]time.Time)
	}
	if exp, ok := s.sdUpgradeChecked[key]; ok && now.Before(exp) {
		return false
	}
	if len(s.sdUpgradeChecked) > 2000 {
		for k, exp := range s.sdUpgradeChecked {
			if now.After(exp) {
				delete(s.sdUpgradeChecked, k)
			}
		}
	}
	s.sdUpgradeChecked[key] = now.Add(30 * time.Minute)
	return true
}

func mergeMoviegatRecords(existing, upgraded *domain.MoviegatStreamRecord) *domain.MoviegatStreamRecord {
	if upgraded == nil {
		return existing
	}
	if existing == nil {
		return upgraded
	}
	mergedQ := make(map[string]domain.MoviegatQualitySource, len(existing.QualityStreams)+len(upgraded.QualityStreams))
	for k, v := range existing.QualityStreams {
		if strings.TrimSpace(v.URL) != "" {
			mergedQ[k] = v
		}
	}
	for k, v := range upgraded.QualityStreams {
		if strings.TrimSpace(v.URL) != "" {
			mergedQ[k] = v
		}
	}
	seenSub := make(map[string]bool)
	var mergedSubs []domain.Subtitle
	for _, sub := range append(append([]domain.Subtitle{}, upgraded.Subtitles...), existing.Subtitles...) {
		if u := strings.TrimSpace(sub.URL); u != "" && !seenSub[u] {
			seenSub[u] = true
			mergedSubs = append(mergedSubs, sub)
		}
	}
	out := *upgraded
	out.QualityStreams = mergedQ
	out.Subtitles = mergedSubs
	if out.MovieID == "" {
		out.MovieID = existing.MovieID
	}
	return &out
}

func (s *MoviegatService) getOrResolveMovieRecord(ctx context.Context, movieID string) (*domain.MoviegatStreamRecord, error) {
	var existingSD *domain.MoviegatStreamRecord
	if s.streams != nil {
		rec, err := s.streams.GetMoviegatStream(ctx, movieID)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			if s.hdQueue != nil {
				if needsMovieHDRefresh(rec) {
					s.hdQueue.enqueue(movieID)
				}
				return rec, nil
			}
			if !recordNeedsHDUpgrade(rec) || !s.shouldTrySDUpgrade("movie:"+movieID) {
				return rec, nil
			}
			existingSD = rec
		}
	}
	if s.resolver == nil || s.catalog == nil {
		return existingSD, nil
	}
	k := "moviegat:resolve:movie:" + movieID
	rec, err := doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.MoviegatStreamRecord, error) {
		if existingSD == nil && s.streams != nil {
			if rec, _ := s.streams.GetMoviegatStream(c, movieID); rec != nil && !recordNeedsHDUpgrade(rec) {
				return rec, nil
			}
		}
		detail, err := s.DetailWithType(c, movieID, "movie")
		if err != nil || detail == nil {
			if existingSD != nil {
				return existingSD, nil
			}
			return nil, apperror.New(apperror.DataNotFound, err)
		}
		rec, err := s.resolver.ResolveMovieStream(c, detail)
		if err != nil || rec == nil {
			if existingSD != nil {
				return existingSD, nil
			}
			if c.Err() == nil && (err == nil || apperror.Map(err).Code == apperror.DataNotFound) {
				s.markUnavailable(c, movieNegKey(movieID))
			}
			return nil, err
		}
		s.clearUnavailable(c, movieNegKey(movieID))
		if existingSD != nil {
			rec = mergeMoviegatRecords(existingSD, rec)
		}
		if s.streams != nil {
			s.streamSaveMu.Lock()
			defer s.streamSaveMu.Unlock()
			if current, _ := s.streams.GetMoviegatStream(c, movieID); current != nil && !recordNeedsHDUpgrade(current) && recordNeedsHDUpgrade(rec) {
				return current, nil
			}
			_ = s.streams.SaveMoviegatStream(c, rec)
		}
		return rec, nil
	})
	if s.hdQueue != nil && ctx.Err() == nil && needsMovieHDRefresh(rec) {
		s.hdQueue.enqueue(movieID)
	}
	return rec, err
}

func (s *MoviegatService) Stream(ctx context.Context, movieID, quality string) (*domain.Stream, error) {
	if !ValidID(movieID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	rec, err := s.getOrResolveMovieRecord(ctx, movieID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	return s.sealStreamFromRecord(rec, quality)
}

func (s *MoviegatService) Qualities(ctx context.Context, movieID string) ([]string, error) {
	if !ValidID(movieID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	rec, err := s.getOrResolveMovieRecord(ctx, movieID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	qs := sortedQualities(rec)
	if len(qs) == 0 {
		return nil, apperror.New(apperror.QualityUnavailable, nil)
	}
	return qs, nil
}

func isIndonesianLang(lang string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return l == "id" || l == "ind" || strings.HasPrefix(l, "indonesia")
}

func isEnglishLang(lang string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return l == "en" || l == "eng" || strings.HasPrefix(l, "english")
}

func capSubtitleFallbacks(alts []streamtoken.Alt, max int) []streamtoken.Alt {
	if len(alts) <= max {
		return alts
	}
	return alts[:max]
}

func (s *MoviegatService) buildDualSubtitles(
	ctx context.Context,
	cacheID string,
	cacheEp int,
	idCandidates, enCandidates, otherCandidates []streamtoken.Alt,
) ([]domain.Subtitle, error) {
	exp := time.Now().UTC().Add(streamtoken.DefaultSubtitleTTL).Unix()

	hasCachedID := false
	hasCachedEN := false
	if s.subStore != nil {
		if vtt, ok, _ := s.subStore.GetSubtitleContent(ctx, cacheID, cacheEp, "id"); ok && subtitle.MatchesVTTLanguage(vtt, "id") {
			hasCachedID = true
		}
		if vtt, ok, _ := s.subStore.GetSubtitleContent(ctx, cacheID, cacheEp, "en"); ok && subtitle.MatchesVTTLanguage(vtt, "en") {
			hasCachedEN = true
		}
	}

	var idPayload, enPayload *streamtoken.Payload

	// 1. Build Indonesian ("id") track: DB cache -> native id -> translate from en -> translate from other -> translate from DB en.
	switch {
	case hasCachedID:
		idPayload = &streamtoken.Payload{
			URL: "cache://db", Lang: "id", Source: "id", AnimeID: cacheID, Episode: cacheEp, Exp: exp,
		}
	case len(idCandidates) > 0:
		fb := append([]streamtoken.Alt{}, idCandidates[1:]...)
		fb = append(fb, enCandidates...)
		fb = append(fb, otherCandidates...)
		idPayload = &streamtoken.Payload{
			URL: idCandidates[0].URL, Referer: idCandidates[0].Referer,
			Lang: "id", Source: "id", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(fb, 4), Exp: exp,
		}
	case len(enCandidates) > 0:
		fb := append([]streamtoken.Alt{}, enCandidates[1:]...)
		fb = append(fb, otherCandidates...)
		idPayload = &streamtoken.Payload{
			URL: enCandidates[0].URL, Referer: enCandidates[0].Referer,
			Lang: "id", Source: "en", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(fb, 4), Exp: exp,
		}
	case len(otherCandidates) > 0:
		idPayload = &streamtoken.Payload{
			URL: otherCandidates[0].URL, Referer: otherCandidates[0].Referer,
			Lang: "id", Source: "auto", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(otherCandidates[1:], 4), Exp: exp,
		}
	case hasCachedEN:
		idPayload = &streamtoken.Payload{
			URL: "cache://db", Lang: "id", Source: "en", AnimeID: cacheID, Episode: cacheEp, Exp: exp,
		}
	}

	// 2. Build English ("en") track: DB cache -> native en -> translate from id -> translate from other -> translate from DB id.
	switch {
	case hasCachedEN:
		enPayload = &streamtoken.Payload{
			URL: "cache://db", Lang: "en", Source: "en", AnimeID: cacheID, Episode: cacheEp, Exp: exp,
		}
	case len(enCandidates) > 0:
		fb := append([]streamtoken.Alt{}, enCandidates[1:]...)
		fb = append(fb, idCandidates...)
		fb = append(fb, otherCandidates...)
		enPayload = &streamtoken.Payload{
			URL: enCandidates[0].URL, Referer: enCandidates[0].Referer,
			Lang: "en", Source: "en", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(fb, 4), Exp: exp,
		}
	case len(idCandidates) > 0:
		fb := append([]streamtoken.Alt{}, idCandidates[1:]...)
		fb = append(fb, otherCandidates...)
		enPayload = &streamtoken.Payload{
			URL: idCandidates[0].URL, Referer: idCandidates[0].Referer,
			Lang: "en", Source: "id", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(fb, 4), Exp: exp,
		}
	case len(otherCandidates) > 0:
		enPayload = &streamtoken.Payload{
			URL: otherCandidates[0].URL, Referer: otherCandidates[0].Referer,
			Lang: "en", Source: "auto", AnimeID: cacheID, Episode: cacheEp, Fallback: capSubtitleFallbacks(otherCandidates[1:], 4), Exp: exp,
		}
	case hasCachedID:
		enPayload = &streamtoken.Payload{
			URL: "cache://db", Lang: "en", Source: "id", AnimeID: cacheID, Episode: cacheEp, Exp: exp,
		}
	}

	if idPayload == nil && enPayload == nil {
		return nil, apperror.New(apperror.SubtitleUnavailable, nil)
	}

	out := make([]domain.Subtitle, 0, 2)
	if idPayload != nil {
		tok, err := s.sealer.Seal(*idPayload)
		if err != nil {
			return nil, apperror.New(apperror.InternalError, err)
		}
		out = append(out, domain.Subtitle{
			Language: "Indonesian",
			URL:      s.baseURL + "/stream/subtitle?t=" + tok,
		})
	}
	if enPayload != nil {
		tok, err := s.sealer.Seal(*enPayload)
		if err != nil {
			return nil, apperror.New(apperror.InternalError, err)
		}
		out = append(out, domain.Subtitle{
			Language: "English",
			URL:      s.baseURL + "/stream/subtitle?t=" + tok,
		})
	}
	return out, nil
}

// Subtitles returns both Indonesian ("id") and English ("en") subtitle tracks, backed by
// permanent PostgreSQL cache ("mg:<tmdbId>", episode 1) -> stream record captions (source F/source C/source A)
// -> OpenSubtitles v3 & REST -> auto-translation from any available language.
func (s *MoviegatService) Subtitles(ctx context.Context, movieID string) ([]domain.Subtitle, error) {
	if !ValidID(movieID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	cacheID := "mg:" + movieID

	// Fast path: if BOTH Indonesian and English VTTs are already stored in PostgreSQL, serve immediately.
	if s.subStore != nil {
		idVTT, okID, _ := s.subStore.GetSubtitleContent(ctx, cacheID, 1, "id")
		enVTT, okEN, _ := s.subStore.GetSubtitleContent(ctx, cacheID, 1, "en")
		if okID && okEN && subtitle.MatchesVTTLanguage(idVTT, "id") && subtitle.MatchesVTTLanguage(enVTT, "en") {
			return s.buildDualSubtitles(ctx, cacheID, 1, nil, nil, nil)
		}
	}

	var idCandidates, enCandidates, otherCandidates []streamtoken.Alt
	seen := make(map[string]bool)
	addCandidate := func(sub domain.Subtitle) {
		u := strings.TrimSpace(sub.URL)
		if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
			return
		}
		seen[u] = true
		if isIndonesianLang(sub.Language) {
			idCandidates = append(idCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "id"})
		} else if isEnglishLang(sub.Language) {
			enCandidates = append(enCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "en"})
		} else {
			otherCandidates = append(otherCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "auto"})
		}
	}

	// Custom/provider subtitles saved alongside the stream record take priority.
	if rec, err := s.getOrResolveMovieRecord(ctx, movieID); err == nil && rec != nil {
		for _, sub := range rec.Subtitles {
			addCandidate(sub)
		}
	}

	// External OpenSubtitles v3 + REST lookup via TMDB -> IMDb ID (or title fallback) whenever id or en is missing.
	if (len(idCandidates) == 0 || len(enCandidates) == 0) && s.extSub != nil && s.catalog != nil {
		if detail, err := s.Detail(ctx, movieID); err == nil && detail != nil {
			if detail.IMDBID != "" {
				for _, sub := range s.extSub.LookupMovieByIMDB(ctx, detail.IMDBID) {
					addCandidate(sub)
				}
			}
			if len(idCandidates) == 0 && len(enCandidates) == 0 && len(otherCandidates) == 0 {
				if qFinder, ok := s.extSub.(moviegatQuerySubtitleFinder); ok {
					queries := []string{detail.Title, detail.OriginalTitle}
					queries = append(queries, detail.AlternativeTitles...)
					for _, q := range queries {
						if strings.TrimSpace(q) == "" {
							continue
						}
						if qSubs := qFinder.LookupMovieByQuery(ctx, q); len(qSubs) > 0 {
							for _, sub := range qSubs {
								addCandidate(sub)
							}
							break
						}
					}
				}
			}
		}
	}

	return s.buildDualSubtitles(ctx, cacheID, 1, idCandidates, enCandidates, otherCandidates)
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (s *MoviegatService) SaveStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if s.streams == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	if rec == nil || !ValidID(rec.MovieID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if !validHTTPURL(rec.StreamURL) {
		return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid streamUrl"))
	}
	if rec.Referer != "" && !validHTTPURL(rec.Referer) {
		return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid referer"))
	}
	if rec.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, rec.ExpiresAt); err != nil {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid expiresAt"))
		}
	}
	normalizedQ := make(map[string]domain.MoviegatQualitySource, len(rec.QualityStreams))
	for k, v := range rec.QualityStreams {
		qk := strings.ToLower(strings.TrimSpace(k))
		if qk == "" || !validHTTPURL(v.URL) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality source %q", k))
		}
		if v.Referer != "" && !validHTTPURL(v.Referer) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality referer %q", k))
		}
		if v.Audio != "" && !validHTTPURL(v.Audio) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality audio %q", k))
		}
		normalizedQ[qk] = domain.MoviegatQualitySource{
			URL:     strings.TrimSpace(v.URL),
			Referer: strings.TrimSpace(v.Referer),
			Audio:   strings.TrimSpace(v.Audio),
		}
	}
	cleanSubs := make([]domain.Subtitle, 0, len(rec.Subtitles))
	for _, sub := range rec.Subtitles {
		if !validHTTPURL(sub.URL) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid subtitle url"))
		}
		lang := strings.TrimSpace(sub.Language)
		if lang == "" {
			lang = "Indonesian"
		}
		cleanSubs = append(cleanSubs, domain.Subtitle{
			Language: lang,
			URL:      strings.TrimSpace(sub.URL),
			Referer:  strings.TrimSpace(sub.Referer),
		})
	}
	q := strings.ToLower(strings.TrimSpace(rec.Quality))
	if q == "" {
		q = "1080p"
	}
	if len(normalizedQ) == 0 {
		normalizedQ[q] = domain.MoviegatQualitySource{
			URL:     strings.TrimSpace(rec.StreamURL),
			Referer: strings.TrimSpace(rec.Referer),
		}
	}
	err := s.streams.SaveMoviegatStream(ctx, &domain.MoviegatStreamRecord{
		MovieID:        strings.TrimSpace(rec.MovieID),
		StreamURL:      strings.TrimSpace(rec.StreamURL),
		Quality:        q,
		QualityStreams: normalizedQ,
		Subtitles:      cleanSubs,
		Referer:        strings.TrimSpace(rec.Referer),
		ExpiresAt:      strings.TrimSpace(rec.ExpiresAt),
	})
	if err == nil {
		s.clearUnavailable(ctx, movieNegKey(rec.MovieID))
		if clearer, ok := s.resolver.(moviegatNegativeCacheClearer); ok {
			clearer.ClearMovieNegativeCache(rec.MovieID)
		}
	}
	return err
}

func (s *MoviegatService) sealStreamFromRecord(rec *domain.MoviegatStreamRecord, quality string) (*domain.Stream, error) {
	reqQ := strings.ToLower(strings.TrimSpace(quality))
	chosenURL := strings.TrimSpace(rec.StreamURL)
	chosenRef := strings.TrimSpace(rec.Referer)
	chosenAudio := ""
	chosenQuality := strings.ToLower(strings.TrimSpace(rec.Quality))
	if chosenQuality == "" {
		chosenQuality = "1080p"
	}
	if len(rec.QualityStreams) > 0 {
		if reqQ != "" && reqQ != "auto" {
			if src, ok := rec.QualityStreams[reqQ]; ok && strings.TrimSpace(src.URL) != "" {
				chosenURL = strings.TrimSpace(src.URL)
				if strings.TrimSpace(src.Referer) != "" {
					chosenRef = strings.TrimSpace(src.Referer)
				}
				chosenAudio = strings.TrimSpace(src.Audio)
				chosenQuality = reqQ
			}
		} else {
			qs := sortedQualities(rec)
			if len(qs) > 0 {
				best := qs[0]
				if src, ok := rec.QualityStreams[best]; ok && strings.TrimSpace(src.URL) != "" {
					chosenURL = strings.TrimSpace(src.URL)
					if strings.TrimSpace(src.Referer) != "" {
						chosenRef = strings.TrimSpace(src.Referer)
					}
					chosenAudio = strings.TrimSpace(src.Audio)
					chosenQuality = best
				}
			}
		}
	}
	if chosenURL == "" {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	source := ""
	if selected := rec.QualityStreams[chosenQuality]; selected.HLS {
		source = "hls"
		if chosenURL == rec.StreamURL {
			chosenURL = selected.URL
			chosenRef = selected.Referer
			chosenAudio = selected.Audio
		}
	}
	expTime := time.Now().UTC().Add(streamtoken.DefaultStreamTTL)
	if rec.ExpiresAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, rec.ExpiresAt); parseErr == nil && parsed.Before(expTime) {
			expTime = parsed.UTC()
		}
	}
	tok, err := s.sealer.Seal(streamtoken.Payload{
		URL:     chosenURL,
		Referer: chosenRef,
		Audio:   chosenAudio,
		Source:  source,
		Exp:     expTime.Unix(),
	})
	if err != nil {
		return nil, apperror.New(apperror.InternalError, err)
	}
	proxyPath := "/stream/proxy"
	format := "hls"
	lowerURL := strings.ToLower(chosenURL)
	if source == "hls" {
		proxyPath = "/stream/proxy/playlist.m3u8"
	} else if strings.Contains(lowerURL, ".mp4") {
		format = "mp4"
		proxyPath = "/stream/proxy/video.mp4"
	} else if strings.Contains(lowerURL, ".m3u8") {
		format = "hls"
		proxyPath = "/stream/proxy/playlist.m3u8"
	}

	return &domain.Stream{
		URL:       s.baseURL + proxyPath + "?t=" + tok,
		Quality:   chosenQuality,
		Format:    format,
		ExpiresAt: expTime.Format(time.RFC3339),
	}, nil
}

func (s *MoviegatService) getOrResolveSeriesRecord(ctx context.Context, seriesID string, season, episode int) (*domain.MoviegatStreamRecord, error) {
	var existingSD *domain.MoviegatStreamRecord
	if s.streams != nil {
		rec, err := s.streams.GetMoviegatSeriesStream(ctx, seriesID, season, episode)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			upKey := fmt.Sprintf("series:%s:%d:%d", seriesID, season, episode)
			if !recordNeedsHDUpgrade(rec) || !s.shouldTrySDUpgrade(upKey) {
				return rec, nil
			}
			existingSD = rec
		}
	}
	if s.resolver == nil || s.catalog == nil {
		return existingSD, nil
	}
	k := fmt.Sprintf("moviegat:resolve:series:%s:%d:%d", seriesID, season, episode)
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.MoviegatStreamRecord, error) {
		if existingSD == nil && s.streams != nil {
			if rec, _ := s.streams.GetMoviegatSeriesStream(c, seriesID, season, episode); rec != nil && !recordNeedsHDUpgrade(rec) {
				return rec, nil
			}
		}
		detail, err := s.DetailWithType(c, seriesID, "tv")
		if err != nil || detail == nil {
			detail, err = s.DetailWithType(c, seriesID, "movie")
			if err != nil || detail == nil {
				if existingSD != nil {
					return existingSD, nil
				}
				return nil, apperror.New(apperror.DataNotFound, err)
			}
		}
		rec, err := s.resolver.ResolveSeriesStream(c, detail, season, episode)
		if err != nil || rec == nil {
			if existingSD != nil {
				return existingSD, nil
			}
			if c.Err() == nil && (err == nil || apperror.Map(err).Code == apperror.DataNotFound) {
				s.markUnavailable(c, seriesEpNegKey(seriesID, season, episode))
			}
			return nil, err
		}
		s.clearUnavailable(c, seriesEpNegKey(seriesID, season, episode))
		if existingSD != nil {
			rec = mergeMoviegatRecords(existingSD, rec)
		}
		if s.streams != nil {
			_ = s.streams.SaveMoviegatSeriesStream(c, rec)
		}
		return rec, nil
	})
}

func (s *MoviegatService) SeriesStream(ctx context.Context, seriesID string, season, episode int, quality string) (*domain.Stream, error) {
	if !ValidID(seriesID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if season <= 0 {
		season = 1
	}
	if episode <= 0 {
		episode = 1
	}
	rec, err := s.getOrResolveSeriesRecord(ctx, seriesID, season, episode)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	return s.sealStreamFromRecord(rec, quality)
}

func (s *MoviegatService) SeriesQualities(ctx context.Context, seriesID string, season, episode int) ([]string, error) {
	if !ValidID(seriesID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if season <= 0 {
		season = 1
	}
	if episode <= 0 {
		episode = 1
	}
	rec, err := s.getOrResolveSeriesRecord(ctx, seriesID, season, episode)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	qs := sortedQualities(rec)
	if len(qs) == 0 {
		return nil, apperror.New(apperror.QualityUnavailable, nil)
	}
	return qs, nil
}

func (s *MoviegatService) SeriesSubtitles(ctx context.Context, seriesID string, season, episode int) ([]domain.Subtitle, error) {
	if !ValidID(seriesID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if season <= 0 {
		season = 1
	}
	if episode <= 0 {
		episode = 1
	}
	cacheID := "mt:" + seriesID
	cacheEp := season*1000 + episode

	if s.subStore != nil {
		_, okID, _ := s.subStore.GetSubtitleContent(ctx, cacheID, cacheEp, "id")
		_, okEN, _ := s.subStore.GetSubtitleContent(ctx, cacheID, cacheEp, "en")
		if okID && okEN {
			return s.buildDualSubtitles(ctx, cacheID, cacheEp, nil, nil, nil)
		}
	}

	var idCandidates, enCandidates, otherCandidates []streamtoken.Alt
	seen := make(map[string]bool)
	addCandidate := func(sub domain.Subtitle) {
		u := strings.TrimSpace(sub.URL)
		if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
			return
		}
		seen[u] = true
		if isIndonesianLang(sub.Language) {
			idCandidates = append(idCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "id"})
		} else if isEnglishLang(sub.Language) {
			enCandidates = append(enCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "en"})
		} else {
			otherCandidates = append(otherCandidates, streamtoken.Alt{URL: u, Referer: strings.TrimSpace(sub.Referer), Source: "auto"})
		}
	}

	if rec, err := s.getOrResolveSeriesRecord(ctx, seriesID, season, episode); err == nil && rec != nil {
		for _, sub := range rec.Subtitles {
			addCandidate(sub)
		}
	}

	if (len(idCandidates) == 0 || len(enCandidates) == 0) && s.extSub != nil && s.catalog != nil {
		if detail, err := s.DetailWithType(ctx, seriesID, "tv"); err == nil && detail != nil && detail.IMDBID != "" {
			for _, sub := range s.extSub.LookupSeriesByIMDB(ctx, detail.IMDBID, season, episode) {
				addCandidate(sub)
			}
		}
	}

	return s.buildDualSubtitles(ctx, cacheID, cacheEp, idCandidates, enCandidates, otherCandidates)
}

func (s *MoviegatService) SaveSeriesStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if s.streams == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	if rec == nil || !ValidID(rec.MovieID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if !validHTTPURL(rec.StreamURL) {
		return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid streamUrl"))
	}
	if rec.Referer != "" && !validHTTPURL(rec.Referer) {
		return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid referer"))
	}
	if rec.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, rec.ExpiresAt); err != nil {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid expiresAt"))
		}
	}
	season := rec.Season
	if season <= 0 {
		season = 1
	}
	episode := rec.Episode
	if episode <= 0 {
		episode = 1
	}
	normalizedQ := make(map[string]domain.MoviegatQualitySource, len(rec.QualityStreams))
	for k, v := range rec.QualityStreams {
		qk := strings.ToLower(strings.TrimSpace(k))
		if qk == "" || !validHTTPURL(v.URL) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality source %q", k))
		}
		if v.Referer != "" && !validHTTPURL(v.Referer) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality referer %q", k))
		}
		if v.Audio != "" && !validHTTPURL(v.Audio) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid quality audio %q", k))
		}
		normalizedQ[qk] = domain.MoviegatQualitySource{
			URL:     strings.TrimSpace(v.URL),
			Referer: strings.TrimSpace(v.Referer),
			Audio:   strings.TrimSpace(v.Audio),
		}
	}
	cleanSubs := make([]domain.Subtitle, 0, len(rec.Subtitles))
	for _, sub := range rec.Subtitles {
		if !validHTTPURL(sub.URL) {
			return apperror.New(apperror.InvalidParameter, fmt.Errorf("invalid subtitle url"))
		}
		lang := strings.TrimSpace(sub.Language)
		if lang == "" {
			lang = "Indonesian"
		}
		cleanSubs = append(cleanSubs, domain.Subtitle{
			Language: lang,
			URL:      strings.TrimSpace(sub.URL),
			Referer:  strings.TrimSpace(sub.Referer),
		})
	}
	q := strings.ToLower(strings.TrimSpace(rec.Quality))
	if q == "" {
		q = "1080p"
	}
	if len(normalizedQ) == 0 {
		normalizedQ[q] = domain.MoviegatQualitySource{
			URL:     strings.TrimSpace(rec.StreamURL),
			Referer: strings.TrimSpace(rec.Referer),
		}
	}
	err := s.streams.SaveMoviegatSeriesStream(ctx, &domain.MoviegatStreamRecord{
		MovieID:        strings.TrimSpace(rec.MovieID),
		Season:         season,
		Episode:        episode,
		StreamURL:      strings.TrimSpace(rec.StreamURL),
		Quality:        q,
		QualityStreams: normalizedQ,
		Subtitles:      cleanSubs,
		Referer:        strings.TrimSpace(rec.Referer),
		ExpiresAt:      strings.TrimSpace(rec.ExpiresAt),
	})
	if err == nil {
		s.clearUnavailable(ctx, seriesEpNegKey(rec.MovieID, season, episode))
		if clearer, ok := s.resolver.(moviegatNegativeCacheClearer); ok {
			clearer.ClearSeriesEpisodeNegativeCache(rec.MovieID, season, episode)
		}
	}
	return err
}
