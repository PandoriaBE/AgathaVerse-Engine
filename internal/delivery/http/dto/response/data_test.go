package response_test

import (
	"micro_anime/internal/delivery/http/dto/response"
	"micro_anime/internal/domain"
	"testing"
)

func TestDataMappingEnrichedFields(t *testing.T) {
	animeDomain := domain.Anime{
		AnimeID:       "151807",
		Title:         "Solo Leveling",
		Duration:      24,
		TotalEpisodes: 12,
		Relations: []domain.MediaRelation{
			{
				Type:          "MANGA",
				ID:            105398,
				Title:         "Solo Leveling",
				Role:          "ADAPTATION",
				CoverImage:    "https://example.com/cover.jpg",
				Format:        "MANHWA",
				Status:        "FINISHED",
				TotalEpisodes: 0,
				TotalChapters: 201,
			},
		},
	}

	res := response.Data(animeDomain).(response.Anime)
	if res.Duration != 24 {
		t.Fatalf("expected duration 24, got %d", res.Duration)
	}
	if len(res.Relations) != 1 {
		t.Fatalf("expected 1 relation, got %d", len(res.Relations))
	}
	rel := res.Relations[0]
	if rel.CoverImage != "https://pandoria.web.id/images/media/105398/cover.jpg" {
		t.Errorf("expected coverImage, got %s", rel.CoverImage)
	}
	if rel.Format != "MANHWA" {
		t.Errorf("expected format MANHWA, got %s", rel.Format)
	}
	if rel.Status != "FINISHED" {
		t.Errorf("expected status FINISHED, got %s", rel.Status)
	}
	if rel.TotalChapters != 201 {
		t.Errorf("expected totalChapters 201, got %d", rel.TotalChapters)
	}

	epDomain := domain.Episode{
		AnimeID:         "151807",
		Episode:         1,
		Title:           "Episode 1",
		DurationSeconds: 1440,
		AiredAt:         "2024-01-06",
	}

	epRes := response.Data(epDomain).(response.Episode)
	if epRes.DurationSeconds != 1440 {
		t.Errorf("expected durationSeconds 1440, got %d", epRes.DurationSeconds)
	}
	if epRes.AiredAt != "2024-01-06" {
		t.Errorf("expected airedAt 2024-01-06, got %s", epRes.AiredAt)
	}
}

func TestWrappedImageURLs(t *testing.T) {
	response.SetImageBaseURL("https://agstudio.web.id")

	animeDomain := domain.Anime{
		AnimeID:    "151807",
		CoverImage: "https://s4.anilist.co/file/cover.png",
		Banner:     "https://s4.anilist.co/file/banner.jpg",
		Relations: []domain.MediaRelation{
			{ID: 105398, CoverImage: "https://s4.anilist.co/file/manga.jpg"},
		},
	}
	res := response.Data(animeDomain).(response.Anime)
	if res.CoverImage != "https://agstudio.web.id/images/anime/151807/cover.jpg" {
		t.Errorf("expected wrapped cover, got %s", res.CoverImage)
	}
	if res.Banner != "https://agstudio.web.id/images/anime/151807/banner.jpg" {
		t.Errorf("expected wrapped banner, got %s", res.Banner)
	}
	if res.Relations[0].CoverImage != "https://agstudio.web.id/images/media/105398/cover.jpg" {
		t.Errorf("expected wrapped relation cover, got %s", res.Relations[0].CoverImage)
	}

	epDomain := domain.Episode{
		AnimeID:   "151807",
		Episode:   1,
		Thumbnail: "https://media.kitsu.app/thumb.jpg",
	}
	epRes := response.Data(epDomain).(response.Episode)
	if epRes.Thumbnail != "https://agstudio.web.id/images/episodes/151807/1.jpg" {
		t.Errorf("expected wrapped thumbnail, got %s", epRes.Thumbnail)
	}

	// Empty images should stay empty
	emptyAnime := domain.Anime{AnimeID: "20"}
	emptyRes := response.Data(emptyAnime).(response.Anime)
	if emptyRes.CoverImage != "" || emptyRes.Banner != "" {
		t.Errorf("expected empty image strings to stay empty, got cover=%q banner=%q", emptyRes.CoverImage, emptyRes.Banner)
	}
}

func TestMoviegatStripsNonLatinTitles(t *testing.T) {
	got := response.Data(&domain.Moviegat{
		MovieID:           "940721",
		Title:             "Godzilla Minus One",
		OriginalTitle:     "ゴジラ-1.0",
		AlternativeTitles: []string{"ゴジラ-1.0", "G-1.0", "Gojira -1.0", "ゴジラ-1.0／C", "눈물의 여왕", "Amélie"},
	}).(response.Moviegat)
	if got.Title != "Godzilla Minus One" || got.OriginalTitle != "" {
		t.Fatalf("title=%q originalTitle=%q", got.Title, got.OriginalTitle)
	}
	want := []string{"G-1.0", "Gojira -1.0", "Amélie"}
	if len(got.AlternativeTitles) != len(want) {
		t.Fatalf("alternativeTitles=%v, want %v", got.AlternativeTitles, want)
	}
	for i := range want {
		if got.AlternativeTitles[i] != want[i] {
			t.Fatalf("alternativeTitles=%v, want %v", got.AlternativeTitles, want)
		}
	}
	if latin := response.Data(&domain.Moviegat{Title: "The Raid", OriginalTitle: "Serbuan Maut"}).(response.Moviegat); latin.OriginalTitle != "Serbuan Maut" {
		t.Fatalf("latin originalTitle should be kept, got %q", latin.OriginalTitle)
	}
}
