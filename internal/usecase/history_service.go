package usecase

import (
	"context"
	"github.com/google/uuid"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/auth"
	"strings"
	"time"
)

type HistoryService struct{ repo domain.HistoryRepository }

func NewHistoryService(r domain.HistoryRepository) *HistoryService { return &HistoryService{r} }
func (s *HistoryService) List(ctx context.Context, user, animeID string, page, limit int, includeAdult bool) (domain.Page[domain.History], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.History]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	if animeID != "" && !ValidID(animeID) {
		return domain.Page[domain.History]{}, apperror.New(apperror.InvalidAnimeID, nil)
	}
	return s.repo.List(ctx, user, animeID, page, limit, includeAdult)
}
func (s *HistoryService) Save(ctx context.Context, user string, h domain.History, isAdult bool) error {
	if !ValidID(h.AnimeID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if h.Episode < 1 || h.Episode > 100000 || h.PositionSeconds < 0 || h.DurationSeconds < 1 || h.DurationSeconds > 86400 || h.PositionSeconds > h.DurationSeconds {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	return s.repo.Save(ctx, user, h, isAdult)
}
func (s *HistoryService) Delete(ctx context.Context, user, id string) error {
	if !ValidID(id) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	return s.repo.Delete(ctx, user, id)
}
func (s *HistoryService) DownloadStatus(ctx context.Context, user, id string) (*domain.DownloadJob, error) {
	return s.repo.DownloadStatus(ctx, user, id)
}

func (s *HistoryService) BookmarkAdd(ctx context.Context, user, animeID string, isAdult bool) error {
	if !ValidID(animeID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	return s.repo.BookmarkAdd(ctx, user, animeID, isAdult)
}

func (s *HistoryService) BookmarkDelete(ctx context.Context, user, animeID string) error {
	if !ValidID(animeID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	return s.repo.BookmarkDelete(ctx, user, animeID)
}

func (s *HistoryService) BookmarkList(ctx context.Context, user string, page, limit int, includeAdult bool) (domain.Page[domain.Bookmark], error) {
	if !validPage(page, limit) {
		return domain.Page[domain.Bookmark]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	return s.repo.BookmarkList(ctx, user, page, limit, includeAdult)
}

func (s *HistoryService) BookmarkStatus(ctx context.Context, user, animeID string) (*domain.BookmarkStatus, error) {
	if !ValidID(animeID) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	isBookmarked, err := s.repo.IsBookmarked(ctx, user, animeID)
	if err != nil {
		return nil, err
	}
	return &domain.BookmarkStatus{AnimeID: animeID, IsBookmarked: isBookmarked}, nil
}

type bulkHistorySaver interface {
	BulkSave(ctx context.Context, user string, items []domain.History, adultMap map[string]bool) error
}

func (s *HistoryService) BulkSave(ctx context.Context, user string, items []domain.History, adultByAnime ...map[string]bool) error {
	var adultMap map[string]bool
	if len(adultByAnime) > 0 {
		adultMap = adultByAnime[0]
	}
	for _, h := range items {
		if !ValidID(h.AnimeID) || h.Episode < 1 || h.Episode > 100000 || h.PositionSeconds < 0 || h.DurationSeconds < 1 || h.DurationSeconds > 86400 || h.PositionSeconds > h.DurationSeconds {
			return apperror.New(apperror.InvalidParameter, nil)
		}
	}
	if bs, ok := s.repo.(bulkHistorySaver); ok {
		return bs.BulkSave(ctx, user, items, adultMap)
	}
	for _, h := range items {
		if err := s.repo.Save(ctx, user, h, adultMap[h.AnimeID]); err != nil {
			return err
		}
	}
	return nil
}

type registeredUserChecker interface {
	IsRegisteredUser(ctx context.Context, id string) (bool, error)
}

func (s *HistoryService) CreateSession(ctx context.Context, userID, displayName, authSecret string) (map[string]any, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = "Pengguna"
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = uuid.NewString()
	} else {
		if _, err := uuid.Parse(userID); err != nil {
			return nil, apperror.New(apperror.InvalidParameter, err)
		}
		if checker, ok := s.repo.(registeredUserChecker); ok {
			registered, err := checker.IsRegisteredUser(ctx, userID)
			if err != nil {
				return nil, err
			}
			if registered {
				return nil, apperror.New(apperror.AuthenticationFailed, nil)
			}
		}
	}
	if err := s.repo.CreateUser(ctx, userID, displayName); err != nil {
		return nil, err
	}
	exp := time.Now().UTC().Add(30 * 24 * time.Hour)
	token := auth.Sign(authSecret, userID, exp)
	return map[string]any{
		"token":       token,
		"userId":      userID,
		"displayName": displayName,
		"expiresAt":   exp.Format(time.RFC3339),
	}, nil
}
