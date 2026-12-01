package domain

import (
	"testing"
)

func TestNovelEntities(t *testing.T) {
	n := Novel{
		NovelID:       "100",
		Title:         "Solo Leveling (Novel)",
		TotalChapters: 270,
		Format:        "NOVEL",
		IsAdult:       false,
		Relations: []MediaRelation{
			{Type: "MANGA", ID: 105398, Title: "Solo Leveling", Role: "ADAPTATION"},
		},
	}

	if n.NovelID != "100" || n.Title != "Solo Leveling (Novel)" || len(n.Relations) != 1 {
		t.Fatalf("unexpected novel entity: %+v", n)
	}

	c := NovelChapter{
		NovelID:       "100",
		ChapterNumber: 1,
		Title:         "Prologue",
		Language:      "id",
	}

	if c.ChapterNumber != 1 || c.Language != "id" {
		t.Fatalf("unexpected chapter entity: %+v", c)
	}

	content := ChapterContent{
		NovelID:       "100",
		ChapterNumber: 1,
		Title:         "Prologue",
		Language:      "id",
		Paragraphs:    []string{"Sung Jin-Woo membuka matanya.", "Ruangan itu gelap gulita."},
	}

	if len(content.Paragraphs) != 2 {
		t.Fatalf("unexpected paragraphs count: %d", len(content.Paragraphs))
	}
}
