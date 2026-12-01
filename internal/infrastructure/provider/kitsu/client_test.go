package kitsu

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKitsuSearchAndEpisodes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/edge/anime", func(w http.ResponseWriter, r *http.Request) {
		text := r.URL.Query().Get("filter[text]")
		if text != "Solo Leveling" {
			t.Errorf("expected filter[text]=Solo Leveling, got %s", text)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write([]byte(`{
			"data": [
				{
					"id": "46231",
					"attributes": {
						"canonicalTitle": "Ore Dake Level Up na Ken",
						"episodeCount": 12,
						"startDate": "2024-01-06"
					}
				}
			]
		}`))
	})

	mux.HandleFunc("/api/edge/anime/46231/episodes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write([]byte(`{
			"data": [
				{
					"id": "331986",
					"attributes": {
						"number": 1,
						"canonicalTitle": "I'm Used to It.",
						"length": 24,
						"airdate": "2024-01-06",
						"thumbnail": {
							"original": "https://example.com/ep1.jpg"
						}
					}
				},
				{
					"id": "331987",
					"attributes": {
						"number": 2,
						"canonicalTitle": "If I Had One More Chance",
						"length": 24,
						"airdate": "2024-01-13",
						"thumbnail": {
							"original": "https://example.com/ep2.jpg"
						}
					}
				}
			]
		}`))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	client := New(server.URL, 2*time.Second)

	results, err := client.SearchAnime(context.Background(), "Solo Leveling")
	if err != nil {
		t.Fatalf("SearchAnime error: %v", err)
	}
	if len(results) != 1 || results[0].ID != "46231" || results[0].EpisodeCount != 12 {
		t.Fatalf("unexpected search results: %+v", results)
	}

	eps, err := client.Episodes(context.Background(), "151807", "46231")
	if err != nil {
		t.Fatalf("Episodes error: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("expected 2 episodes, got %d", len(eps))
	}
	if eps[0].Episode != 1 || eps[0].Title != "I'm Used to It." || eps[0].DurationSeconds != 1440 || eps[0].AiredAt != "2024-01-06" {
		t.Errorf("unexpected episode 1: %+v", eps[0])
	}
	if eps[0].Site != "Kitsu" || eps[0].AnimeID != "151807" {
		t.Errorf("unexpected episode metadata: %+v", eps[0])
	}
}

func TestLiveKitsuDirect(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live kitsu test in short mode")
	}
	c := New("https://kitsu.io", 10*time.Second)
	animes, err := c.SearchAnime(context.Background(), "Solo Leveling")
	if err != nil {
		t.Skipf("skipping live kitsu test due to network: %v", err)
	}
	if len(animes) == 0 {
		t.Skip("no search results from kitsu")
	}
	eps, err := c.FindEpisodes(context.Background(), "151807", []string{"Solo Leveling", "Ore dake Level Up na Ken"}, 12, 2024)
	if err != nil {
		t.Skipf("skipping live kitsu episodes due to network: %v", err)
	}
	if len(eps) != 12 {
		t.Fatalf("expected 12 episodes, got %d", len(eps))
	}
}
