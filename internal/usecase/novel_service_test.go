package usecase

import (
	"context"
	"micro_anime/internal/domain"
	"testing"
)

type mockNovelProvider struct{}

func (mockNovelProvider) List(ctx context.Context, q domain.NovelQuery) (domain.Page[domain.Novel], error) {
	return domain.Page[domain.Novel]{
		Items: []domain.Novel{{NovelID: "100", Title: "Solo Leveling"}},
		Page:  q.Page,
		Limit: q.Limit,
	}, nil
}

func (mockNovelProvider) Detail(ctx context.Context, id string) (*domain.Novel, error) {
	return &domain.Novel{NovelID: id, Title: "Solo Leveling"}, nil
}

func (mockNovelProvider) Chapters(ctx context.Context, id string, language string) ([]domain.NovelChapter, error) {
	return []domain.NovelChapter{{NovelID: id, ChapterNumber: 1, Title: "Bab 1", Language: language}}, nil
}

func (mockNovelProvider) Chapter(ctx context.Context, id string, chapterNumber int, language string) (*domain.ChapterContent, error) {
	return &domain.ChapterContent{NovelID: id, ChapterNumber: chapterNumber, Title: "Bab 1", Language: language, Paragraphs: []string{"Halo"}}, nil
}

func (mockNovelProvider) SaveChapter(ctx context.Context, content *domain.ChapterContent) error {
	return nil
}

func (mockNovelProvider) SaveChapters(ctx context.Context, contents []domain.ChapterContent) error {
	return nil
}

func TestNovelService(t *testing.T) {
	svc := NewNovelService(mockNovelProvider{}, nil)
	ctx := context.Background()

	// 1. List
	page, err := svc.List(ctx, domain.NovelQuery{Page: 1, Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("unexpected list: %v, err: %v", page, err)
	}

	// 2. Detail
	n, err := svc.Detail(ctx, "100")
	if err != nil || n.Title != "Solo Leveling" {
		t.Fatalf("unexpected detail: %v, err: %v", n, err)
	}

	// 3. Chapters
	chaps, err := svc.Chapters(ctx, "100", "id")
	if err != nil || len(chaps) != 1 {
		t.Fatalf("unexpected chapters: %v, err: %v", chaps, err)
	}

	// 4. Read Chapter
	content, err := svc.Chapter(ctx, "100", 1, "id")
	if err != nil || len(content.Paragraphs) != 1 {
		t.Fatalf("unexpected chapter: %v, err: %v", content, err)
	}

	// 5. Invalid ID
	_, err = svc.Detail(ctx, "invalid_id")
	if err == nil {
		t.Fatal("expected error on invalid id")
	}

	// 6. Save Single Chapter
	err = svc.SaveChapter(ctx, "100", 2, "id", "Bab 2", []string{"Paragraf"})
	if err != nil {
		t.Fatalf("unexpected error saving chapter: %v", err)
	}

	// 7. Save Chapters Bulk
	err = svc.SaveChapters(ctx, "100", "id", []domain.NovelChapterInput{
		{ChapterNumber: 3, Title: "Bab 3", Paragraphs: []string{"Paragraf 3"}},
	})
	if err != nil {
		t.Fatalf("unexpected error bulk saving chapters: %v", err)
	}
}
