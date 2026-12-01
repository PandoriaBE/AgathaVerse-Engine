package tmdb

import (
	"context"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"micro_anime/internal/domain"
)

var defaultTVGenreNameByID = map[int]string{
	10759: "Aksi & Petualangan",
	16:    "Animasi",
	35:    "Komedi",
	80:    "Kejahatan",
	99:    "Dokumenter",
	18:    "Drama",
	10751: "Keluarga",
	10762: "Anak-anak",
	9648:  "Misteri",
	10763: "Berita",
	10764: "Realitas",
	10765: "Fiksi Ilmiah & Fantasi",
	10766: "Sinetron",
	10767: "Talkshow",
	10768: "Perang & Politik",
	37:    "Barat",
}

var defaultTVGenreIDByName = map[string]int{
	"action":             10759,
	"aksi":               10759,
	"action & adventure": 10759,
	"aksi & petualangan": 10759,
	"adventure":          10759,
	"animation":          16,
	"animasi":            16,
	"comedy":             35,
	"komedi":             35,
	"crime":              80,
	"kejahatan":          80,
	"documentary":        99,
	"dokumenter":         99,
	"drama":              18,
	"family":             10751,
	"keluarga":           10751,
	"kids":               10762,
	"mystery":            9648,
	"misteri":            9648,
	"sci-fi":             10765,
	"fantasy":            10765,
	"fantasi":            10765,
	"sci-fi & fantasy":   10765,
	"soap":               10766,
	"war":                10768,
	"war & politics":     10768,
	"western":            37,
	"romance":            18,
	"romansa":            18,
}

type tmdbTVSummary struct {
	ID               int      `json:"id"`
	Name             string   `json:"name"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	Overview         string   `json:"overview"`
	PosterPath       string   `json:"poster_path"`
	BackdropPath     string   `json:"backdrop_path"`
	FirstAirDate     string   `json:"first_air_date"`
	VoteAverage      float64  `json:"vote_average"`
	Popularity       float64  `json:"popularity"`
	Adult            bool     `json:"adult"`
	GenreIDs         []int    `json:"genre_ids"`
	OriginCountry    []string `json:"origin_country"`
}

type tmdbTVListResp struct {
	Page         int             `json:"page"`
	TotalPages   int             `json:"total_pages"`
	TotalResults int             `json:"total_results"`
	Results      []tmdbTVSummary `json:"results"`
}

func mapTVSummary(m tmdbTVSummary, defaultCountry string) domain.Moviegat {
	genres := make([]string, 0, len(m.GenreIDs))
	for _, gid := range m.GenreIDs {
		if name, ok := defaultTVGenreNameByID[gid]; ok && name != "" {
			genres = append(genres, name)
		}
	}
	alt := []string{}
	if m.OriginalName != "" && !strings.EqualFold(m.OriginalName, m.Name) {
		alt = append(alt, m.OriginalName)
	}
	title := strings.TrimSpace(m.Name)
	if title == "" {
		title = strings.TrimSpace(m.OriginalName)
	}
	country := defaultCountry
	if len(m.OriginCountry) > 0 && strings.TrimSpace(m.OriginCountry[0]) != "" {
		country = strings.ToUpper(strings.TrimSpace(m.OriginCountry[0]))
	}
	return domain.Moviegat{
		MovieID:           strconv.Itoa(m.ID),
		MediaType:         "tv",
		Title:             title,
		OriginalTitle:     strings.TrimSpace(m.OriginalName),
		AlternativeTitles: alt,
		Description:       strings.TrimSpace(m.Overview),
		CoverImage:        fullImageURL(imagePosterPrefix, m.PosterPath),
		Banner:            fullImageURL(imageBannerPrefix, m.BackdropPath),
		Genres:            genres,
		Status:            "RETURNING_SERIES",
		ReleaseDate:       strings.TrimSpace(m.FirstAirDate),
		AverageScore:      int(math.Round(m.VoteAverage * 10)),
		Popularity:        int(math.Round(m.Popularity)),
		Year:              parseYear(m.FirstAirDate),
		Studios:           []string{},
		Countries:         m.OriginCountry,
		Country:           country,
		OriginalLanguage:  strings.TrimSpace(m.OriginalLanguage),
		IsAdult:           m.Adult,
	}
}

func (c *Client) listTV(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	params := url.Values{
		"language":      {"id-ID"},
		"page":          {strconv.Itoa(q.Page)},
		"include_adult": {strconv.FormatBool(q.IncludeAdult)},
	}
	defaultCountry := strings.ToUpper(strings.TrimSpace(q.Country))
	region := strings.ToLower(strings.TrimSpace(q.Region))
	if defaultCountry == "" {
		switch region {
		case "kdrama":
			defaultCountry = "KR"
		case "id":
			defaultCountry = "ID"
		}
	}

	var path string
	kw := strings.TrimSpace(q.Keyword)
	switch {
	case kw != "":
		path = "/search/tv"
		params.Set("query", kw)
		if q.Year > 0 {
			params.Set("first_air_date_year", strconv.Itoa(q.Year))
		}
	case q.Sort == "trending" && region == "" && defaultCountry == "" && len(q.Genres) == 0 && q.Year == 0:
		path = "/trending/tv/week"
	default:
		path = "/discover/tv"
		if defaultCountry != "" {
			params.Set("with_origin_country", defaultCountry)
		} else if region == "asia" {
			params.Set("with_origin_country", asiaCountries)
		}
		// Keep K-Drama focused on scripted dramas by excluding Reality, Talkshow, News, and Kids.
		if region == "kdrama" {
			params.Set("without_genres", "10764,10767,10763,10762")
		}
		if len(q.Genres) > 0 {
			var gIDs []string
			var kwIDs []string
			for _, g := range q.Genres {
				k := strings.ToLower(strings.TrimSpace(g))
				switch k {
				case "horror", "horor", "kengerian":
					kwIDs = append(kwIDs, "315058|313454|325319|12339|162846")
					continue
				case "thriller", "cerita seru":
					gIDs = append(gIDs, "9648")
					continue
				}
				if gid, ok := defaultTVGenreIDByName[k]; ok {
					gIDs = append(gIDs, strconv.Itoa(gid))
				} else if _, err := strconv.Atoi(k); err == nil {
					gIDs = append(gIDs, k)
				}
			}
			if len(gIDs) > 0 {
				params.Set("with_genres", strings.Join(gIDs, ","))
			}
			if len(kwIDs) > 0 {
				params.Set("with_keywords", strings.Join(kwIDs, ","))
			}
		}
		if q.Year > 0 {
			params.Set("first_air_date_year", strconv.Itoa(q.Year))
		}
		switch q.Sort {
		case "recent":
			params.Set("sort_by", "first_air_date.desc")
			params.Set("first_air_date.lte", time.Now().UTC().Format("2006-01-02"))
			params.Set("vote_count.gte", "1")
		case "score":
			params.Set("sort_by", "vote_average.desc")
			params.Set("vote_count.gte", "50")
		default:
			params.Set("sort_by", "popularity.desc")
		}
	}

	var resp tmdbTVListResp
	if err := c.getJSON(ctx, path, params, &resp); err != nil {
		return domain.Page[domain.Moviegat]{}, err
	}

	// If any returned TV title is non-Latin or lacks an Indonesian overview, enrich from en-US
	// while preserving Indonesian overviews and genres wherever present.
	needsEnglish := false
	for _, r := range resp.Results {
		if !hasLatinLetters(r.Name) || strings.TrimSpace(r.Overview) == "" {
			needsEnglish = true
			break
		}
	}
	var enNames map[int]string
	var enOverviews map[int]string
	if needsEnglish {
		enParams := url.Values{}
		for k, vals := range params {
			enParams[k] = append([]string(nil), vals...)
		}
		enParams.Set("language", "en-US")
		var enResp tmdbTVListResp
		if err := c.getJSON(ctx, path, enParams, &enResp); err == nil && len(enResp.Results) > 0 {
			enNames = make(map[int]string, len(enResp.Results))
			enOverviews = make(map[int]string, len(enResp.Results))
			for _, er := range enResp.Results {
				if name := strings.TrimSpace(er.Name); name != "" && hasLatinLetters(name) {
					enNames[er.ID] = name
				}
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
		if !hasLatinLetters(r.Name) && enNames != nil {
			if enName := enNames[r.ID]; enName != "" {
				r.Name = enName
			}
		}
		if strings.TrimSpace(r.Overview) == "" && enOverviews != nil {
			if enOv := enOverviews[r.ID]; enOv != "" {
				r.Overview = enOv
			}
		}
		items = append(items, mapTVSummary(r, defaultCountry))
		if len(items) >= q.Limit {
			break
		}
	}

	totalPages := resp.TotalPages
	if totalPages > 500 {
		totalPages = 500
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

type tmdbTVDetailResp struct {
	ID               int      `json:"id"`
	Name             string   `json:"name"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	Overview         string   `json:"overview"`
	PosterPath       string   `json:"poster_path"`
	BackdropPath     string   `json:"backdrop_path"`
	FirstAirDate     string   `json:"first_air_date"`
	EpisodeRunTime   []int    `json:"episode_run_time"`
	NumberOfSeasons  int      `json:"number_of_seasons"`
	NumberOfEpisodes int      `json:"number_of_episodes"`
	Status           string   `json:"status"`
	VoteAverage      float64  `json:"vote_average"`
	Popularity       float64  `json:"popularity"`
	Adult            bool     `json:"adult"`
	OriginCountry    []string `json:"origin_country"`
	Genres           []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"genres"`
	Networks []struct {
		Name string `json:"name"`
	} `json:"networks"`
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
		Results []struct {
			ISO31661 string `json:"iso_3166_1"`
			Title    string `json:"title"`
		} `json:"results"`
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

func pickTVTrailerURL(videos []struct {
	Key      string `json:"key"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Official bool   `json:"official"`
}) string {
	var fallback string
	for _, v := range videos {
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

func (c *Client) DetailTV(ctx context.Context, id string) (*domain.Moviegat, error) {
	id = strings.TrimSpace(id)
	params := url.Values{
		"language":           {"id-ID"},
		"append_to_response": {"videos,external_ids,alternative_titles"},
	}
	var resp tmdbTVDetailResp
	if err := c.getJSON(ctx, "/tv/"+url.PathEscape(id), params, &resp); err != nil {
		return nil, err
	}

	overview := strings.TrimSpace(resp.Overview)
	trailerURL := pickTVTrailerURL(resp.Videos.Results)
	title := strings.TrimSpace(resp.Name)
	if title == "" {
		title = strings.TrimSpace(resp.OriginalName)
	}
	enName := ""
	needEN := overview == "" || trailerURL == "" || !hasLatinLetters(title) || (resp.OriginalLanguage != "" && resp.OriginalLanguage != "en" && resp.OriginalLanguage != "id")
	if needEN {
		var enResp tmdbTVDetailResp
		enParams := url.Values{
			"language":           {"en-US"},
			"append_to_response": {"videos"},
		}
		if err := c.getJSON(ctx, "/tv/"+url.PathEscape(id), enParams, &enResp); err == nil {
			if overview == "" {
				overview = strings.TrimSpace(enResp.Overview)
			}
			if trailerURL == "" {
				trailerURL = pickTVTrailerURL(enResp.Videos.Results)
			}
			enName = strings.TrimSpace(enResp.Name)
		}
	}
	if !hasLatinLetters(title) && enName != "" && hasLatinLetters(enName) {
		title = enName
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
	studios := make([]string, 0, len(resp.Networks)+len(resp.ProductionCompanies))
	seenStudio := make(map[string]bool)
	for _, n := range resp.Networks {
		if name := strings.TrimSpace(n.Name); isValidStudioName(name) && !seenStudio[name] {
			seenStudio[name] = true
			studios = append(studios, name)
		}
	}
	for _, pc := range resp.ProductionCompanies {
		if name := strings.TrimSpace(pc.Name); isValidStudioName(name) && !seenStudio[name] {
			seenStudio[name] = true
			studios = append(studios, name)
		}
	}
	countries := make([]string, 0, len(resp.OriginCountry)+len(resp.ProductionCountries))
	seenC := make(map[string]bool)
	for _, cCode := range resp.OriginCountry {
		if code := strings.ToUpper(strings.TrimSpace(cCode)); code != "" && !seenC[code] {
			seenC[code] = true
			countries = append(countries, code)
		}
	}
	for _, pc := range resp.ProductionCountries {
		if code := strings.ToUpper(strings.TrimSpace(pc.ISO)); code != "" && !seenC[code] {
			seenC[code] = true
			countries = append(countries, code)
		}
	}
	primaryCountry := ""
	if len(countries) > 0 {
		primaryCountry = countries[0]
	}
	runtime := 0
	if len(resp.EpisodeRunTime) > 0 {
		runtime = resp.EpisodeRunTime[0]
	}
	alt := []string{}
	alt = appendUniqueTitle(alt, enName, title)
	alt = appendUniqueTitle(alt, resp.Name, title)
	alt = appendUniqueTitle(alt, resp.OriginalName, title)
	for _, at := range resp.AlternativeTitles.Results {
		iso := strings.ToUpper(strings.TrimSpace(at.ISO31661))
		if iso == "US" || iso == "GB" || iso == "ID" || iso == "TR" || iso == "KR" || iso == "JP" || iso == "" {
			if hasLatinLetters(at.Title) && len(alt) < 8 {
				alt = appendUniqueTitle(alt, at.Title, title)
			}
		}
	}
	status := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(resp.Status), " ", "_"))
	if status == "" {
		status = "RETURNING_SERIES"
	}

	return &domain.Moviegat{
		MovieID:           strconv.Itoa(resp.ID),
		MediaType:         "tv",
		IMDBID:            strings.TrimSpace(resp.ExternalIDs.IMDBID),
		Title:             title,
		OriginalTitle:     strings.TrimSpace(resp.OriginalName),
		AlternativeTitles: alt,
		Description:       overview,
		CoverImage:        fullImageURL(imagePosterPrefix, resp.PosterPath),
		Banner:            fullImageURL(imageBannerPrefix, resp.BackdropPath),
		Genres:            genres,
		Status:            status,
		ReleaseDate:       strings.TrimSpace(resp.FirstAirDate),
		DurationMinutes:   runtime,
		TotalSeasons:      resp.NumberOfSeasons,
		TotalEpisodes:     resp.NumberOfEpisodes,
		AverageScore:      int(math.Round(resp.VoteAverage * 10)),
		Popularity:        int(math.Round(resp.Popularity)),
		Year:              parseYear(resp.FirstAirDate),
		Studios:           studios,
		Countries:         countries,
		Country:           primaryCountry,
		OriginalLanguage:  strings.TrimSpace(resp.OriginalLanguage),
		TrailerURL:        trailerURL,
		IsAdult:           resp.Adult,
	}, nil
}

type tmdbSeasonResp struct {
	SeasonNumber int `json:"season_number"`
	Episodes     []struct {
		EpisodeNumber int    `json:"episode_number"`
		Name          string `json:"name"`
		Overview      string `json:"overview"`
		StillPath     string `json:"still_path"`
		Runtime       int    `json:"runtime"`
		AirDate       string `json:"air_date"`
	} `json:"episodes"`
}

func (c *Client) TVEpisodes(ctx context.Context, seriesID string, season int) ([]domain.MoviegatEpisode, error) {
	seriesID = strings.TrimSpace(seriesID)
	if season <= 0 {
		season = 1
	}
	path := "/tv/" + url.PathEscape(seriesID) + "/season/" + strconv.Itoa(season)
	var resp tmdbSeasonResp
	if err := c.getJSON(ctx, path, url.Values{"language": {"id-ID"}}, &resp); err != nil {
		return nil, err
	}
	out := make([]domain.MoviegatEpisode, 0, len(resp.Episodes))
	for _, ep := range resp.Episodes {
		title := strings.TrimSpace(ep.Name)
		if title == "" {
			title = "Episode " + strconv.Itoa(ep.EpisodeNumber)
		}
		out = append(out, domain.MoviegatEpisode{
			MovieID:         seriesID,
			Season:          season,
			Episode:         ep.EpisodeNumber,
			Title:           title,
			Description:     strings.TrimSpace(ep.Overview),
			Thumbnail:       fullImageURL(imagePosterPrefix, ep.StillPath),
			DurationMinutes: ep.Runtime,
			AiredAt:         strings.TrimSpace(ep.AirDate),
		})
	}
	return out, nil
}
