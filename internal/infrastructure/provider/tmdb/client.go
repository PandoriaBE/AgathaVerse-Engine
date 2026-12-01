package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/netutil"
)

const (
	defaultBaseURL    = "https://api.themoviedb.org/3"
	imagePosterPrefix = "https://image.tmdb.org/t/p/w500"
	imageBannerPrefix = "https://image.tmdb.org/t/p/w1280"
	asiaCountries     = "ID|KR|JP|CN|HK|TW|TH|PH|VN|MY|SG|IN"
	genreRefreshTTL   = 24 * time.Hour
)

// Static bilingual fallback mapping so genre filters work in both English and Indonesian
// even before /genre/movie/list is fetched.
var defaultGenreIDByName = map[string]int{
	"action":          28,
	"aksi":            28,
	"adventure":       12,
	"petualangan":     12,
	"animation":       16,
	"animasi":         16,
	"comedy":          35,
	"komedi":          35,
	"crime":           80,
	"kejahatan":       80,
	"documentary":     99,
	"dokumenter":      99,
	"drama":           18,
	"family":          10751,
	"keluarga":        10751,
	"fantasy":         14,
	"fantasi":         14,
	"history":         36,
	"sejarah":         36,
	"horror":          27,
	"horor":           27,
	"music":           10402,
	"musik":           10402,
	"mystery":         9648,
	"misteri":         9648,
	"romance":         10749,
	"romansa":         10749,
	"percintaan":      10749,
	"science fiction": 878,
	"sci-fi":          878,
	"cerita fiksi":    878,
	"tv movie":        10770,
	"film tv":         10770,
	"thriller":        53,
	"cerita seru":     53,
	"war":             10752,
	"perang":          10752,
	"western":         37,
	"barat":           37,
}

var defaultGenreNameByID = map[int]string{
	28:    "Aksi",
	12:    "Petualangan",
	16:    "Animasi",
	35:    "Komedi",
	80:    "Kejahatan",
	99:    "Dokumenter",
	18:    "Drama",
	10751: "Keluarga",
	14:    "Fantasi",
	36:    "Sejarah",
	27:    "Horor",
	10402: "Musik",
	9648:  "Misteri",
	10749: "Percintaan",
	878:   "Cerita Fiksi",
	10770: "Film TV",
	53:    "Cerita Seru",
	10752: "Perang",
	37:    "Barat",
}

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client

	mu            sync.RWMutex
	genreByID     map[int]string
	genreIDByName map[string]int
	genresLoaded  time.Time
	genreGroup    singleflight.Group
}

func New(baseURL, apiKey string, timeout time.Duration) *Client {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{
		baseURL: base,
		apiKey:  strings.TrimSpace(apiKey),
		http:    netutil.NewHTTPClient(timeout, false),
	}
}

// SetHTTPClient allows tests to inject a custom HTTP client (e.g. httptest server).
func (c *Client) SetHTTPClient(hc *http.Client) {
	if hc != nil {
		c.http = hc
	}
}

func (c *Client) getJSON(ctx context.Context, path string, params url.Values, out any) error {
	if c.apiKey == "" {
		return apperror.New(apperror.MetadataUnavailable, fmt.Errorf("tmdb api key not configured"))
	}
	if params == nil {
		params = url.Values{}
	}
	params.Set("api_key", c.apiKey)
	endpoint := c.baseURL + path + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return apperror.New(apperror.MetadataUnavailable, fmt.Errorf("tmdb request build failed (%s)", path))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Pandoria/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		// Never wrap *url.Error directly because it embeds the full URL including api_key.
		if ctx.Err() != nil {
			return apperror.New(apperror.MetadataTimeout, fmt.Errorf("tmdb timeout (%s)", path))
		}
		return apperror.New(apperror.MetadataUnavailable, fmt.Errorf("tmdb transport failure (%s)", path))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return apperror.New(apperror.MetadataUnavailable, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.Unmarshal(body, out); err != nil {
			return apperror.New(apperror.MetadataInvalidResponse, err)
		}
		return nil
	case http.StatusNotFound:
		return apperror.New(apperror.DataNotFound, fmt.Errorf("tmdb 404"))
	case http.StatusTooManyRequests:
		return apperror.New(apperror.RateLimited, fmt.Errorf("tmdb 429"))
	default:
		return apperror.New(apperror.MetadataUnavailable, fmt.Errorf("tmdb status %d", resp.StatusCode))
	}
}

type tmdbGenreListResp struct {
	Genres []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"genres"`
}

func (c *Client) ensureGenres(ctx context.Context) (map[int]string, map[string]int) {
	c.mu.RLock()
	if len(c.genreByID) > 0 && time.Since(c.genresLoaded) < genreRefreshTTL {
		byID := c.genreByID
		byName := c.genreIDByName
		c.mu.RUnlock()
		return byID, byName
	}
	c.mu.RUnlock()

	_, _, _ = c.genreGroup.Do("genres", func() (any, error) {
		var resp tmdbGenreListResp
		params := url.Values{"language": {"id-ID"}}
		if err := c.getJSON(ctx, "/genre/movie/list", params, &resp); err != nil || len(resp.Genres) == 0 {
			return nil, err
		}
		byID := make(map[int]string, len(resp.Genres))
		byName := make(map[string]int, len(defaultGenreIDByName)+len(resp.Genres))
		for k, v := range defaultGenreIDByName {
			byName[k] = v
		}
		for _, g := range resp.Genres {
			byID[g.ID] = g.Name
			byName[strings.ToLower(strings.TrimSpace(g.Name))] = g.ID
		}
		c.mu.Lock()
		c.genreByID = byID
		c.genreIDByName = byName
		c.genresLoaded = time.Now()
		c.mu.Unlock()
		return nil, nil
	})

	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.genreByID) > 0 {
		return c.genreByID, c.genreIDByName
	}
	return defaultGenreNameByID, defaultGenreIDByName
}

func isValidStudioName(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	return s != "" && s != "about:blank" && s != "n/a" && s != "null" && s != "undefined"
}

func (c *Client) Genres(ctx context.Context) ([]string, error) {
	byID, _ := c.ensureGenres(ctx)
	out := make([]string, 0, len(byID))
	seen := make(map[string]bool, len(byID))
	for _, name := range byID {
		clean := strings.TrimSpace(name)
		key := strings.ToLower(clean)
		if clean != "" && !seen[key] {
			seen[key] = true
			out = append(out, clean)
		}
	}
	sort.Strings(out)
	return out, nil
}

type tmdbMovieSummary struct {
	ID               int     `json:"id"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	OriginalLanguage string  `json:"original_language"`
	Overview         string  `json:"overview"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	ReleaseDate      string  `json:"release_date"`
	VoteAverage      float64 `json:"vote_average"`
	Popularity       float64 `json:"popularity"`
	Adult            bool    `json:"adult"`
	GenreIDs         []int   `json:"genre_ids"`
}

type tmdbListResp struct {
	Page         int                `json:"page"`
	TotalPages   int                `json:"total_pages"`
	TotalResults int                `json:"total_results"`
	Results      []tmdbMovieSummary `json:"results"`
}

func fullImageURL(prefix, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return prefix + path
}

func parseYear(releaseDate string) int {
	if len(releaseDate) >= 4 {
		if y, err := strconv.Atoi(releaseDate[:4]); err == nil && y > 1800 {
			return y
		}
	}
	return 0
}

func mapSummary(m tmdbMovieSummary, genreByID map[int]string, defaultCountry string) domain.Moviegat {
	genres := make([]string, 0, len(m.GenreIDs))
	for _, gid := range m.GenreIDs {
		if name, ok := genreByID[gid]; ok && name != "" {
			genres = append(genres, name)
		}
	}
	alt := []string{}
	if m.OriginalTitle != "" && !strings.EqualFold(m.OriginalTitle, m.Title) {
		alt = append(alt, m.OriginalTitle)
	}
	title := strings.TrimSpace(m.Title)
	if title == "" {
		title = strings.TrimSpace(m.OriginalTitle)
	}
	return domain.Moviegat{
		MovieID:           strconv.Itoa(m.ID),
		MediaType:         "movie",
		Title:             title,
		OriginalTitle:     strings.TrimSpace(m.OriginalTitle),
		AlternativeTitles: alt,
		Description:       strings.TrimSpace(m.Overview),
		CoverImage:        fullImageURL(imagePosterPrefix, m.PosterPath),
		Banner:            fullImageURL(imageBannerPrefix, m.BackdropPath),
		Genres:            genres,
		Status:            "RELEASED",
		ReleaseDate:       strings.TrimSpace(m.ReleaseDate),
		AverageScore:      int(math.Round(m.VoteAverage * 10)),
		Popularity:        int(math.Round(m.Popularity)),
		Year:              parseYear(m.ReleaseDate),
		Studios:           []string{},
		Country:           defaultCountry,
		OriginalLanguage:  strings.TrimSpace(m.OriginalLanguage),
		IsAdult:           m.Adult,
	}
}

func (c *Client) List(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if strings.EqualFold(strings.TrimSpace(q.MediaType), "tv") {
		return c.listTV(ctx, q)
	}
	genreByID, genreIDByName := c.ensureGenres(ctx)

	params := url.Values{
		"language":      {"id-ID"},
		"page":          {strconv.Itoa(q.Page)},
		"include_adult": {strconv.FormatBool(q.IncludeAdult)},
	}

	var path string
	defaultCountry := strings.ToUpper(strings.TrimSpace(q.Country))
	region := strings.ToLower(strings.TrimSpace(q.Region))
	if defaultCountry == "" && region == "id" {
		defaultCountry = "ID"
	}

	kw := strings.TrimSpace(q.Keyword)
	switch {
	case kw != "":
		path = "/search/movie"
		params.Set("query", kw)
		if q.Year > 0 {
			params.Set("primary_release_year", strconv.Itoa(q.Year))
		}
	case q.Sort == "trending" && region == "" && defaultCountry == "" && len(q.Genres) == 0 && q.Year == 0:
		path = "/trending/movie/week"
	default:
		path = "/discover/movie"
		if defaultCountry != "" {
			params.Set("with_origin_country", defaultCountry)
		} else if region == "id" {
			params.Set("with_origin_country", "ID")
		} else if region == "asia" {
			params.Set("with_origin_country", asiaCountries)
		}
		if len(q.Genres) > 0 {
			var gIDs []string
			for _, g := range q.Genres {
				k := strings.ToLower(strings.TrimSpace(g))
				if gid, ok := genreIDByName[k]; ok {
					gIDs = append(gIDs, strconv.Itoa(gid))
				} else if _, err := strconv.Atoi(k); err == nil {
					gIDs = append(gIDs, k)
				}
			}
			if len(gIDs) > 0 {
				params.Set("with_genres", strings.Join(gIDs, ","))
			}
		}
		if q.Year > 0 {
			params.Set("primary_release_year", strconv.Itoa(q.Year))
		}
		switch q.Sort {
		case "recent":
			params.Set("sort_by", "primary_release_date.desc")
			params.Set("primary_release_date.lte", time.Now().UTC().Format("2006-01-02"))
			params.Set("vote_count.gte", "1")
		case "score":
			params.Set("sort_by", "vote_average.desc")
			params.Set("vote_count.gte", "50")
		default:
			params.Set("sort_by", "popularity.desc")
		}
	}

	var resp tmdbListResp
	if err := c.getJSON(ctx, path, params, &resp); err != nil {
		return domain.Page[domain.Moviegat]{}, err
	}

	var requiredGenreIDs []int
	if kw != "" && len(q.Genres) > 0 {
		for _, g := range q.Genres {
			k := strings.ToLower(strings.TrimSpace(g))
			if gid, ok := genreIDByName[k]; ok {
				requiredGenreIDs = append(requiredGenreIDs, gid)
			} else if n, err := strconv.Atoi(k); err == nil {
				requiredGenreIDs = append(requiredGenreIDs, n)
			}
		}
	}

	needsEnglishOverview := false
	for _, r := range resp.Results {
		if strings.TrimSpace(r.Overview) == "" {
			needsEnglishOverview = true
			break
		}
	}
	var enOverviews map[int]string
	if needsEnglishOverview {
		enParams := url.Values{}
		for k, vals := range params {
			enParams[k] = append([]string(nil), vals...)
		}
		enParams.Set("language", "en-US")
		var enResp tmdbListResp
		if err := c.getJSON(ctx, path, enParams, &enResp); err == nil && len(enResp.Results) > 0 {
			enOverviews = make(map[int]string, len(enResp.Results))
			for _, er := range enResp.Results {
				if ov := strings.TrimSpace(er.Overview); ov != "" {
					enOverviews[er.ID] = ov
				}
			}
		}
	}

	items := make([]domain.Moviegat, 0, len(resp.Results))
	for _, r := range resp.Results {
		if !q.IncludeAdult && r.Adult {
			continue
		}
		if strings.TrimSpace(r.Overview) == "" && enOverviews != nil {
			if enOv := enOverviews[r.ID]; enOv != "" {
				r.Overview = enOv
			}
		}
		if len(requiredGenreIDs) > 0 {
			matchedAll := true
			for _, reqID := range requiredGenreIDs {
				found := false
				for _, gid := range r.GenreIDs {
					if gid == reqID {
						found = true
						break
					}
				}
				if !found {
					matchedAll = false
					break
				}
			}
			if !matchedAll {
				continue
			}
		}
		items = append(items, mapSummary(r, genreByID, defaultCountry))
		if len(items) >= q.Limit {
			break
		}
	}

	totalPages := resp.TotalPages
	if totalPages > 500 {
		totalPages = 500 // TMDB API caps pagination at page 500
	}
	return domain.Page[domain.Moviegat]{
		Items:       items,
		Page:        q.Page,
		Limit:       q.Limit,
		Total:       resp.TotalResults,
		TotalPages:  totalPages,
		HasNextPage: q.Page < totalPages,
	}, nil
}

type tmdbDetailResp struct {
	ID               int     `json:"id"`
	IMDBID           string  `json:"imdb_id"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	OriginalLanguage string  `json:"original_language"`
	Overview         string  `json:"overview"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	ReleaseDate      string  `json:"release_date"`
	Runtime          int     `json:"runtime"`
	Status           string  `json:"status"`
	VoteAverage      float64 `json:"vote_average"`
	Popularity       float64 `json:"popularity"`
	Adult            bool    `json:"adult"`
	Genres           []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"genres"`
	ProductionCompanies []struct {
		Name string `json:"name"`
	} `json:"production_companies"`
	ProductionCountries []struct {
		ISO string `json:"iso_3166_1"`
	} `json:"production_countries"`
	ExternalIDs struct {
		IMDBID string `json:"imdb_id"`
	} `json:"external_ids"`
	AlternativeTitles struct {
		Titles []struct {
			ISO31661 string `json:"iso_3166_1"`
			Title    string `json:"title"`
		} `json:"titles"`
	} `json:"alternative_titles"`
	Videos struct {
		Results []struct {
			Key      string `json:"key"`
			Site     string `json:"site"`
			Type     string `json:"type"`
			Official bool   `json:"official"`
		} `json:"results"`
	} `json:"videos"`
}

func pickTrailerURL(resp tmdbDetailResp) string {
	var fallback string
	for _, v := range resp.Videos.Results {
		if !strings.EqualFold(v.Site, "YouTube") || strings.TrimSpace(v.Key) == "" {
			continue
		}
		u := "https://www.youtube.com/watch?v=" + strings.TrimSpace(v.Key)
		if strings.EqualFold(v.Type, "Trailer") && v.Official {
			return u
		}
		if strings.EqualFold(v.Type, "Trailer") && fallback == "" {
			fallback = u
		} else if strings.EqualFold(v.Type, "Teaser") && fallback == "" {
			fallback = u
		}
	}
	return fallback
}

func hasLatinLetters(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func appendUniqueTitle(list []string, candidate string, exclude ...string) []string {
	c := strings.TrimSpace(candidate)
	if c == "" {
		return list
	}
	for _, ex := range exclude {
		if strings.EqualFold(c, strings.TrimSpace(ex)) {
			return list
		}
	}
	for _, existing := range list {
		if strings.EqualFold(c, existing) {
			return list
		}
	}
	return append(list, c)
}

func (c *Client) Detail(ctx context.Context, id string) (*domain.Moviegat, error) {
	id = strings.TrimSpace(id)
	params := url.Values{
		"language":           {"id-ID"},
		"append_to_response": {"videos,external_ids,alternative_titles"},
	}
	var resp tmdbDetailResp
	if err := c.getJSON(ctx, "/movie/"+url.PathEscape(id), params, &resp); err != nil {
		return nil, err
	}

	overview := strings.TrimSpace(resp.Overview)
	trailerURL := pickTrailerURL(resp)
	title := strings.TrimSpace(resp.Title)
	if title == "" {
		title = strings.TrimSpace(resp.OriginalTitle)
	}
	enTitle := ""
	// Fallback to en-US for synopsis, trailer, non-Latin title, or non-English/Indonesian international titles
	// (e.g. Turkish "Dabbe: Cin Çarpması" -> English "Dabbe: The Possession").
	needEN := overview == "" || trailerURL == "" || !hasLatinLetters(title) ||
		(resp.OriginalLanguage != "" && resp.OriginalLanguage != "en" && resp.OriginalLanguage != "id")
	if needEN {
		var enResp tmdbDetailResp
		enParams := url.Values{
			"language":           {"en-US"},
			"append_to_response": {"videos"},
		}
		if err := c.getJSON(ctx, "/movie/"+url.PathEscape(id), enParams, &enResp); err == nil {
			if overview == "" {
				overview = strings.TrimSpace(enResp.Overview)
			}
			if trailerURL == "" {
				trailerURL = pickTrailerURL(enResp)
			}
			enTitle = strings.TrimSpace(enResp.Title)
		}
	}
	if !hasLatinLetters(title) && enTitle != "" && hasLatinLetters(enTitle) {
		title = enTitle
	}

	imdbID := strings.TrimSpace(resp.IMDBID)
	if imdbID == "" {
		imdbID = strings.TrimSpace(resp.ExternalIDs.IMDBID)
	}
	genres := make([]string, 0, len(resp.Genres))
	seenGenre := make(map[string]bool, len(resp.Genres))
	for _, g := range resp.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			key := strings.ToLower(name)
			if !seenGenre[key] {
				seenGenre[key] = true
				genres = append(genres, name)
			}
		}
	}
	studios := make([]string, 0, len(resp.ProductionCompanies))
	seenStudio := make(map[string]bool, len(resp.ProductionCompanies))
	for _, pc := range resp.ProductionCompanies {
		if name := strings.TrimSpace(pc.Name); isValidStudioName(name) && !seenStudio[name] {
			seenStudio[name] = true
			studios = append(studios, name)
		}
	}
	countries := make([]string, 0, len(resp.ProductionCountries))
	for _, pc := range resp.ProductionCountries {
		if code := strings.ToUpper(strings.TrimSpace(pc.ISO)); code != "" {
			countries = append(countries, code)
		}
	}
	primaryCountry := ""
	if len(countries) > 0 {
		primaryCountry = countries[0]
	}
	alt := []string{}
	alt = appendUniqueTitle(alt, enTitle, title)
	alt = appendUniqueTitle(alt, resp.Title, title)
	alt = appendUniqueTitle(alt, resp.OriginalTitle, title)
	for _, at := range resp.AlternativeTitles.Titles {
		iso := strings.ToUpper(strings.TrimSpace(at.ISO31661))
		if iso == "US" || iso == "GB" || iso == "ID" || iso == "TR" || iso == "KR" || iso == "JP" || iso == "" {
			if hasLatinLetters(at.Title) && len(alt) < 8 {
				alt = appendUniqueTitle(alt, at.Title, title)
			}
		}
	}
	status := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(resp.Status), " ", "_"))
	if status == "" {
		status = "RELEASED"
	}

	return &domain.Moviegat{
		MovieID:           strconv.Itoa(resp.ID),
		MediaType:         "movie",
		IMDBID:            imdbID,
		Title:             title,
		OriginalTitle:     strings.TrimSpace(resp.OriginalTitle),
		AlternativeTitles: alt,
		Description:       overview,
		CoverImage:        fullImageURL(imagePosterPrefix, resp.PosterPath),
		Banner:            fullImageURL(imageBannerPrefix, resp.BackdropPath),
		Genres:            genres,
		Status:            status,
		ReleaseDate:       strings.TrimSpace(resp.ReleaseDate),
		DurationMinutes:   resp.Runtime,
		AverageScore:      int(math.Round(resp.VoteAverage * 10)),
		Popularity:        int(math.Round(resp.Popularity)),
		Year:              parseYear(resp.ReleaseDate),
		Studios:           studios,
		Countries:         countries,
		Country:           primaryCountry,
		OriginalLanguage:  strings.TrimSpace(resp.OriginalLanguage),
		TrailerURL:        trailerURL,
		IsAdult:           resp.Adult,
	}, nil
}

type tmdbImagesResp struct {
	Posters []struct {
		FilePath    string  `json:"file_path"`
		ISO6391     *string `json:"iso_639_1"`
		VoteAverage float64 `json:"vote_average"`
		VoteCount   int     `json:"vote_count"`
	} `json:"posters"`
}

// TextlessPosterURL fetches the highest-rated language-neutral (textless) TMDB poster
// for a movie or TV series, used as an optional cutout input without mutating coverImage.
func (c *Client) TextlessPosterURL(ctx context.Context, mediaType, id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	pathPrefix := "/movie/"
	if strings.EqualFold(strings.TrimSpace(mediaType), "tv") {
		pathPrefix = "/tv/"
	}
	params := url.Values{
		"include_image_language": {"null"},
	}
	var resp tmdbImagesResp
	if err := c.getJSON(ctx, pathPrefix+url.PathEscape(id)+"/images", params, &resp); err != nil {
		return "", err
	}
	bestPath := ""
	bestVotes := -1
	bestAvg := -1.0
	for _, p := range resp.Posters {
		fp := strings.TrimSpace(p.FilePath)
		if fp == "" {
			continue
		}
		if p.ISO6391 != nil && strings.TrimSpace(*p.ISO6391) != "" {
			continue
		}
		if bestPath == "" || p.VoteCount > bestVotes || (p.VoteCount == bestVotes && p.VoteAverage > bestAvg) {
			bestPath = fp
			bestVotes = p.VoteCount
			bestAvg = p.VoteAverage
		}
	}
	return fullImageURL(imagePosterPrefix, bestPath), nil
}
