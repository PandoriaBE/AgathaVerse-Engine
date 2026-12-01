package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"micro_anime/internal/domain"
)

const (
	movieHDQueueSize    = 16
	movieHDRefresh      = 30 * time.Minute
	movieHDRetry        = 5 * time.Minute
	movieHDCooldownSize = 256
)

type movieHDResolver interface {
	ResolveMovieHD(context.Context, *domain.Moviegat) (*domain.MoviegatStreamRecord, error)
}

type movieHDQueue struct {
	ctx     context.Context
	jobs    chan string
	mu      sync.Mutex
	pending map[string]bool
	retry   map[string]time.Time
}

func (q *movieHDQueue) enqueue(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if q.ctx.Err() != nil || q.pending[id] || now.Before(q.retry[id]) {
		return false
	}
	select {
	case q.jobs <- id:
		q.pending[id] = true
		return true
	default:
		return false
	}
}

func (q *movieHDQueue) complete(id string, retry bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.pending, id)
	if !retry {
		delete(q.retry, id)
		return
	}
	if len(q.retry) >= movieHDCooldownSize {
		var oldest string
		for key, until := range q.retry {
			if oldest == "" || until.Before(q.retry[oldest]) {
				oldest = key
			}
		}
		delete(q.retry, oldest)
	}
	q.retry[id] = time.Now().Add(movieHDRetry)
}

// StartMovieHDWorker is called before serving requests. Its returned channel
// closes when shutdown has canceled the active job and stopped the worker.
func (s *MoviegatService) StartMovieHDWorker(ctx context.Context, logger *slog.Logger, priority []string, minAvailableMiB int) <-chan struct{} {
	done := make(chan struct{})
	resolver, ok := s.resolver.(movieHDResolver)
	if !ok || s.streams == nil || s.catalog == nil {
		close(done)
		return done
	}
	q := &movieHDQueue{ctx: ctx, jobs: make(chan string, movieHDQueueSize), pending: make(map[string]bool), retry: make(map[string]time.Time)}
	s.hdQueue = q
	go func() {
		defer close(done)
		ticker := time.NewTicker(movieHDRetry)
		defer ticker.Stop()
		enqueuePriority := func() {
			for _, id := range priority {
				id = strings.TrimSpace(id)
				if ValidID(id) {
					q.enqueue(id)
				}
			}
		}
		enqueuePriority()
		var pauseUntil time.Time
		failures := 0
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				enqueuePriority()
			case id := <-q.jobs:
				if time.Now().Before(pauseUntil) {
					q.complete(id, true)
					continue
				}
				if !hostHasMovieHDMemory(minAvailableMiB) {
					logger.Warn("movie HD search paused for low available host memory", "minimumMiB", minAvailableMiB)
					pauseUntil = time.Now().Add(movieHDRetry)
					q.complete(id, true)
					continue
				}
				jobCtx, cancel := context.WithTimeout(ctx, 85*time.Second)
				err := s.refreshMovieHD(jobCtx, id, resolver)
				cancel()
				q.complete(id, err != nil)
				if err != nil && ctx.Err() == nil {
					failures++
					logger.Warn("movie HD search failed", "movieId", id, "error", err)
					if failures >= 3 {
						pauseUntil = time.Now().Add(movieHDRetry)
						failures = 0
					}
				} else {
					failures = 0
				}
			}
		}
	}()
	return done
}

func hostHasMovieHDMemory(minAvailableMiB int) bool {
	if minAvailableMiB <= 0 {
		return true
	}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") {
			var kib int
			_, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kib)
			return err == nil && kib/1024 >= minAvailableMiB
		}
	}
	return false
}

func needsMovieHDRefresh(rec *domain.MoviegatStreamRecord) bool {
	if len(sortedQualities(rec)) == 0 || recordNeedsHDUpgrade(rec) {
		return true
	}
	if !rec.QualityStreams[rec.Quality].HLS {
		return false
	}
	expiry, err := time.Parse(time.RFC3339, rec.ExpiresAt)
	return err == nil && time.Until(expiry) <= movieHDRefresh
}

func (s *MoviegatService) refreshMovieHD(ctx context.Context, id string, resolver movieHDResolver) error {
	current, err := s.streams.GetMoviegatStream(ctx, id)
	if err != nil || !needsMovieHDRefresh(current) {
		return err
	}
	movie, err := s.DetailWithType(ctx, id, "movie")
	if err != nil {
		return err
	}
	var rec *domain.MoviegatStreamRecord
	if current == nil {
		primaryCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		rec, _ = s.resolver.ResolveMovieStream(primaryCtx, movie)
		cancel()
	}
	if len(sortedQualities(rec)) == 0 || recordNeedsHDUpgrade(rec) {
		rec, err = resolver.ResolveMovieHD(ctx, movie)
		if err != nil {
			return err
		}
	}
	if len(sortedQualities(rec)) == 0 || recordNeedsHDUpgrade(rec) {
		return fmt.Errorf("no verified HD stream")
	}

	s.streamSaveMu.Lock()
	defer s.streamSaveMu.Unlock()
	current, err = s.streams.GetMoviegatStream(ctx, id)
	if err != nil || !needsMovieHDRefresh(current) {
		return err
	}
	if current != nil && !recordNeedsHDUpgrade(current) && moviegatQualityRank[rec.Quality] < moviegatQualityRank[current.Quality] {
		return fmt.Errorf("replacement HD stream would lower existing quality")
	}
	return s.streams.SaveMoviegatStream(ctx, rec)
}
