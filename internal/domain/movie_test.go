package domain

import (
	"testing"
)

func TestMovieEntities(t *testing.T) {
	m := Movie{
		MovieID:         "199",
		Title:           "Spirited Away",
		DurationMinutes: 125,
		Format:          "MOVIE",
		Status:          "FINISHED",
		Studios:         []string{"Studio Ghibli"},
	}

	if m.MovieID != "199" || m.Title != "Spirited Away" || m.DurationMinutes != 125 {
		t.Fatalf("unexpected movie data: %+v", m)
	}

	q := MovieQuery{
		Keyword: "Spirited",
		Studios: []string{"Studio Ghibli"},
		Page:    1,
		Limit:   10,
	}

	if q.Keyword != "Spirited" || len(q.Studios) != 1 {
		t.Fatalf("unexpected query: %+v", q)
	}
}
