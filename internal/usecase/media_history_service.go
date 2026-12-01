package usecase

import (
	"context"
	"errors"
	"strings"

	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

func (s *HistoryService) novelRepo() (domain.NovelHistoryRepository, error) {
	if r, ok := s.repo.(domain.NovelHistoryRepository); ok && r != nil {
		return r, nil
	}
	return nil, apperror.New(apperror.DatabaseUnavailable, errors.New("novel history repository unavailable"))
}

func (s *HistoryService) moviegatRepo() (domain.MoviegatHistoryRepository, error) {
	if r, ok := s.repo.(domain.MoviegatHistoryRepository); ok && r != nil {
		return r, nil
	}
	return nil, apperror.New(apperror.DatabaseUnavailable, errors.New("moviegat history repository unavailable"))
}

// --- Novel History & Bookmarks ---

func (s *HistoryService) NovelHistoryList(ctx context.Context, user, novelID string, page, limit int, includeAdult bool) (domain.Page[domain.NovelHistory], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.NovelHistory]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	if novelID != "" && !ValidID(novelID) {
		return domain.Page[domain.NovelHistory]{}, apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return domain.Page[domain.NovelHistory]{}, err
	}
	return r.NovelHistoryList(ctx, user, novelID, page, limit, includeAdult)
}

func (s *HistoryService) NovelHistorySave(ctx context.Context, user string, item domain.NovelHistory, isAdult bool) error {
	if !ValidID(item.NovelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if item.ChapterNumber < 1 || item.ChapterNumber > 100000 || item.Progress < 0 || item.Progress > 1 {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return err
	}
	return r.NovelHistorySave(ctx, user, item, isAdult)
}

func (s *HistoryService) NovelHistoryBulkSave(ctx context.Context, user string, items []domain.NovelHistory, adultMap map[string]bool) error {
	for _, it := range items {
		if !ValidID(it.NovelID) || it.ChapterNumber < 1 || it.ChapterNumber > 100000 || it.Progress < 0 || it.Progress > 1 {
			return apperror.New(apperror.InvalidParameter, nil)
		}
	}
	r, err := s.novelRepo()
	if err != nil {
		return err
	}
	return r.NovelHistoryBulkSave(ctx, user, items, adultMap)
}

func (s *HistoryService) NovelHistoryDelete(ctx context.Context, user, novelID string) error {
	if !ValidID(novelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return err
	}
	return r.NovelHistoryDelete(ctx, user, novelID)
}

func (s *HistoryService) NovelBookmarkAdd(ctx context.Context, user, novelID string, isAdult bool) error {
	if !ValidID(novelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return err
	}
	return r.NovelBookmarkAdd(ctx, user, novelID, isAdult)
}

func (s *HistoryService) NovelBookmarkDelete(ctx context.Context, user, novelID string) error {
	if !ValidID(novelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return err
	}
	return r.NovelBookmarkDelete(ctx, user, novelID)
}

func (s *HistoryService) NovelBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.NovelBookmark], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.NovelBookmark]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return domain.Page[domain.NovelBookmark]{}, err
	}
	return r.NovelBookmarkList(ctx, user, page, limit, includeAdult)
}

func (s *HistoryService) NovelBookmarkStatus(ctx context.Context, user, novelID string) (*domain.NovelBookmarkStatus, error) {
	if !ValidID(novelID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.novelRepo()
	if err != nil {
		return nil, err
	}
	ok, err := r.NovelIsBookmarked(ctx, user, novelID)
	if err != nil {
		return nil, err
	}
	return &domain.NovelBookmarkStatus{NovelID: novelID, IsBookmarked: ok}, nil
}

// --- Moviegat History & Bookmarks ---

func validMoviegatHistoryItem(it domain.MoviegatHistory) bool {
	if !ValidID(it.MovieID) {
		return false
	}
	mt := strings.ToLower(strings.TrimSpace(it.MediaType))
	if mt != "" && mt != "movie" && mt != "tv" {
		return false
	}
	if it.Season < 0 || it.Season > 1000 || it.Episode < 0 || it.Episode > 100000 {
		return false
	}
	if it.PositionSeconds < 0 || it.DurationSeconds < 1 || it.DurationSeconds > 86400 || it.PositionSeconds > it.DurationSeconds {
		return false
	}
	return true
}

func (s *HistoryService) MoviegatHistoryList(ctx context.Context, user, movieID string, page, limit int, includeAdult bool) (domain.Page[domain.MoviegatHistory], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.MoviegatHistory]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	if movieID != "" && !ValidID(movieID) {
		return domain.Page[domain.MoviegatHistory]{}, apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return domain.Page[domain.MoviegatHistory]{}, err
	}
	return r.MoviegatHistoryList(ctx, user, movieID, page, limit, includeAdult)
}

func (s *HistoryService) MoviegatHistorySave(ctx context.Context, user string, item domain.MoviegatHistory, isAdult bool) error {
	if !validMoviegatHistoryItem(item) {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return err
	}
	return r.MoviegatHistorySave(ctx, user, item, isAdult)
}

func (s *HistoryService) MoviegatHistoryBulkSave(ctx context.Context, user string, items []domain.MoviegatHistory, adultMap map[string]bool) error {
	for _, it := range items {
		if !validMoviegatHistoryItem(it) {
			return apperror.New(apperror.InvalidParameter, nil)
		}
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return err
	}
	return r.MoviegatHistoryBulkSave(ctx, user, items, adultMap)
}

func (s *HistoryService) MoviegatHistoryDelete(ctx context.Context, user, movieID string) error {
	if !ValidID(movieID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return err
	}
	return r.MoviegatHistoryDelete(ctx, user, movieID)
}

func (s *HistoryService) MoviegatBookmarkAdd(ctx context.Context, user, movieID, mediaType string, isAdult bool) error {
	if !ValidID(movieID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if mt != "" && mt != "movie" && mt != "tv" {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return err
	}
	return r.MoviegatBookmarkAdd(ctx, user, movieID, mt, isAdult)
}

func (s *HistoryService) MoviegatBookmarkDelete(ctx context.Context, user, movieID string) error {
	if !ValidID(movieID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return err
	}
	return r.MoviegatBookmarkDelete(ctx, user, movieID)
}

func (s *HistoryService) MoviegatBookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.MoviegatBookmark], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.MoviegatBookmark]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return domain.Page[domain.MoviegatBookmark]{}, err
	}
	return r.MoviegatBookmarkList(ctx, user, page, limit, includeAdult)
}

func (s *HistoryService) MoviegatBookmarkStatus(ctx context.Context, user, movieID string) (*domain.MoviegatBookmarkStatus, error) {
	if !ValidID(movieID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	r, err := s.moviegatRepo()
	if err != nil {
		return nil, err
	}
	ok, err := r.MoviegatIsBookmarked(ctx, user, movieID)
	if err != nil {
		return nil, err
	}
	return &domain.MoviegatBookmarkStatus{MovieID: movieID, IsBookmarked: ok}, nil
}
