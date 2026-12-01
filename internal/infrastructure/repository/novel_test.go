package repository

import (
	"context"
	"micro_anime/internal/domain"
	"testing"
)

func TestNovelRepository_NilDB(t *testing.T) {
	r := New(nil)
	_, err := r.GetChapter(context.Background(), "100", 1, "id")
	if err == nil {
		t.Fatal("expected error on nil db")
	}
	err = r.SaveChapter(context.Background(), &domain.ChapterContent{
		NovelID:       "100",
		ChapterNumber: 1,
		Title:         "Bab 1",
		Language:      "id",
		Paragraphs:    []string{"Paragraf satu"},
	})
	if err == nil {
		t.Fatal("expected error on nil db")
	}
}
