package anilist

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMetadataAndFailures(t *testing.T) {
	cases := []struct {
		body   string
		status int
		want   apperror.Code
	}{
		{`{"data":{"Media":{"id":20,"title":{"romaji":"Naruto"},"streamingEpisodes":[{"title":"Episode 1 - Start","site":"licensed","url":"https://example.org/watch"}]}}}`, 200, "00"},
		{`{"data":{"Media":null}}`, 200, "DNF"}, {`{broken`, 200, "MP3"}, {`{"errors":[{"message":"private"}]}`, 200, "MP2"}, {`{}`, 503, "MP2"}, {`{}`, 200, "MP3"},
		{`{"errors":[{"message":"Not Found.","status":404}],"data":{"Media":null}}`, 404, "DNF"},
	}
	for _, tc := range cases {
		t.Run(string(tc.want)+tc.body[:2], func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" {
					t.Error("method")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer s.Close()
			p := New(s.URL, time.Second)
			a, err := p.Detail(context.Background(), "20")
			if apperror.Map(err).Code != tc.want {
				t.Fatalf("%v", err)
			}
			if err == nil && (a.AnimeID != "20" || a.Title != "Naruto") {
				t.Fatal(a)
			}
		})
	}
}
func TestListEpisodesCancellation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Page":{"pageInfo":{"hasNextPage":true},"media":[{"id":20,"title":{"english":"Naruto"}}]},"Media":{"id":20,"streamingEpisodes":[{"title":"Episode 3 - Home","url":"https://example.org/3"},{"title":"Special"}]}}}`))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	list, err := p.List(context.Background(), domain.ListQuery{Page: 1, Limit: 20})
	if err != nil || len(list.Items) != 1 || !list.HasNextPage {
		t.Fatal(list, err)
	}
	eps, err := p.Episodes(context.Background(), "20")
	if err != nil || len(eps) != 1 || eps[0].Episode != 3 {
		t.Fatal(eps, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = p.Detail(ctx, "20")
	if apperror.Map(err).Code != "MP1" {
		t.Fatal(err)
	}
}

func TestMediaRelationsAndIsAdult(t *testing.T) {
	mockJSON := `{
		"data": {
			"Media": {
				"id": 20,
				"isAdult": false,
				"title": {"romaji": "Naruto", "english": "Naruto"},
				"relations": {
					"edges": [
						{
							"relationType": "ADAPTATION",
							"node": {
								"id": 30011,
								"type": "MANGA",
								"title": {"romaji": "NARUTO", "english": "Naruto"}
							}
						}
					]
				}
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	anime, err := p.Detail(context.Background(), "20")
	if err != nil {
		t.Fatal(err)
	}
	if anime.IsAdult {
		t.Fatal("expected isAdult to be false")
	}
	if len(anime.Relations) != 1 {
		t.Fatalf("expected 1 relation, got %d", len(anime.Relations))
	}
	if anime.Relations[0].Type != "MANGA" || anime.Relations[0].ID != 30011 || anime.Relations[0].Role != "ADAPTATION" {
		t.Fatalf("unexpected relation: %+v", anime.Relations[0])
	}
}

func TestNovelListFormatFiltering(t *testing.T) {
	mockJSON := `{
		"data": {
			"Page": {
				"pageInfo": {"hasNextPage": false},
				"media": [
					{
						"id": 105398,
						"format": "MANGA",
						"countryOfOrigin": "KR",
						"title": {"english": "Solo Leveling"}
					},
					{
						"id": 30011,
						"format": "MANGA",
						"countryOfOrigin": "JP",
						"title": {"english": "Naruto"}
					},
					{
						"id": 51479,
						"format": "NOVEL",
						"countryOfOrigin": "JP",
						"title": {"english": "Sword Art Online"}
					}
				]
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)

	// Test MANHWA filter
	manhwaPage, err := p.NovelList(context.Background(), domain.NovelQuery{Format: "MANHWA", Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(manhwaPage.Items) != 1 || manhwaPage.Items[0].Format != "MANHWA" {
		t.Fatalf("expected 1 manhwa item, got: %+v", manhwaPage.Items)
	}

	// Test MANGA filter
	mangaPage, err := p.NovelList(context.Background(), domain.NovelQuery{Format: "MANGA", Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(mangaPage.Items) != 1 || mangaPage.Items[0].Format != "MANGA" {
		t.Fatalf("expected 1 manga item, got: %+v", mangaPage.Items)
	}

	// Test NOVEL filter
	novelPage, err := p.NovelList(context.Background(), domain.NovelQuery{Format: "NOVEL", Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(novelPage.Items) != 1 || novelPage.Items[0].Format != "NOVEL" {
		t.Fatalf("expected 1 novel item, got: %+v", novelPage.Items)
	}
}

func TestEnrichedMediaRelationsAndDuration(t *testing.T) {
	mockJSON := `{
		"data": {
			"Media": {
				"id": 151807,
				"duration": 24,
				"episodes": 12,
				"title": {"english": "Solo Leveling"},
				"relations": {
					"edges": [
						{
							"relationType": "ADAPTATION",
							"node": {
								"id": 105398,
								"type": "MANGA",
								"format": "MANGA",
								"countryOfOrigin": "KR",
								"status": "FINISHED",
								"chapters": 201,
								"coverImage": {"large": "https://example.com/cover105398.jpg"},
								"title": {"english": "Solo Leveling"}
							}
						},
						{
							"relationType": "SEQUEL",
							"node": {
								"id": 176496,
								"type": "ANIME",
								"format": "TV",
								"status": "FINISHED",
								"episodes": 13,
								"coverImage": {"large": "https://example.com/cover176496.jpg"},
								"title": {"english": "Solo Leveling Season 2"}
							}
						}
					]
				}
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	anime, err := p.Detail(context.Background(), "151807")
	if err != nil {
		t.Fatal(err)
	}
	if anime.Duration != 24 {
		t.Errorf("expected anime duration 24, got %d", anime.Duration)
	}
	if len(anime.Relations) != 2 {
		t.Fatalf("expected 2 relations, got %d", len(anime.Relations))
	}
	mangaRel := anime.Relations[0]
	if mangaRel.Format != "MANHWA" {
		t.Errorf("expected format MANHWA for Korean manga, got %s", mangaRel.Format)
	}
	if mangaRel.CoverImage != "https://example.com/cover105398.jpg" {
		t.Errorf("expected coverImage, got %s", mangaRel.CoverImage)
	}
	if mangaRel.TotalChapters != 201 {
		t.Errorf("expected totalChapters 201, got %d", mangaRel.TotalChapters)
	}

	animeRel := anime.Relations[1]
	if animeRel.TotalEpisodes != 13 {
		t.Errorf("expected totalEpisodes 13, got %d", animeRel.TotalEpisodes)
	}
	if animeRel.CoverImage != "https://example.com/cover176496.jpg" {
		t.Errorf("expected coverImage, got %s", animeRel.CoverImage)
	}
}

func TestNovelDetailChapters(t *testing.T) {
	mockJSON := `{
		"data": {
			"Media": {
				"id": 105398,
				"title": {"english": "Solo Leveling"},
				"format": "MANGA",
				"countryOfOrigin": "KR",
				"episodes": null,
				"chapters": 201
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	novel, err := p.NovelDetail(context.Background(), "105398")
	if err != nil {
		t.Fatal(err)
	}
	if novel.TotalChapters != 201 {
		t.Errorf("expected totalChapters 201, got %d", novel.TotalChapters)
	}
}

func TestEpisodeDurationSeconds(t *testing.T) {
	mockJSON := `{
		"data": {
			"Media": {
				"id": 20,
				"duration": 24,
				"streamingEpisodes": [
					{"title": "Episode 1 - Start", "url": "https://example.com/1", "site": "CR"}
				]
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	eps, err := p.Episodes(context.Background(), "20")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 {
		t.Fatalf("expected 1 episode, got %d", len(eps))
	}
	if eps[0].DurationSeconds != 1440 {
		t.Errorf("expected durationSeconds 1440, got %d", eps[0].DurationSeconds)
	}
}

func TestOngoingTotalEpisodesAndExtraLargeCover(t *testing.T) {
	mockJSON := `{
		"data": {
			"Media": {
				"id": 21,
				"title": {"english": "One Piece"},
				"episodes": null,
				"nextAiringEpisode": {
					"episode": 1123,
					"airingAt": 1700000000
				},
				"coverImage": {
					"extraLarge": "https://example.com/onepiece-extralarge.jpg",
					"large": "https://example.com/onepiece-large.jpg"
				}
			}
		}
	}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer s.Close()
	p := New(s.URL, time.Second)
	anime, err := p.Detail(context.Background(), "21")
	if err != nil {
		t.Fatal(err)
	}
	if anime.TotalEpisodes != 1122 {
		t.Errorf("expected ongoing episodes 1122, got %d", anime.TotalEpisodes)
	}
	if anime.CoverImage != "https://example.com/onepiece-extralarge.jpg" {
		t.Errorf("expected extraLarge cover, got %s", anime.CoverImage)
	}
}

func TestSearchPaginationEstimatesAndOutOfBounds(t *testing.T) {
	// 1. Out-of-bounds empty page (page > 1) must not return fabricated total/totalPages and must mark totalIsEstimate=true
	emptyOOB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Page":{"pageInfo":{"hasNextPage":false,"total":48,"lastPage":3},"media":[]}}}`))
	}))
	defer emptyOOB.Close()
	p := New(emptyOOB.URL, time.Second)
	res, err := p.List(context.Background(), domain.ListQuery{Keyword: "solo leveling", Page: 3, Limit: 24})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 || res.Total != 0 || res.TotalPages != 0 || !res.TotalIsEstimate || res.HasNextPage {
		t.Fatalf("expected clean empty OOB response, got: %+v", res)
	}

	// 2. Page 1 with hasNextPage=true must mark totalIsEstimate=true
	hasNext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Page":{"pageInfo":{"hasNextPage":true,"total":5000,"lastPage":208},"media":[{"id":20,"title":{"english":"Naruto"}}]}}}`))
	}))
	defer hasNext.Close()
	p2 := New(hasNext.URL, time.Second)
	res2, err := p2.List(context.Background(), domain.ListQuery{Keyword: "naruto", Page: 1, Limit: 24})
	if err != nil {
		t.Fatal(err)
	}
	if !res2.TotalIsEstimate || !res2.HasNextPage {
		t.Fatalf("expected totalIsEstimate=true when hasNextPage=true, got: %+v", res2)
	}

	// 3. Final page with items returns exact total and totalIsEstimate=false
	exactLast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"Page":{"pageInfo":{"hasNextPage":false,"total":4,"lastPage":1},"media":[{"id":151807,"title":{"english":"Solo Leveling"}},{"id":176496,"title":{"english":"Solo Leveling S2"}}]}}}`))
	}))
	defer exactLast.Close()
	p3 := New(exactLast.URL, time.Second)
	res3, err := p3.List(context.Background(), domain.ListQuery{Keyword: "solo leveling", Page: 1, Limit: 24})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Total != 2 || res3.TotalPages != 1 || res3.TotalIsEstimate {
		t.Fatalf("expected exact final page count, got: %+v", res3)
	}
}
