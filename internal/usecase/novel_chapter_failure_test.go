package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/cache"
	"micro_anime/internal/platform/apperror"
)

type failingChapterProvider struct {
	mockNovelProvider
	fail  bool
	calls int
}

func (p *failingChapterProvider) Chapter(ctx context.Context, id string, n int, lang string) (*domain.ChapterContent, error) {
	p.calls++
	if p.fail {
		return nil, context.DeadlineExceeded
	}
	return p.mockNovelProvider.Chapter(ctx, id, n, lang)
}

func TestNovelChapterFailureIsRememberedUntilSaved(t *testing.T) {
	ctx := context.Background()
	p := &failingChapterProvider{fail: true}
	svc := NewNovelService(p, cache.NewMemory(time.Hour))

	if _, err := svc.Chapter(ctx, "85976", 9, "id"); err == nil {
		t.Fatal("first read: want the scrape error")
	}
	_, err := svc.Chapter(ctx, "85976", 9, "id")
	if !errors.Is(err, apperror.New(apperror.DataNotFound, nil)) || p.calls != 1 {
		t.Fatalf("second read: err=%v after %d scrapes; want DNF from the failure cache after 1", err, p.calls)
	}

	// Another chapter is not affected.
	if _, err := svc.Chapter(ctx, "85976", 10, "id"); err == nil || p.calls != 2 {
		t.Fatalf("other chapter: err=%v after %d scrapes; want a fresh scrape", err, p.calls)
	}

	// Saving the chapter clears the failure, so it is read again.
	p.fail = false
	if err := svc.SaveChapter(ctx, "85976", 9, "id", "", []string{"Halo"}); err != nil {
		t.Fatal(err)
	}
	if out, err := svc.Chapter(ctx, "85976", 9, "id"); err != nil || out == nil || p.calls != 3 {
		t.Fatalf("after save: out=%v err=%v after %d scrapes; want content from a fresh read", out, err, p.calls)
	}
}
