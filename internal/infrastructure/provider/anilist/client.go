package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const fields = `id isAdult title { romaji english native } synonyms description(asHtml: false) coverImage { extraLarge large } bannerImage genres status episodes chapters duration nextAiringEpisode { episode airingAt } averageScore popularity season seasonYear studios(isMain: true) { nodes { name } } countryOfOrigin format streamingEpisodes { title thumbnail url site } relations { edges { relationType node { id type format status episodes chapters countryOfOrigin coverImage { extraLarge large } title { romaji english native } } } }`

type Client struct {
	endpoint      string
	http          *http.Client
	group         singleflight.Group
	sem           chan struct{}
	mu            sync.Mutex
	cooldownUntil time.Time
}

func New(endpoint string, timeout time.Duration) *Client {
	return &Client{
		endpoint: endpoint,
		http:     &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, MaxIdleConns: 100, MaxIdleConnsPerHost: 20, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: timeout}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		sem:      make(chan struct{}, 6),
	}
}

func (c *Client) waitCooldown(ctx context.Context) error {
	c.mu.Lock()
	until := c.cooldownUntil
	c.mu.Unlock()
	if wait := time.Until(until); wait > 0 {
		select {
		case <-ctx.Done():
			return apperror.New(apperror.MetadataTimeout, ctx.Err())
		case <-time.After(wait):
		}
	}
	return nil
}

func (c *Client) setCooldown(d time.Duration) {
	target := time.Now().Add(d)
	c.mu.Lock()
	if target.After(c.cooldownUntil) {
		c.cooldownUntil = target
	}
	c.mu.Unlock()
}

type relationEdge struct {
	RelationType string `json:"relationType"`
	Node         struct {
		ID              int                                      `json:"id"`
		Type            string                                   `json:"type"`
		Format          string                                   `json:"format"`
		Status          string                                   `json:"status"`
		Episodes        int                                      `json:"episodes"`
		Chapters        int                                      `json:"chapters"`
		CountryOfOrigin string                                   `json:"countryOfOrigin"`
		CoverImage      struct{ ExtraLarge, Large string }       `json:"coverImage"`
		Title           struct{ Romaji, English, Native string } `json:"title"`
	} `json:"node"`
}

type media struct {
	ID                int                                            `json:"id"`
	IsAdult           bool                                           `json:"isAdult"`
	CountryOfOrigin   string                                         `json:"countryOfOrigin"`
	Title             struct{ Romaji, English, Native string }       `json:"title"`
	Synonyms          []string                                       `json:"synonyms"`
	Description       string                                         `json:"description"`
	CoverImage        struct{ ExtraLarge, Large string }             `json:"coverImage"`
	BannerImage       string                                         `json:"bannerImage"`
	Genres            []string                                       `json:"genres"`
	Status            string                                         `json:"status"`
	Episodes          int                                            `json:"episodes"`
	Chapters          int                                            `json:"chapters"`
	Duration          int                                            `json:"duration"`
	NextAiringEpisode *struct {
		Episode  int `json:"episode"`
		AiringAt int `json:"airingAt"`
	} `json:"nextAiringEpisode"`
	AverageScore      int                                            `json:"averageScore"`
	Popularity        int                                            `json:"popularity"`
	Season            string                                         `json:"season"`
	SeasonYear        int                                            `json:"seasonYear"`
	Studios           struct{ Nodes []struct{ Name string } }        `json:"studios"`
	Format            string                                         `json:"format"`
	StreamingEpisodes []struct{ Title, Thumbnail, URL, Site string } `json:"streamingEpisodes"`
	Relations         struct {
		Edges []relationEdge `json:"edges"`
	} `json:"relations"`
}
type studioNode struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	IsAnimationStudio bool   `json:"isAnimationStudio"`
	Media             struct {
		PageInfo struct {
			Total int `json:"total"`
		} `json:"pageInfo"`
	} `json:"media"`
}

type result struct {
	Data *struct {
		Media *media `json:"Media"`
		Page  *struct {
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
				Total       int  `json:"total"`
				LastPage    int  `json:"lastPage"`
			} `json:"pageInfo"`
			Media   []media      `json:"media"`
			Studios []studioNode `json:"studios"`
		} `json:"Page"`
		Studio *struct {
			Media *struct {
				PageInfo struct {
					HasNextPage bool `json:"hasNextPage"`
					Total       int  `json:"total"`
					LastPage    int  `json:"lastPage"`
				} `json:"pageInfo"`
				Nodes []media `json:"nodes"`
			} `json:"media"`
		} `json:"Studio"`
	} `json:"data"`
	Errors []struct {
		Status int `json:"status"`
	} `json:"errors"`
}

func (c *Client) query(ctx context.Context, query string, variables any, allowNotFound bool) (*result, error) {
	if err := ctx.Err(); err != nil {
		return nil, apperror.New(apperror.MetadataTimeout, err)
	}
	payload, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, err
	}

	flightKey := string(payload) + fmt.Sprintf(":%t", allowNotFound)
	ch := c.group.DoChan(flightKey, func() (any, error) {
		// Detach from the first caller's cancel so other coalesced callers succeed.
		timeout := c.http.Timeout * 2
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		sharedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		return c.doQueryWithRetry(sharedCtx, payload, allowNotFound)
	})
	select {
	case <-ctx.Done():
		return nil, apperror.New(apperror.MetadataTimeout, ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.(*result), nil
	}
}

func (c *Client) doQueryWithRetry(ctx context.Context, payload []byte, allowNotFound bool) (*result, error) {
	if c.sem != nil {
		select {
		case c.sem <- struct{}{}:
			defer func() { <-c.sem }()
		case <-ctx.Done():
			return nil, apperror.New(apperror.MetadataTimeout, ctx.Err())
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		if err := c.waitCooldown(ctx); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, apperror.New(apperror.MetadataUnavailable, err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			var ne net.Error
			code := apperror.MetadataUnavailable
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
				code = apperror.MetadataTimeout
			}
			return nil, apperror.New(code, fmt.Errorf("anilist transport failure (%T)", err))
		}

		if resp.StatusCode == 429 && attempt < 2 {
			resp.Body.Close()
			retryAfterSec := 2 * (attempt + 1)
			if h := resp.Header.Get("Retry-After"); h != "" {
				if s, e := strconv.Atoi(h); e == nil && s > 0 && s <= 8 {
					retryAfterSec = s
				}
			}
			c.setCooldown(time.Duration(retryAfterSec) * time.Second)
			continue
		}

		defer resp.Body.Close()
		if resp.StatusCode != 200 && !(allowNotFound && resp.StatusCode == 404) {
			return nil, apperror.New(apperror.MetadataUnavailable, fmt.Errorf("anilist HTTP %d", resp.StatusCode))
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
		if err != nil {
			return nil, apperror.New(apperror.MetadataInvalidResponse, errors.New("anilist body read failed"))
		}
		if len(body) > 2<<20 {
			return nil, apperror.New(apperror.MetadataInvalidResponse, errors.New("anilist response too large"))
		}
		var out result
		if err = json.Unmarshal(body, &out); err != nil {
			return nil, apperror.New(apperror.MetadataInvalidResponse, errors.New("anilist malformed JSON"))
		}
		if len(out.Errors) > 0 {
			if allowNotFound && len(out.Errors) == 1 && out.Errors[0].Status == 404 {
				return nil, apperror.New(apperror.DataNotFound, nil)
			}
			return nil, apperror.New(apperror.MetadataUnavailable, errors.New("anilist GraphQL errors"))
		}
		if out.Data == nil {
			return nil, apperror.New(apperror.MetadataInvalidResponse, nil)
		}
		return &out, nil
	}
	return nil, apperror.New(apperror.MetadataUnavailable, errors.New("anilist HTTP 429 rate limited"))
}
func finalizePagination(out *domain.Page[domain.Anime], filteredLocally bool) {
	if len(out.Items) == 0 {
		out.HasNextPage = false
		out.Total = 0
		out.TotalPages = 0
		out.TotalIsEstimate = out.Page > 1
		return
	}
	if out.HasNextPage {
		out.TotalIsEstimate = true
		return
	}
	if !filteredLocally {
		out.Total = (out.Page-1)*out.Limit + len(out.Items)
		out.TotalPages = out.Page
		out.TotalIsEstimate = false
	} else {
		out.TotalIsEstimate = true
	}
}

func (c *Client) List(ctx context.Context, q domain.ListQuery) (domain.Page[domain.Anime], error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	out := domain.Page[domain.Anime]{Items: []domain.Anime{}, Page: q.Page, Limit: q.Limit}

	if q.Page > 1 && (q.Page-1)*q.Limit >= 5000 {
		out.TotalIsEstimate = true
		out.HasNextPage = false
		out.Items = []domain.Anime{}
		return out, nil
	}

	if len(q.Studios) > 0 && q.Keyword == "" {
		studioQuery := fmt.Sprintf(`query($studio:String,$page:Int,$limit:Int,$sort:[MediaSort]){Studio(search:$studio){media(page:$page,perPage:$limit,sort:$sort){pageInfo{hasNextPage total lastPage} nodes{%s}}}}`, fields)
		res, err := c.query(ctx, studioQuery, map[string]any{
			"studio": q.Studios[0],
			"page":   q.Page,
			"limit":  q.Limit,
			"sort":   []string{"POPULARITY_DESC"},
		}, false)
		if err == nil && res != nil && res.Data != nil && res.Data.Studio != nil && res.Data.Studio.Media != nil {
			out.HasNextPage = res.Data.Studio.Media.PageInfo.HasNextPage
			out.Total = res.Data.Studio.Media.PageInfo.Total
			out.TotalPages = res.Data.Studio.Media.PageInfo.LastPage
			filteredLocally := q.Status != "" || len(q.Genres) > 0
			for _, m := range res.Data.Studio.Media.Nodes {
				if m.ID <= 0 {
					continue
				}
				if !q.IncludeAdult && m.IsAdult {
					filteredLocally = true
					continue
				}
				if q.Status != "" && !strings.EqualFold(m.Status, q.Status) {
					continue
				}
				if len(q.Genres) > 0 {
					genreMatched := false
					for _, reqG := range q.Genres {
						for _, g := range m.Genres {
							if strings.EqualFold(g, reqG) {
								genreMatched = true
								break
							}
						}
						if genreMatched {
							break
						}
					}
					if !genreMatched {
						continue
					}
				}
				out.Items = append(out.Items, convert(m))
			}
			finalizePagination(&out, filteredLocally)
			return out, nil
		}
	}

	sort := "SEARCH_MATCH"
	if q.Keyword == "" {
		sort = "POPULARITY_DESC"
	}
	if q.Sort == "trending" {
		sort = "TRENDING_DESC"
	}
	if q.Sort == "popularity" {
		sort = "POPULARITY_DESC"
	}
	if q.Sort == "score" {
		sort = "SCORE_DESC"
	}
	if q.Sort == "recent" {
		sort = "START_DATE_DESC"
	}

	rerankRelevance := q.Keyword != "" && q.Sort == "" && q.Page == 1
	if rerankRelevance {
		sort = "POPULARITY_DESC"
	}
	fetchLimit := q.Limit
	if rerankRelevance && fetchLimit < 30 {
		fetchLimit = q.Limit * 4
		if fetchLimit < 30 {
			fetchLimit = 30
		}
		if fetchLimit > 50 {
			fetchLimit = 50
		}
	}

	var varDefs []string
	var mediaArgs []string
	variables := map[string]any{
		"page":  q.Page,
		"limit": fetchLimit,
		"sort":  []string{sort},
	}
	varDefs = append(varDefs, "$page:Int", "$limit:Int", "$sort:[MediaSort]")

	if q.Keyword != "" {
		varDefs = append(varDefs, "$search:String")
		mediaArgs = append(mediaArgs, "search:$search")
		variables["search"] = q.Keyword
	}
	if len(q.Genres) > 0 {
		varDefs = append(varDefs, "$genres:[String]")
		mediaArgs = append(mediaArgs, "genre_in:$genres")
		variables["genres"] = q.Genres
	}
	if q.Status != "" {
		varDefs = append(varDefs, "$status:MediaStatus")
		mediaArgs = append(mediaArgs, "status:$status")
		variables["status"] = strings.ToUpper(q.Status)
	}

	if q.Sort == "recent" {
		sort = "START_DATE_DESC"
		if q.Status == "" {
			mediaArgs = append(mediaArgs, "status_in:[RELEASING,FINISHED]")
		}
		if q.Year == 0 {
			tomorrow := time.Now().UTC().AddDate(0, 0, 1)
			maxDate := tomorrow.Year()*10000 + int(tomorrow.Month())*100 + tomorrow.Day()
			minDate := 20200101
			if q.Keyword != "" || len(q.Studios) > 0 {
				minDate = 19000101
			}
			varDefs = append(varDefs, "$startDateGreater:FuzzyDateInt", "$startDateLesser:FuzzyDateInt")
			mediaArgs = append(mediaArgs, "startDate_greater:$startDateGreater", "startDate_lesser:$startDateLesser")
			variables["startDateGreater"] = minDate
			variables["startDateLesser"] = maxDate
		}
	}
	if q.Country != "" {
		varDefs = append(varDefs, "$country:CountryCode")
		mediaArgs = append(mediaArgs, "countryOfOrigin:$country")
		variables["country"] = strings.ToUpper(q.Country)
	}
	if q.Year > 0 {
		varDefs = append(varDefs, "$year:Int")
		mediaArgs = append(mediaArgs, "seasonYear:$year")
		variables["year"] = q.Year
	}
	if q.Season != "" {
		varDefs = append(varDefs, "$season:MediaSeason")
		mediaArgs = append(mediaArgs, "season:$season")
		variables["season"] = strings.ToUpper(q.Season)
	}

	mediaArgs = append(mediaArgs, "type:ANIME", "sort:$sort")
	if !q.IncludeAdult {
		mediaArgs = append(mediaArgs, "isAdult:false")
	}

	queryStr := fmt.Sprintf(`query(%s){Page(page:$page,perPage:$limit){pageInfo{hasNextPage total lastPage} media(%s){%s}}}`, strings.Join(varDefs, ","), strings.Join(mediaArgs, ","), fields)

	res, err := c.query(ctx, queryStr, variables, false)
	if err != nil {
		errStr := strings.ToLower(err.Error())
		if strings.Contains(errStr, "page depth") || strings.Contains(errStr, "exceeds maximum") || strings.Contains(errStr, "400") {
			out.TotalIsEstimate = true
			out.HasNextPage = false
			out.Items = []domain.Anime{}
			return out, nil
		}
		return out, err
	}
	if res.Data.Page == nil {
		return out, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	out.HasNextPage = res.Data.Page.PageInfo.HasNextPage
	out.Total = res.Data.Page.PageInfo.Total
	out.TotalPages = res.Data.Page.PageInfo.LastPage
	filteredLocally := len(q.Studios) > 0
	for _, m := range res.Data.Page.Media {
		if m.ID <= 0 {
			return out, apperror.New(apperror.MetadataInvalidResponse, nil)
		}
		if len(q.Studios) > 0 {
			matched := false
			for _, reqStudio := range q.Studios {
				reqLower := strings.ToLower(reqStudio)
				for _, node := range m.Studios.Nodes {
					if strings.Contains(strings.ToLower(node.Name), reqLower) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				continue
			}
		}
		out.Items = append(out.Items, convert(m))
	}
	if rerankRelevance && len(out.Items) > 1 {
		sortAnimeByRelevance(out.Items, q.Keyword)
		if q.Limit > 0 && len(out.Items) > q.Limit {
			out.Items = out.Items[:q.Limit]
			out.HasNextPage = true
		}
	}
	finalizePagination(&out, filteredLocally)
	return out, nil
}

func sortAnimeByRelevance(items []domain.Anime, keyword string) {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if kw == "" {
		return
	}
	scoreItem := func(a domain.Anime) int {
		best := 0
		titles := make([]string, 0, 1+len(a.AlternativeTitles))
		titles = append(titles, a.Title)
		titles = append(titles, a.AlternativeTitles...)
		for _, t := range titles {
			tl := strings.ToLower(strings.TrimSpace(t))
			if tl == "" {
				continue
			}
			switch {
			case tl == kw:
				if best < 4 {
					best = 4
				}
			case strings.HasPrefix(tl, kw):
				if best < 3 {
					best = 3
				}
			case containsWordPrefix(tl, kw):
				if best < 2 {
					best = 2
				}
			case strings.Contains(tl, kw):
				if best < 1 {
					best = 1
				}
			}
		}
		return best
	}
	sort.SliceStable(items, func(i, j int) bool {
		si, sj := scoreItem(items[i]), scoreItem(items[j])
		if si != sj {
			return si > sj
		}
		if items[i].Popularity != items[j].Popularity {
			return items[i].Popularity > items[j].Popularity
		}
		return items[i].AverageScore > items[j].AverageScore
	})
}

func containsWordPrefix(text, prefix string) bool {
	for _, w := range strings.FieldsFunc(text, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}) {
		if strings.HasPrefix(w, prefix) {
			return true
		}
	}
	return false
}
func (c *Client) get(ctx context.Context, id string) (*media, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return nil, apperror.New(apperror.InvalidAnimeID, err)
	}
	res, err := c.query(ctx, `query($id:Int){Media(id:$id){`+fields+`}}`, map[string]any{"id": n}, true)
	if err != nil {
		return nil, err
	}
	if res.Data.Media == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	if res.Data.Media.ID != n {
		return nil, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	return res.Data.Media, nil
}
func (c *Client) Detail(ctx context.Context, id string) (*domain.Anime, error) {
	m, err := c.get(ctx, id)
	if err != nil {
		return nil, err
	}
	a := convert(*m)
	return &a, nil
}

var episodeNumber = regexp.MustCompile(`(?i)^episode\s+(\d+)(?:\s|$|\s*[-:])`)

func parseStreamingEpisodes(id string, m *media) []domain.Episode {
	out := []domain.Episode{}
	seen := map[int]bool{}
	for _, ep := range m.StreamingEpisodes {
		matches := episodeNumber.FindStringSubmatch(ep.Title)
		if len(matches) != 2 {
			continue
		}
		n, _ := strconv.Atoi(matches[1])
		if n < 1 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, domain.Episode{
			AnimeID:         id,
			Episode:         n,
			Title:           ep.Title,
			Thumbnail:       ep.Thumbnail,
			Site:            ep.Site,
			ExternalURL:     ep.URL,
			DurationSeconds: m.Duration * 60,
		})
	}
	return out
}

func (c *Client) DetailAndEpisodes(ctx context.Context, id string) (*domain.Anime, []domain.Episode, error) {
	m, err := c.get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	a := convert(*m)
	return &a, parseStreamingEpisodes(id, m), nil
}

func (c *Client) Episodes(ctx context.Context, id string) ([]domain.Episode, error) {
	m, err := c.get(ctx, id)
	if err != nil {
		return nil, err
	}
	return parseStreamingEpisodes(id, m), nil
}

func convertRelationFormat(fmtStr, country string) string {
	if fmtStr == "MANGA" || fmtStr == "ONE_SHOT" {
		switch country {
		case "KR":
			return "MANHWA"
		case "CN", "TW":
			return "MANHUA"
		default:
			return "MANGA"
		}
	}
	return fmtStr
}

func convertRelations(edges []relationEdge) []domain.MediaRelation {
	var rels []domain.MediaRelation
	for _, edge := range edges {
		t := edge.Node.Title.English
		if t == "" {
			t = edge.Node.Title.Romaji
		}
		if t == "" {
			t = edge.Node.Title.Native
		}
		relFmt := convertRelationFormat(edge.Node.Format, edge.Node.CountryOfOrigin)
		relType := edge.Node.Type
		if relFmt == "NOVEL" {
			relType = "NOVEL"
		}
		cover := edge.Node.CoverImage.ExtraLarge
		if cover == "" {
			cover = edge.Node.CoverImage.Large
		}
		rels = append(rels, domain.MediaRelation{
			Type:          relType,
			ID:            edge.Node.ID,
			Title:         t,
			Role:          edge.RelationType,
			CoverImage:    cover,
			Format:        relFmt,
			Status:        edge.Node.Status,
			TotalEpisodes: edge.Node.Episodes,
			TotalChapters: edge.Node.Chapters,
		})
	}
	return rels
}

func convert(m media) domain.Anime {
	title := m.Title.English
	if title == "" {
		title = m.Title.Romaji
	}
	if title == "" {
		title = m.Title.Native
	}
	alt := []string{}
	for _, v := range append([]string{m.Title.Romaji, m.Title.Native}, m.Synonyms...) {
		if v != "" && v != title {
			alt = append(alt, v)
		}
	}
	studios := []string{}
	for _, s := range m.Studios.Nodes {
		studios = append(studios, s.Name)
	}
	genres := m.Genres
	if genres == nil {
		genres = []string{}
	}
	cover := m.CoverImage.ExtraLarge
	if cover == "" {
		cover = m.CoverImage.Large
	}
	totalEps := m.Episodes
	if totalEps == 0 && m.NextAiringEpisode != nil && m.NextAiringEpisode.Episode > 1 {
		totalEps = m.NextAiringEpisode.Episode - 1
	}
	return domain.Anime{
		AnimeID:           strconv.Itoa(m.ID),
		Title:             title,
		AlternativeTitles: alt,
		Description:       m.Description,
		CoverImage:        cover,
		Banner:            m.BannerImage,
		Genres:            genres,
		Status:            m.Status,
		TotalEpisodes:     totalEps,
		Duration:          m.Duration,
		AverageScore:      m.AverageScore,
		Popularity:        m.Popularity,
		Season:            m.Season,
		Year:              m.SeasonYear,
		Studios:           studios,
		Format:            m.Format,
		IsAdult:           m.IsAdult,
		Relations:         convertRelations(m.Relations.Edges),
	}
}

func convertNovel(m media) domain.Novel {
	title := m.Title.English
	if title == "" {
		title = m.Title.Romaji
	}
	if title == "" {
		title = m.Title.Native
	}
	alt := []string{}
	for _, v := range append([]string{m.Title.Romaji, m.Title.Native}, m.Synonyms...) {
		if v != "" && v != title {
			alt = append(alt, v)
		}
	}
	authors := []string{}
	for _, s := range m.Studios.Nodes {
		authors = append(authors, s.Name)
	}
	genres := m.Genres
	if genres == nil {
		genres = []string{}
	}
	fmtStr := convertRelationFormat(m.Format, m.CountryOfOrigin)
	totalChapters := m.Chapters
	if totalChapters == 0 {
		totalChapters = m.Episodes
	}
	cover := m.CoverImage.ExtraLarge
	if cover == "" {
		cover = m.CoverImage.Large
	}
	return domain.Novel{
		NovelID:           strconv.Itoa(m.ID),
		Title:             title,
		AlternativeTitles: alt,
		Description:       m.Description,
		CoverImage:        cover,
		Banner:            m.BannerImage,
		Genres:            genres,
		Status:            m.Status,
		TotalChapters:     totalChapters,
		AverageScore:      m.AverageScore,
		Popularity:        m.Popularity,
		Year:              m.SeasonYear,
		Authors:           authors,
		Format:            fmtStr,
		Country:           m.CountryOfOrigin,
		IsAdult:           m.IsAdult,
		Relations:         convertRelations(m.Relations.Edges),
	}
}

func novelFormatMatches(actual, requested string) bool {
	if requested == "" {
		return true
	}
	req := strings.ToUpper(strings.TrimSpace(requested))
	act := strings.ToUpper(strings.TrimSpace(actual))
	if req == act {
		return true
	}
	if (req == "NOVEL" || req == "WEB_NOVEL" || req == "LIGHT_NOVEL") &&
		(act == "NOVEL" || act == "WEB_NOVEL" || act == "LIGHT_NOVEL") {
		return true
	}
	return false
}

func (c *Client) NovelList(ctx context.Context, q domain.NovelQuery) (domain.Page[domain.Novel], error) {
	out := domain.Page[domain.Novel]{Items: []domain.Novel{}, Page: q.Page, Limit: q.Limit}
	sort := "SEARCH_MATCH"
	switch strings.ToLower(strings.TrimSpace(q.Sort)) {
	case "trending":
		sort = "TRENDING_DESC"
	case "recent":
		sort = "START_DATE_DESC"
	case "popularity":
		sort = "POPULARITY_DESC"
	case "score":
		sort = "SCORE_DESC"
	case "":
		if strings.TrimSpace(q.Keyword) == "" {
			sort = "POPULARITY_DESC"
		}
	}

	var formatIn []string
	countryOverride := q.Country

	reqFormat := strings.ToUpper(q.Format)
	if reqFormat == "MANHWA" {
		formatIn = []string{"MANGA", "ONE_SHOT"}
		if countryOverride == "" {
			countryOverride = "KR"
		}
	} else if reqFormat == "MANHUA" {
		formatIn = []string{"MANGA", "ONE_SHOT"}
		if countryOverride == "" {
			countryOverride = "CN"
		}
	} else if reqFormat == "MANGA" {
		formatIn = []string{"MANGA", "ONE_SHOT"}
		if countryOverride == "" {
			countryOverride = "JP"
		}
	} else if reqFormat == "NOVEL" || reqFormat == "WEB_NOVEL" || reqFormat == "LIGHT_NOVEL" {
		formatIn = []string{"NOVEL"}
	} else if len(q.Formats) > 0 {
		for _, f := range q.Formats {
			switch strings.ToUpper(f) {
			case "MANHWA", "MANHUA", "MANGA":
				formatIn = append(formatIn, "MANGA", "ONE_SHOT")
			case "NOVEL", "WEB_NOVEL", "LIGHT_NOVEL":
				formatIn = append(formatIn, "NOVEL")
			}
		}
	}

	rerankRelevance := q.Keyword != "" && q.Sort == "" && q.Page == 1
	if rerankRelevance {
		sort = "POPULARITY_DESC"
	}
	fetchLimit := q.Limit
	if rerankRelevance && fetchLimit < 30 {
		fetchLimit = q.Limit * 4
		if fetchLimit < 30 {
			fetchLimit = 30
		}
		if fetchLimit > 50 {
			fetchLimit = 50
		}
	}

	var varDefs []string
	var mediaArgs []string
	variables := map[string]any{
		"page":  q.Page,
		"limit": fetchLimit,
		"sort":  []string{sort},
	}
	varDefs = append(varDefs, "$page:Int", "$limit:Int", "$sort:[MediaSort]")

	if q.Keyword != "" {
		varDefs = append(varDefs, "$search:String")
		mediaArgs = append(mediaArgs, "search:$search")
		variables["search"] = q.Keyword
	}
	if len(q.Genres) > 0 {
		varDefs = append(varDefs, "$genres:[String]")
		mediaArgs = append(mediaArgs, "genre_in:$genres")
		variables["genres"] = q.Genres
	}
	if q.Status != "" {
		varDefs = append(varDefs, "$status:MediaStatus")
		mediaArgs = append(mediaArgs, "status:$status")
		variables["status"] = strings.ToUpper(q.Status)
	}
	if countryOverride != "" {
		varDefs = append(varDefs, "$country:CountryCode")
		mediaArgs = append(mediaArgs, "countryOfOrigin:$country")
		variables["country"] = strings.ToUpper(countryOverride)
	}

	mediaArgs = append(mediaArgs, "type:MANGA", "sort:$sort")
	if len(formatIn) > 0 {
		mediaArgs = append(mediaArgs, fmt.Sprintf("format_in:[%s]", strings.Join(formatIn, ",")))
	} else if q.Keyword == "" {
		mediaArgs = append(mediaArgs, "format_in:[NOVEL]")
	}
	if !q.IncludeAdult {
		mediaArgs = append(mediaArgs, "isAdult:false")
	}

	queryStr := fmt.Sprintf(`query(%s){Page(page:$page,perPage:$limit){pageInfo{total hasNextPage} media(%s){%s}}}`, strings.Join(varDefs, ","), strings.Join(mediaArgs, ","), fields)

	res, err := c.query(ctx, queryStr, variables, false)
	if err != nil {
		return out, err
	}
	if res.Data.Page == nil {
		return out, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	out.HasNextPage = res.Data.Page.PageInfo.HasNextPage
	if res.Data.Page.PageInfo.Total > 0 {
		out.Total = res.Data.Page.PageInfo.Total
	}
	for _, m := range res.Data.Page.Media {
		if m.ID <= 0 {
			return out, apperror.New(apperror.MetadataInvalidResponse, nil)
		}
		if len(q.Authors) > 0 {
			matched := false
			for _, reqAuthor := range q.Authors {
				reqLower := strings.ToLower(reqAuthor)
				for _, s := range m.Studios.Nodes {
					if strings.Contains(strings.ToLower(s.Name), reqLower) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				continue
			}
		}
		novelItem := convertNovel(m)
		if !novelFormatMatches(novelItem.Format, reqFormat) {
			continue
		}
		out.Items = append(out.Items, novelItem)
	}
	return out, nil
}

func (c *Client) NovelDetail(ctx context.Context, id string) (*domain.Novel, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return nil, apperror.New(apperror.InvalidAnimeID, err)
	}
	res, err := c.query(ctx, `query($id:Int){Media(id:$id,type:MANGA){`+fields+`}}`, map[string]any{"id": n}, true)
	if err != nil {
		return nil, err
	}
	if res.Data.Media == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	if res.Data.Media.ID != n {
		return nil, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	novel := convertNovel(*res.Data.Media)
	return &novel, nil
}

func convertMovie(m media) domain.Movie {
	title := m.Title.English
	if title == "" {
		title = m.Title.Romaji
	}
	if title == "" {
		title = m.Title.Native
	}
	alt := []string{}
	for _, v := range append([]string{m.Title.Romaji, m.Title.Native}, m.Synonyms...) {
		if v != "" && v != title {
			alt = append(alt, v)
		}
	}
	studios := []string{}
	for _, s := range m.Studios.Nodes {
		studios = append(studios, s.Name)
	}
	genres := m.Genres
	if genres == nil {
		genres = []string{}
	}
	duration := m.Duration
	if duration <= 0 {
		duration = 100
	}
	cover := m.CoverImage.ExtraLarge
	if cover == "" {
		cover = m.CoverImage.Large
	}
	return domain.Movie{
		MovieID:           strconv.Itoa(m.ID),
		Title:             title,
		AlternativeTitles: alt,
		Description:       m.Description,
		CoverImage:        cover,
		Banner:            m.BannerImage,
		Genres:            genres,
		Status:            m.Status,
		DurationMinutes:   duration,
		AverageScore:      m.AverageScore,
		Popularity:        m.Popularity,
		Year:              m.SeasonYear,
		Studios:           studios,
		Format:            "MOVIE",
		Country:           m.CountryOfOrigin,
		IsAdult:           m.IsAdult,
		Relations:         convertRelations(m.Relations.Edges),
	}
}

func (c *Client) MovieList(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error) {
	out := domain.Page[domain.Movie]{Items: []domain.Movie{}, Page: q.Page, Limit: q.Limit}
	sort := "SEARCH_MATCH"
	if q.Sort == "trending" {
		sort = "TRENDING_DESC"
	}
	if q.Sort == "recent" {
		sort = "START_DATE_DESC"
	}

	rerankRelevance := q.Keyword != "" && q.Sort == "" && q.Page == 1
	if rerankRelevance {
		sort = "POPULARITY_DESC"
	}
	fetchLimit := q.Limit
	if rerankRelevance && fetchLimit < 30 {
		fetchLimit = q.Limit * 4
		if fetchLimit < 30 {
			fetchLimit = 30
		}
		if fetchLimit > 50 {
			fetchLimit = 50
		}
	}

	var varDefs []string
	var mediaArgs []string
	variables := map[string]any{
		"page":  q.Page,
		"limit": fetchLimit,
		"sort":  []string{sort},
	}
	varDefs = append(varDefs, "$page:Int", "$limit:Int", "$sort:[MediaSort]")

	if q.Keyword != "" {
		varDefs = append(varDefs, "$search:String")
		mediaArgs = append(mediaArgs, "search:$search")
		variables["search"] = q.Keyword
	}
	if len(q.Genres) > 0 {
		varDefs = append(varDefs, "$genres:[String]")
		mediaArgs = append(mediaArgs, "genre_in:$genres")
		variables["genres"] = q.Genres
	}
	if q.Status != "" {
		varDefs = append(varDefs, "$status:MediaStatus")
		mediaArgs = append(mediaArgs, "status:$status")
		variables["status"] = strings.ToUpper(q.Status)
	}
	if q.Country != "" {
		varDefs = append(varDefs, "$country:CountryCode")
		mediaArgs = append(mediaArgs, "countryOfOrigin:$country")
		variables["country"] = strings.ToUpper(q.Country)
	}

	mediaArgs = append(mediaArgs, "type:ANIME", "format_in:[MOVIE]", "sort:$sort")
	if !q.IncludeAdult {
		mediaArgs = append(mediaArgs, "isAdult:false")
	}

	queryStr := fmt.Sprintf(`query(%s){Page(page:$page,perPage:$limit){pageInfo{hasNextPage} media(%s){%s}}}`, strings.Join(varDefs, ","), strings.Join(mediaArgs, ","), fields)

	res, err := c.query(ctx, queryStr, variables, false)
	if err != nil {
		return out, err
	}
	if res.Data.Page == nil {
		return out, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	out.HasNextPage = res.Data.Page.PageInfo.HasNextPage
	for _, m := range res.Data.Page.Media {
		if m.ID <= 0 {
			return out, apperror.New(apperror.MetadataInvalidResponse, nil)
		}
		if len(q.Studios) > 0 {
			matched := false
			for _, reqStudio := range q.Studios {
				reqLower := strings.ToLower(reqStudio)
				for _, s := range m.Studios.Nodes {
					if strings.Contains(strings.ToLower(s.Name), reqLower) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				continue
			}
		}
		out.Items = append(out.Items, convertMovie(m))
	}
	return out, nil
}

func (c *Client) MovieDetail(ctx context.Context, id string) (*domain.Movie, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return nil, apperror.New(apperror.InvalidAnimeID, err)
	}
	res, err := c.query(ctx, `query($id:Int){Media(id:$id,type:ANIME){`+fields+`}}`, map[string]any{"id": n}, true)
	if err != nil {
		return nil, err
	}
	if res.Data.Media == nil {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	if res.Data.Media.ID != n {
		return nil, apperror.New(apperror.MetadataInvalidResponse, nil)
	}
	movie := convertMovie(*res.Data.Media)
	return &movie, nil
}

func (c *Client) Studios(ctx context.Context, q domain.StudioQuery) (domain.Page[domain.Studio], error) {
	out := domain.Page[domain.Studio]{
		Page:  q.Page,
		Limit: q.Limit,
		Items: []domain.Studio{},
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	out.Page = q.Page
	out.Limit = q.Limit

	var queryStr string
	variables := map[string]any{
		"page":  q.Page,
		"limit": q.Limit,
	}
	if q.Keyword != "" {
		queryStr = `query($search:String,$page:Int,$limit:Int){Page(page:$page,perPage:$limit){pageInfo{hasNextPage total lastPage} studios(search:$search,sort:SEARCH_MATCH){id name isAnimationStudio media(sort:POPULARITY_DESC){pageInfo{total}}}}}`
		variables["search"] = q.Keyword
	} else {
		queryStr = `query($page:Int,$limit:Int){Page(page:$page,perPage:$limit){pageInfo{hasNextPage total lastPage} studios(sort:FAVOURITES_DESC){id name isAnimationStudio media(sort:POPULARITY_DESC){pageInfo{total}}}}}`
	}

	res, err := c.query(ctx, queryStr, variables, false)
	if err != nil {
		return out, err
	}
	if res.Data == nil || res.Data.Page == nil {
		return out, nil
	}

	out.HasNextPage = res.Data.Page.PageInfo.HasNextPage
	out.Total = res.Data.Page.PageInfo.Total
	out.TotalPages = res.Data.Page.PageInfo.LastPage
	for _, s := range res.Data.Page.Studios {
		if s.ID <= 0 {
			continue
		}
		out.Items = append(out.Items, domain.Studio{
			ID:                s.ID,
			Name:              s.Name,
			IsAnimationStudio: s.IsAnimationStudio,
			TotalAnime:        s.Media.PageInfo.Total,
		})
	}
	return out, nil
}
