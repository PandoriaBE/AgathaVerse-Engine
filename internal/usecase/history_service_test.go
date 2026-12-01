package usecase

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/apperror"
	"testing"
)

func TestHistoryDependencyAndValidation(t *testing.T) {
	s := NewHistoryService(repository.New(nil))
	ctx := context.Background()
	_, err := s.List(ctx, "user", "", 1, 20, false)
	if apperror.Map(err).Code != "DB1" {
		t.Fatal(err)
	}
	_, err = s.List(ctx, "user", "20", 1, 20, false)
	if apperror.Map(err).Code != "DB1" {
		t.Fatal(err)
	}
	_, err = s.List(ctx, "user", "bad", 1, 20, false)
	if apperror.Map(err).Code != "AID" {
		t.Fatal("expected AID for invalid animeID")
	}
	_, err = s.List(ctx, "user", "", 0, 20, false)
	if apperror.Map(err).Code != "IVP" {
		t.Fatal(err)
	}
	for _, h := range []domain.History{{AnimeID: "20", Episode: 1, DurationSeconds: 60}, {AnimeID: "bad"}, {AnimeID: "20", Episode: 0}} {
		want := apperror.DatabaseUnavailable
		if h.AnimeID == "bad" {
			want = apperror.InvalidAnimeID
		} else if h.Episode == 0 {
			want = apperror.InvalidParameter
		}
		if got := apperror.Map(s.Save(ctx, "user", h, false)).Code; got != want {
			t.Fatal(h, got)
		}
	}
	if apperror.Map(s.Delete(ctx, "user", "bad")).Code != "AID" || apperror.Map(s.Delete(ctx, "user", "20")).Code != "DB1" {
		t.Fatal("delete")
	}
	_, err = s.DownloadStatus(ctx, "user", "id")
	if apperror.Map(err).Code != "DB1" {
		t.Fatal(err)
	}
	_, err = s.BookmarkStatus(ctx, "user", "20")
	if apperror.Map(err).Code != "DB1" {
		t.Fatal(err)
	}
}
func TestPlaybackCapabilities(t *testing.T) {
	u := provider.Unavailable{}
	s := NewStreamingService(u, u)
	ctx := context.Background()
	for _, r := range []domain.PlaybackRequest{{AnimeID: "20", Episode: 1}, {AnimeID: "bad", Episode: 1}, {AnimeID: "20", Episode: 0}} {
		code := apperror.ExtractorUnavailable
		if r.AnimeID == "bad" {
			code = apperror.InvalidAnimeID
		} else if r.Episode == 0 {
			code = apperror.InvalidParameter
		}
		_, err := s.Stream(ctx, r)
		if apperror.Map(err).Code != code {
			t.Fatal(err)
		}
		_, err = s.Qualities(ctx, r)
		want := code
		if code == apperror.ExtractorUnavailable {
			want = apperror.QualityUnavailable
		}
		if apperror.Map(err).Code != want {
			t.Fatal(err)
		}
		_, err = s.Subtitles(ctx, r)
		want = code
		if code == apperror.ExtractorUnavailable {
			want = apperror.SubtitleUnavailable
		}
		if apperror.Map(err).Code != want {
			t.Fatal(err)
		}
		_, err = s.Download(ctx, "user", r)
		want = code
		if code == apperror.ExtractorUnavailable {
			want = apperror.Forbidden
		}
		if apperror.Map(err).Code != want {
			t.Fatal(err)
		}
	}
}
