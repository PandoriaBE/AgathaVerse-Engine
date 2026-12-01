package episode_test

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/episode"
	"testing"
)

type mockMetadata struct {
	anime *domain.Anime
	err   error
}

func (m mockMetadata) List(ctx context.Context, q domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{}, nil
}
func (m mockMetadata) Detail(ctx context.Context, id string) (*domain.Anime, error) {
	return m.anime, m.err
}
func (m mockMetadata) Studios(ctx context.Context, q domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, nil
}

type mockEpisodeProvider struct {
	episodes []domain.Episode
	err      error
}

func (m mockEpisodeProvider) Episodes(ctx context.Context, id string) ([]domain.Episode, error) {
	return m.episodes, m.err
}

type mockKitsuFinder struct {
	episodes []domain.Episode
	err      error
}

func (m mockKitsuFinder) FindEpisodes(ctx context.Context, animeID string, titles []string, totalEpisodes int, year int) ([]domain.Episode, error) {
	return m.episodes, m.err
}

func TestEpisodeProviderFallbackOnMismatch(t *testing.T) {
	// Solo Leveling Season 1: totalEpisodes 12, but upstream has episodes 13..25
	aniDetail := &domain.Anime{
		AnimeID:           "151807",
		Title:             "Solo Leveling",
		AlternativeTitles: []string{"Ore dake Level Up na Ken"},
		TotalEpisodes:     12,
		Year:              2024,
	}
	upstreamMismatched := []domain.Episode{
		{AnimeID: "151807", Episode: 25, Title: "Episode 25"},
		{AnimeID: "151807", Episode: 13, Title: "Episode 13"},
	}
	kitsuResolved := []domain.Episode{
		{AnimeID: "151807", Episode: 1, Title: "I'm Used to It.", DurationSeconds: 1440, AiredAt: "2024-01-06"},
		{AnimeID: "151807", Episode: 2, Title: "If I Had One More Chance", DurationSeconds: 1440, AiredAt: "2024-01-13"},
	}

	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: upstreamMismatched}
	kitsu := mockKitsuFinder{episodes: kitsuResolved}

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "151807")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(eps) != 2 || eps[0].Episode != 1 {
		t.Fatalf("expected fallback to kitsu resolved episodes, got %+v", eps)
	}
}

func TestEpisodeProviderNoFallbackWhenValid(t *testing.T) {
	aniDetail := &domain.Anime{
		AnimeID:       "20",
		Title:         "Naruto",
		TotalEpisodes: 2,
	}
	upstreamValid := []domain.Episode{
		{AnimeID: "20", Episode: 1, Title: "Episode 1"},
		{AnimeID: "20", Episode: 2, Title: "Episode 2"},
	}

	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: upstreamValid}
	kitsu := mockKitsuFinder{}

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "20")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(eps) != 2 || eps[0].Episode != 1 || eps[0].Title != "Episode 1" {
		t.Fatalf("expected upstream episodes, got %+v", eps)
	}
}

func TestEpisodeProviderNotYetReleasedEmpty(t *testing.T) {
	aniDetail := &domain.Anime{
		AnimeID:       "219960",
		Title:         "Diamond no Kouzai",
		Status:        "NOT_YET_RELEASED",
		TotalEpisodes: 12,
	}
	upstreamDraft := []domain.Episode{
		{AnimeID: "219960", Episode: 1, Title: "Draft Ep 1"},
	}
	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: upstreamDraft}
	kitsu := mockKitsuFinder{}

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "219960")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 0 {
		t.Fatalf("expected 0 episodes for NOT_YET_RELEASED anime, got %d", len(eps))
	}
}

func TestEpisodeProviderTruncatedListFallback(t *testing.T) {
	aniDetail := &domain.Anime{
		AnimeID:       "1735",
		Title:         "Naruto: Shippuuden",
		TotalEpisodes: 500,
	}
	// Upstream only has 32 episodes
	upstreamTruncated := make([]domain.Episode, 32)
	for i := 0; i < 32; i++ {
		upstreamTruncated[i] = domain.Episode{AnimeID: "1735", Episode: i + 1, Title: "Ep"}
	}
	// Kitsu has full 500 episodes
	kitsuFull := make([]domain.Episode, 500)
	for i := 0; i < 500; i++ {
		kitsuFull[i] = domain.Episode{AnimeID: "1735", Episode: i + 1, Title: "Ep"}
	}

	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: upstreamTruncated}
	kitsu := mockKitsuFinder{episodes: kitsuFull}

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "1735")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 500 {
		t.Fatalf("expected 500 episodes from fallback, got %d", len(eps))
	}
}

func TestEpisodeProviderSyntheticWhenEmpty(t *testing.T) {
	aniDetail := &domain.Anime{
		AnimeID:       "195516",
		Title:         "Kusuriya no Hitorigoto 3rd Season",
		Status:        "RELEASING",
		TotalEpisodes: 12,
		Banner:        "https://example.com/banner.jpg",
		Duration:      24,
	}
	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: nil} // empty
	kitsu := mockKitsuFinder{episodes: nil}        // empty

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "195516")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 12 {
		t.Fatalf("expected 12 synthetic episodes, got %d", len(eps))
	}
	if eps[0].Episode != 1 || eps[0].Title != "Episode 1" || eps[0].Thumbnail != "https://example.com/banner.jpg" || eps[0].DurationSeconds != 1440 {
		t.Fatalf("unexpected synthetic episode 1: %+v", eps[0])
	}
}

func TestEpisodeProviderEnrichThumbnail(t *testing.T) {
	aniDetail := &domain.Anime{
		AnimeID:       "207329",
		Title:         "Cheat Mage",
		TotalEpisodes: 12,
		Banner:        "https://example.com/banner.jpg",
		Duration:      24,
	}
	// Fallback has 22 placeholder episodes with empty thumbnail
	kitsuPlaceholders := make([]domain.Episode, 22)
	for i := 0; i < 22; i++ {
		kitsuPlaceholders[i] = domain.Episode{AnimeID: "207329", Episode: i + 1, Title: ""}
	}
	meta := mockMetadata{anime: aniDetail}
	upstream := mockEpisodeProvider{episodes: nil}
	kitsu := mockKitsuFinder{episodes: kitsuPlaceholders}

	provider := episode.NewProvider(meta, upstream, kitsu)
	eps, err := provider.Episodes(context.Background(), "207329")
	if err != nil {
		t.Fatal(err)
	}
	// Should clamp to totalEpisodes: 12, and fill thumbnail with banner
	if len(eps) != 12 {
		t.Fatalf("expected clamped 12 episodes, got %d", len(eps))
	}
	if eps[0].Thumbnail != "https://example.com/banner.jpg" {
		t.Errorf("expected banner fallback thumbnail, got %s", eps[0].Thumbnail)
	}
	if eps[0].Title != "Episode 1" {
		t.Errorf("expected Title Episode 1, got %s", eps[0].Title)
	}
}
