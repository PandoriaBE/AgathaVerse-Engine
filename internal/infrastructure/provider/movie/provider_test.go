package movie

import (
	"context"
	"micro_anime/internal/domain"
	"testing"
)

type mockMetadata struct{}

func (mockMetadata) MovieList(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error) {
	return domain.Page[domain.Movie]{
		Items: []domain.Movie{{MovieID: "199", Title: "Spirited Away", Format: "MOVIE"}},
		Page:  q.Page,
		Limit: q.Limit,
	}, nil
}

func (mockMetadata) MovieDetail(ctx context.Context, id string) (*domain.Movie, error) {
	return &domain.Movie{MovieID: id, Title: "Spirited Away", Format: "MOVIE"}, nil
}

type mockPlayback struct{}

func (mockPlayback) Stream(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, error) {
	return &domain.Stream{URL: "https://example.org/stream.m3u8", Quality: "1080p"}, nil
}

func (mockPlayback) Qualities(ctx context.Context, req domain.PlaybackRequest) ([]string, error) {
	return []string{"1080p", "720p"}, nil
}

func (mockPlayback) Subtitles(ctx context.Context, req domain.PlaybackRequest) ([]domain.Subtitle, error) {
	return []domain.Subtitle{{Language: "Indonesian", URL: "/sub.vtt"}}, nil
}

func TestMovieProvider(t *testing.T) {
	p := NewProvider(mockMetadata{}, mockPlayback{})
	ctx := context.Background()

	// 1. List
	page, err := p.List(ctx, domain.MovieQuery{Page: 1, Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("unexpected list: %v, err: %v", page, err)
	}

	// 2. Detail
	m, err := p.Detail(ctx, "199")
	if err != nil || m.Title != "Spirited Away" {
		t.Fatalf("unexpected detail: %v, err: %v", m, err)
	}

	// 3. Playback
	stream, qualities, subs, err := p.Playback(ctx, domain.PlaybackRequest{AnimeID: "199"})
	if err != nil || stream.Quality != "1080p" || len(qualities) != 2 || len(subs) != 1 {
		t.Fatalf("unexpected playback: %v, %v, %v, err: %v", stream, qualities, subs, err)
	}
}
