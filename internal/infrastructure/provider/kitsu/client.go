package kitsu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"micro_anime/internal/domain"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxKitsuResponseBytes = 4 << 20 // 4 MB

type KitsuAnime struct {
	ID           string
	Title        string
	EpisodeCount int
	StartDate    string
}

type Client struct {
	endpoint string
	http     *http.Client
}

func New(endpoint string, timeout time.Duration) *Client {
	if endpoint == "" {
		endpoint = "https://kitsu.io"
	}
	endpoint = strings.TrimRight(endpoint, "/")
	return &Client{
		endpoint: endpoint,
		http: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: (&net.Dialer{
					Timeout:   5 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				MaxIdleConns:          50,
				MaxIdleConnsPerHost:   10,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: timeout,
			},
		},
	}
}

type kitsuAnimeResponse struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			CanonicalTitle *string `json:"canonicalTitle"`
			EpisodeCount   *int    `json:"episodeCount"`
			StartDate      *string `json:"startDate"`
		} `json:"attributes"`
	} `json:"data"`
}

type kitsuEpisodeResponse struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			Number         *int    `json:"number"`
			CanonicalTitle *string `json:"canonicalTitle"`
			Length         *int    `json:"length"`
			Airdate        *string `json:"airdate"`
			Thumbnail      *struct {
				Original *string `json:"original"`
				Large    *string `json:"large"`
				Medium   *string `json:"medium"`
			} `json:"thumbnail"`
		} `json:"attributes"`
	} `json:"data"`
	Links struct {
		Next *string `json:"next"`
	} `json:"links"`
}

func (c *Client) SearchAnime(ctx context.Context, title string) ([]KitsuAnime, error) {
	if strings.TrimSpace(title) == "" {
		return nil, nil
	}
	u := fmt.Sprintf("%s/api/edge/anime?filter[text]=%s&page[limit]=10", c.endpoint, url.QueryEscape(title))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.api+json")
	req.Header.Set("User-Agent", "micro_anime/1.0 (Mozilla/5.0 compatible)")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kitsu search status %d", resp.StatusCode)
	}

	var parsed kitsuAnimeResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxKitsuResponseBytes)).Decode(&parsed); err != nil {
		return nil, err
	}

	out := make([]KitsuAnime, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		title := ""
		if item.Attributes.CanonicalTitle != nil {
			title = *item.Attributes.CanonicalTitle
		}
		epCount := 0
		if item.Attributes.EpisodeCount != nil {
			epCount = *item.Attributes.EpisodeCount
		}
		startDate := ""
		if item.Attributes.StartDate != nil {
			startDate = *item.Attributes.StartDate
		}
		out = append(out, KitsuAnime{
			ID:           item.ID,
			Title:        title,
			EpisodeCount: epCount,
			StartDate:    startDate,
		})
	}
	return out, nil
}

func (c *Client) Episodes(ctx context.Context, animeID, kitsuID string) ([]domain.Episode, error) {
	var out []domain.Episode
	offset := 0
	limit := 20

	for {
		u := fmt.Sprintf("%s/api/edge/anime/%s/episodes?page[limit]=%d&page[offset]=%d", c.endpoint, kitsuID, limit, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.api+json")
		req.Header.Set("User-Agent", "micro_anime/1.0 (Mozilla/5.0 compatible)")

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("kitsu episodes status %d", resp.StatusCode)
		}

		var parsed kitsuEpisodeResponse
		err = json.NewDecoder(io.LimitReader(resp.Body, maxKitsuResponseBytes)).Decode(&parsed)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}

		if len(parsed.Data) == 0 {
			break
		}

		for _, item := range parsed.Data {
			if item.Attributes.Number == nil || *item.Attributes.Number <= 0 {
				continue
			}
			num := *item.Attributes.Number
			thumb := ""
			if item.Attributes.Thumbnail != nil {
				if item.Attributes.Thumbnail.Original != nil && *item.Attributes.Thumbnail.Original != "" {
					thumb = *item.Attributes.Thumbnail.Original
				} else if item.Attributes.Thumbnail.Large != nil && *item.Attributes.Thumbnail.Large != "" {
					thumb = *item.Attributes.Thumbnail.Large
				} else if item.Attributes.Thumbnail.Medium != nil {
					thumb = *item.Attributes.Thumbnail.Medium
				}
			}
			title := ""
			if item.Attributes.CanonicalTitle != nil && *item.Attributes.CanonicalTitle != "" {
				title = *item.Attributes.CanonicalTitle
			} else {
				title = fmt.Sprintf("Episode %d", num)
			}
			durSec := 0
			if item.Attributes.Length != nil {
				durSec = *item.Attributes.Length * 60
			}
			airdate := ""
			if item.Attributes.Airdate != nil {
				airdate = *item.Attributes.Airdate
			}

			out = append(out, domain.Episode{
				AnimeID:         animeID,
				Episode:         num,
				Title:           title,
				Thumbnail:       thumb,
				Site:            "Kitsu",
				ExternalURL:     "",
				DurationSeconds: durSec,
				AiredAt:         airdate,
			})
		}

		hasNext := parsed.Links.Next != nil && *parsed.Links.Next != ""
		if len(parsed.Data) < limit || !hasNext || len(out) >= 2000 {
			break
		}
		offset += limit
	}

	return out, nil
}

func (c *Client) FindEpisodes(ctx context.Context, animeID string, titles []string, totalEpisodes int, year int) ([]domain.Episode, error) {
	var candidates []KitsuAnime
	seenCandidates := map[string]bool{}

	var allSearchTitles []string
	seenTitles := map[string]bool{}
	addSearchTitle := func(s string) {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seenTitles[k] {
			return
		}
		seenTitles[k] = true
		allSearchTitles = append(allSearchTitles, s)
	}
	for _, t := range titles {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		addSearchTitle(t)
		if idx := strings.Index(t, " -"); idx > 0 {
			addSearchTitle(t[:idx])
		}
		if idx := strings.Index(t, ":"); idx > 0 {
			addSearchTitle(t[:idx])
		}
	}

	foundExact := false
	for _, title := range allSearchTitles {
		if ctx.Err() != nil {
			break
		}
		animes, err := c.SearchAnime(ctx, title)
		if err != nil {
			continue
		}
		for _, a := range animes {
			if !seenCandidates[a.ID] {
				seenCandidates[a.ID] = true
				candidates = append(candidates, a)
			}
			if totalEpisodes > 0 && a.EpisodeCount == totalEpisodes && (strings.EqualFold(a.Title, title) || (year > 0 && strings.HasPrefix(a.StartDate, strconv.Itoa(year)))) {
				foundExact = true
			}
		}
		if foundExact {
			break
		}
	}

	// Pick best matching candidate across all gathered titles
	var bestCandidate *KitsuAnime
	for i, a := range candidates {
		// Exact match on totalEpisodes is highest priority
		if totalEpisodes > 0 && a.EpisodeCount == totalEpisodes {
			bestCandidate = &candidates[i]
			break
		}
	}
	if bestCandidate == nil {
		// Exact title match (e.g. "One Piece" == "One Piece")
		for i, a := range candidates {
			for _, st := range allSearchTitles {
				if strings.EqualFold(a.Title, st) {
					bestCandidate = &candidates[i]
					break
				}
			}
			if bestCandidate != nil {
				break
			}
		}
	}
	if bestCandidate == nil {
		for i, a := range candidates {
			// Year match with positive episode count
			if year > 0 && strings.HasPrefix(a.StartDate, strconv.Itoa(year)) {
				if totalEpisodes > 1 && a.EpisodeCount <= 1 {
					continue
				}
				bestCandidate = &candidates[i]
				break
			}
		}
	}
	if bestCandidate == nil && len(candidates) > 0 {
		for i, a := range candidates {
			if totalEpisodes > 1 && a.EpisodeCount <= 1 {
				continue
			}
			if a.EpisodeCount > 0 {
				bestCandidate = &candidates[i]
				break
			}
		}
	}

	if bestCandidate != nil {
		eps, err := c.Episodes(ctx, animeID, bestCandidate.ID)
		if err == nil && len(eps) > 0 {
			return eps, nil
		}
	}
	return nil, nil
}
