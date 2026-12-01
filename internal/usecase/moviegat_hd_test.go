package usecase

import (
	"context"
	"fmt"
	"testing"
	"time"

	"micro_anime/internal/domain"
)

func TestMovieHDQueueBoundedAndDeduplicated(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := &movieHDQueue{ctx: ctx, jobs: make(chan string, movieHDQueueSize), pending: make(map[string]bool), retry: make(map[string]time.Time)}
	for i := 0; i < movieHDQueueSize; i++ {
		if !q.enqueue(fmt.Sprint(i)) {
			t.Fatalf("could not enqueue job %d", i)
		}
	}
	if q.enqueue("overflow") || q.enqueue("1") {
		t.Fatal("accepted overflow or duplicate")
	}
	id := <-q.jobs
	if q.enqueue(id) {
		t.Fatal("accepted a duplicate active job")
	}
	q.complete(id, true)
	if q.enqueue(id) || !q.enqueue("overflow") {
		t.Fatal("failed to apply cooldown or reuse freed slot")
	}
	cancel()
	if q.enqueue("canceled") {
		t.Fatal("accepted a job after shutdown")
	}
}

func TestMovieHDQueueReturnsSDImmediately(t *testing.T) {
	repo := &memMoviegatStreamRepo{rows: map[string]*domain.MoviegatStreamRecord{
		"75317": {MovieID: "75317", Quality: "480p", StreamURL: "https://example.com/video.mp4"},
	}}
	s := NewMoviegatService(nil, repo, nil, nil, nil, "", nil)
	s.hdQueue = &movieHDQueue{ctx: context.Background(), jobs: make(chan string, 1), pending: make(map[string]bool), retry: make(map[string]time.Time)}
	qualities, err := s.Qualities(context.Background(), "75317")
	if err != nil || len(qualities) != 1 || qualities[0] != "480p" {
		t.Fatalf("qualities = %v, error = %v", qualities, err)
	}
	select {
	case id := <-s.hdQueue.jobs:
		if id != "75317" {
			t.Fatalf("queued wrong movie: %s", id)
		}
	default:
		t.Fatal("did not queue the SD movie")
	}
}

type unexpectedHDResolver struct {
	t *testing.T
}

func (r unexpectedHDResolver) ResolveMovieHD(context.Context, *domain.Moviegat) (*domain.MoviegatStreamRecord, error) {
	r.t.Fatal("browser fallback was used even though the primary source provided HD")
	return nil, nil
}

func TestMovieHDWarmupUsesPrimaryHDWhenAvailable(t *testing.T) {
	const id = "75317"
	repo := &memMoviegatStreamRepo{}
	catalog := &stubMoviegatCatalog{detail: map[string]*domain.Moviegat{id: {MovieID: id, Title: "Dabbe"}}}
	s := NewMoviegatService(catalog, repo, nil, nil, nil, "", nil)
	s.SetResolver(&stubMoviegatResolver{movieRecord: &domain.MoviegatStreamRecord{
		MovieID: id, StreamURL: "https://example.com/1080.m3u8", Quality: "1080p",
	}})
	if err := s.refreshMovieHD(context.Background(), id, unexpectedHDResolver{t}); err != nil || repo.rows[id] == nil || repo.rows[id].Quality != "1080p" {
		t.Fatalf("primary HD was not saved, record = %v, error = %v", repo.rows[id], err)
	}
}
