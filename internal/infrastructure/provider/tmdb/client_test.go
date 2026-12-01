package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

func TestTMDBClientListAndDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/genre/movie/list":
			_, _ = w.Write([]byte(`{"genres":[{"id":28,"name":"Aksi"},{"id":18,"name":"Drama"},{"id":53,"name":"Cerita Seru"}]}`))
		case "/discover/movie":
			q := r.URL.Query()
			if q.Get("with_origin_country") == "ID" {
				_, _ = w.Write([]byte(`{
					"page": 1,
					"total_pages": 10,
					"total_results": 200,
					"results": [{
						"id": 94329,
						"title": "Serbuan Maut",
						"original_title": "The Raid",
						"original_language": "id",
						"overview": "Tim SWAT menyerbu gedung.",
						"poster_path": "/raid.jpg",
						"backdrop_path": "/raid-bg.jpg",
						"release_date": "2012-03-23",
						"vote_average": 7.45,
						"popularity": 88.2,
						"adult": false,
						"genre_ids": [28, 53]
					}]
				}`))
				return
			}
			_, _ = w.Write([]byte(`{"page":1,"total_pages":1,"total_results":0,"results":[]}`))
		case "/movie/496243":
			if r.URL.Query().Get("language") == "id-ID" {
				_, _ = w.Write([]byte(`{
					"id": 496243,
					"imdb_id": "tt6751668",
					"title": "Parasite",
					"original_title": "기생충",
					"original_language": "ko",
					"overview": "",
					"poster_path": "/parasite.jpg",
					"backdrop_path": "/parasite-bg.jpg",
					"release_date": "2019-05-30",
					"runtime": 133,
					"status": "Released",
					"vote_average": 8.5,
					"popularity": 120.4,
					"adult": false,
					"genres": [{"id": 18, "name": "Drama"}, {"id": 53, "name": "Cerita Seru"}],
					"production_companies": [{"name": "Barunson E&A"}],
					"production_countries": [{"iso_3166_1": "KR"}],
					"videos": {"results": []}
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": 496243,
				"overview": "All unemployed, Ki-taek's family takes peculiar interest in the wealthy Parks.",
				"videos": {"results": [{"key": "5xH0HfJHsaY", "site": "YouTube", "type": "Trailer", "official": true}]}
			}`))
		case "/movie/999999":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key", 5*time.Second)
	c.SetHTTPClient(srv.Client())

	page, err := c.List(context.Background(), domain.MoviegatQuery{
		Region: "id",
		Genres: []string{"Action"},
		Page:   1,
		Limit:  20,
	})
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].MovieID != "94329" {
		t.Fatalf("unexpected items: %+v", page.Items)
	}
	if page.Items[0].Title != "Serbuan Maut" || page.Items[0].Year != 2012 || page.Items[0].AverageScore != 75 {
		t.Fatalf("unexpected mapped item: %+v", page.Items[0])
	}
	if !strings.HasPrefix(page.Items[0].CoverImage, imagePosterPrefix) {
		t.Fatalf("expected full poster URL, got %s", page.Items[0].CoverImage)
	}

	detail, err := c.Detail(context.Background(), "496243")
	if err != nil {
		t.Fatalf("Detail failed: %v", err)
	}
	if detail.IMDBID != "tt6751668" || detail.DurationMinutes != 133 || detail.Country != "KR" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.Description == "" {
		t.Fatalf("expected en-US fallback overview")
	}
	if detail.TrailerURL != "https://www.youtube.com/watch?v=5xH0HfJHsaY" {
		t.Fatalf("expected YouTube trailer fallback, got %q", detail.TrailerURL)
	}

	_, err = c.Detail(context.Background(), "999999")
	if apperror.Map(err).Code != apperror.DataNotFound {
		t.Fatalf("expected DNF on 404, got %v", err)
	}
}

func TestTMDBClient_DoesNotLeakAPIKeyOnTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	secretKey := "super-secret-tmdb-key-987654"
	c := New(closedURL, secretKey, time.Second)
	c.SetHTTPClient(&http.Client{Timeout: time.Second})

	_, err := c.Detail(context.Background(), "496243")
	if err == nil {
		t.Fatal("expected transport error against closed server")
	}
	if strings.Contains(err.Error(), secretKey) {
		t.Fatalf("TMDB error leaked api_key: %v", err)
	}
}

func TestTMDBClient_KDramaExcludesVarietyAndEnrichesNonLatinTitles(t *testing.T) {
	var sawWithoutGenres string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		lang := r.URL.Query().Get("language")
		switch r.URL.Path {
		case "/discover/tv":
			if lang == "id-ID" {
				sawWithoutGenres = r.URL.Query().Get("without_genres")
				_, _ = w.Write([]byte(`{
					"page": 1, "total_pages": 5, "total_results": 100,
					"results": [{
						"id": 215720,
						"name": "눈물의 여왕",
						"original_name": "눈물의 여왕",
						"original_language": "ko",
						"overview": "Sinopsis Indonesia Queen of Tears.",
						"first_air_date": "2024-03-09",
						"origin_country": ["KR"],
						"genre_ids": [18]
					}]
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"page": 1, "total_pages": 5, "total_results": 100,
				"results": [{
					"id": 215720,
					"name": "Queen of Tears",
					"original_name": "눈물의 여왕"
				}]
			}`))
		case "/tv/215720":
			if lang == "id-ID" {
				_, _ = w.Write([]byte(`{
					"id": 215720,
					"name": "눈물의 여왕",
					"original_name": "눈물의 여왕",
					"original_language": "ko",
					"overview": "Sinopsis Indonesia Queen of Tears.",
					"first_air_date": "2024-03-09",
					"number_of_seasons": 1,
					"number_of_episodes": 16,
					"origin_country": ["KR"],
					"genres": [{"id": 18, "name": "Drama"}],
					"videos": {"results": [{"key": "abc123", "site": "YouTube", "type": "Trailer", "official": true}]}
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": 215720,
				"name": "Queen of Tears",
				"original_name": "눈물의 여왕"
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key", 5*time.Second)
	c.SetHTTPClient(srv.Client())

	page, err := c.List(context.Background(), domain.MoviegatQuery{MediaType: "tv", Region: "kdrama", Page: 1, Limit: 20})
	if err != nil {
		t.Fatalf("List kdrama failed: %v", err)
	}
	if sawWithoutGenres != "10764,10767,10763,10762" {
		t.Fatalf("expected without_genres=10764,10767,10763,10762, got %q", sawWithoutGenres)
	}
	if len(page.Items) != 1 || page.Items[0].Title != "Queen of Tears" || page.Items[0].OriginalTitle != "눈물의 여왕" {
		t.Fatalf("expected English list title with Hangul originalTitle, got %+v", page.Items)
	}
	if page.Items[0].Description != "Sinopsis Indonesia Queen of Tears." {
		t.Fatalf("expected Indonesian overview preserved, got %q", page.Items[0].Description)
	}

	detail, err := c.DetailTV(context.Background(), "215720")
	if err != nil {
		t.Fatalf("DetailTV failed: %v", err)
	}
	if detail.Title != "Queen of Tears" || detail.OriginalTitle != "눈물의 여왕" {
		t.Fatalf("expected DetailTV title=Queen of Tears orig=눈물의 여왕, got title=%q orig=%q", detail.Title, detail.OriginalTitle)
	}
}
