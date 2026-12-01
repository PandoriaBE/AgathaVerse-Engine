package usecase

import (
	"context"
	"micro_anime/internal/domain"
	"testing"
)

type mockMovieProvider struct{}

func (mockMovieProvider) List(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error) {
	return domain.Page[domain.Movie]{
		Items: []domain.Movie{{MovieID: "199", Title: "Spirited Away", Format: "MOVIE"}},
		Page:  q.Page,
		Limit: q.Limit,
	}, nil
}

func (mockMovieProvider) Detail(ctx context.Context, id string) (*domain.Movie, error) {
	return &domain.Movie{MovieID: id, Title: "Spirited Away", Format: "MOVIE"}, nil
}

func (mockMovieProvider) Playback(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	return &domain.Stream{URL: "https://example.org/stream.m3u8", Quality: "1080p"},
		[]string{"1080p", "720p"},
		[]domain.Subtitle{{Language: "Indonesian", URL: "/sub.vtt"}},
		nil
}

func TestMovieService(t *testing.T) {
	svc := NewMovieService(mockMovieProvider{}, nil)
	ctx := context.Background()

	// 1. List
	page, err := svc.List(ctx, domain.MovieQuery{Page: 1, Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("unexpected list: %v, err: %v", page, err)
	}

	// 2. Detail
	m, err := svc.Detail(ctx, "199")
	if err != nil || m.Title != "Spirited Away" {
		t.Fatalf("unexpected detail: %v, err: %v", m, err)
	}

	// 3. Stream
	s, err := svc.Stream(ctx, domain.PlaybackRequest{AnimeID: "199"})
	if err != nil || s.Quality != "1080p" {
		t.Fatalf("unexpected stream: %v, err: %v", s, err)
	}

	// 4. Qualities
	q, err := svc.Qualities(ctx, domain.PlaybackRequest{AnimeID: "199"})
	if err != nil || len(q) != 2 {
		t.Fatalf("unexpected qualities: %v, err: %v", q, err)
	}

	// 5. Subtitles
	subs, err := svc.Subtitles(ctx, domain.PlaybackRequest{AnimeID: "199"})
	if err != nil || len(subs) != 1 {
		t.Fatalf("unexpected subtitles: %v, err: %v", subs, err)
	}
}
