package usecase

import (
	"context"
	"crypto/sha256"
	"fmt"
	"golang.org/x/sync/singleflight"
	"log/slog"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"strings"
	"time"
)

const novelChapterCacheTTL = 5 * time.Minute

// novelChapterFailureTTL remembers a chapter that could not be read, so repeat requests (mostly crawlers
// walking every chapter) are answered at once instead of re-running a scrape that times out.
const novelChapterFailureTTL = 10 * time.Minute

func novelChapterKey(id, language string, chapter int) string {
	return fmt.Sprintf("micro_anime:v1:novel_chapter:%s:%s:%d", id, language, chapter)
}

func novelChapterFailureKey(id, language string, chapter int) string {
	return fmt.Sprintf("micro_anime:v1:novel_chapter_fail:%s:%s:%d", id, language, chapter)
}

type cacheDeleter interface {
	Delete(ctx context.Context, key string)
}

type NovelService struct {
	provider domain.NovelProvider
	cache    domain.Cache
	group    singleflight.Group
}

func NewNovelService(p domain.NovelProvider, c domain.Cache) *NovelService {
	return &NovelService{provider: p, cache: c}
}

func (s *NovelService) deleteCache(ctx context.Context, k string) {
	if d, ok := s.cache.(cacheDeleter); ok {
		d.Delete(ctx, k)
	}
}

func (s *NovelService) List(ctx context.Context, q domain.NovelQuery) (domain.Page[domain.Novel], error) {
	validSort := q.Sort == "" || q.Sort == "trending" || q.Sort == "recent" || q.Sort == "popularity" || q.Sort == "score"
	if !validPage(q.Page, q.Limit) || len(q.Keyword) > 200 || strings.ContainsAny(q.Keyword, "\x00\r\n") || !validSort {
		return domain.Page[domain.Novel]{}, apperror.New(apperror.InvalidParameter, nil)
	}
	var out domain.Page[domain.Novel]
	k := fmt.Sprintf("micro_anime:v1:novel_list:%x", sha256.Sum256([]byte(fmt.Sprintf("%+v", q))))
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (domain.Page[domain.Novel], error) {
		res, err := s.provider.List(c, q)
		if err == nil && s.cache != nil && (len(res.Items) > 0 || strings.TrimSpace(q.Keyword) == "") {
			s.cache.Set(c, k, res)
		}
		return res, err
	})
}

func (s *NovelService) Detail(ctx context.Context, id string) (*domain.Novel, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	var out domain.Novel
	k := fmt.Sprintf("micro_anime:v1:novel_detail:%s", id)
	if s.cache != nil && s.cache.Get(ctx, k, &out) {
		return &out, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.Novel, error) {
		res, err := s.provider.Detail(c, id)
		if err == nil && res != nil && s.cache != nil {
			s.cache.Set(c, k, *res)
		}
		return res, err
	})
}

func (s *NovelService) Chapters(ctx context.Context, id string, language string) ([]domain.NovelChapter, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if language == "" {
		language = "id"
	}
	k := fmt.Sprintf("micro_anime:v1:novel_chapters:%s:%s", id, language)
	var cached []domain.NovelChapter
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		return cached, nil
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) ([]domain.NovelChapter, error) {
		out, err := s.provider.Chapters(c, id, language)
		if err == nil && len(out) > 0 && s.cache != nil {
			if tc, ok := s.cache.(ttlCache); ok {
				tc.SetWithTTL(c, k, out, novelChapterCacheTTL)
			} else {
				s.cache.Set(c, k, out)
			}
		}
		return out, err
	})
}

func (s *NovelService) Chapter(ctx context.Context, id string, chapterNumber int, language string) (*domain.ChapterContent, error) {
	if !ValidID(id) {
		return nil, apperror.New(apperror.InvalidAnimeID, nil)
	}
	if chapterNumber < 1 || chapterNumber > 100000 {
		return nil, apperror.New(apperror.InvalidParameter, nil)
	}
	if language == "" {
		language = "id"
	}
	k := novelChapterKey(id, language, chapterNumber)
	fk := novelChapterFailureKey(id, language, chapterNumber)
	var cached domain.ChapterContent
	if s.cache != nil && s.cache.Get(ctx, k, &cached) {
		return &cached, nil
	}
	var failed bool
	if s.cache != nil && s.cache.Get(ctx, fk, &failed) && failed {
		return nil, apperror.New(apperror.DataNotFound, nil)
	}
	return doSingleflight(ctx, &s.group, k, func(c context.Context) (*domain.ChapterContent, error) {
		out, err := s.provider.Chapter(c, id, chapterNumber, language)
		if err != nil {
			slog.Warn("novel chapter read failed", "novelId", id, "chapter", chapterNumber, "language", language,
				"responseCode", apperror.Map(err).Code, "error", err.Error())
			if tc, ok := s.cache.(ttlCache); ok {
				tc.SetWithTTL(c, fk, true, novelChapterFailureTTL)
			}
		}
		if err == nil && out != nil && !out.SkipCache && s.cache != nil {
			if tc, ok := s.cache.(ttlCache); ok {
				tc.SetWithTTL(c, k, *out, novelChapterCacheTTL)
			} else {
				s.cache.Set(c, k, *out)
			}
		}
		return out, err
	})
}

func (s *NovelService) SaveChapter(ctx context.Context, novelID string, chapterNumber int, language string, title string, paragraphs []string) error {
	if s.provider == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	if !ValidID(novelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if chapterNumber < 1 || chapterNumber > 100000 || len(paragraphs) == 0 {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	if language != "id" && language != "en" {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = fmt.Sprintf("Chapter %d", chapterNumber)
	}
	content := domain.ChapterContent{
		NovelID:       novelID,
		ChapterNumber: chapterNumber,
		Language:      language,
		Title:         title,
		Paragraphs:    paragraphs,
	}
	if err := s.provider.SaveChapter(ctx, &content); err != nil {
		return err
	}
	s.deleteCache(ctx, fmt.Sprintf("micro_anime:v1:novel_chapters:%s:%s", novelID, language))
	s.deleteCache(ctx, novelChapterKey(novelID, language, chapterNumber))
	s.deleteCache(ctx, novelChapterFailureKey(novelID, language, chapterNumber))
	return nil
}

func (s *NovelService) SaveChapters(ctx context.Context, novelID string, language string, batch []domain.NovelChapterInput) error {
	if s.provider == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	if !ValidID(novelID) {
		return apperror.New(apperror.InvalidAnimeID, nil)
	}
	if language != "id" && language != "en" {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	if len(batch) == 0 || len(batch) > 500 {
		return apperror.New(apperror.InvalidParameter, nil)
	}
	contents := make([]domain.ChapterContent, 0, len(batch))
	for _, item := range batch {
		if item.ChapterNumber < 1 || item.ChapterNumber > 100000 || len(item.Paragraphs) == 0 {
			return apperror.New(apperror.InvalidParameter, nil)
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = fmt.Sprintf("Chapter %d", item.ChapterNumber)
		}
		contents = append(contents, domain.ChapterContent{
			NovelID:       novelID,
			ChapterNumber: item.ChapterNumber,
			Language:      language,
			Title:         title,
			Paragraphs:    item.Paragraphs,
		})
	}
	if err := s.provider.SaveChapters(ctx, contents); err != nil {
		return err
	}
	s.deleteCache(ctx, fmt.Sprintf("micro_anime:v1:novel_chapters:%s:%s", novelID, language))
	for _, item := range contents {
		s.deleteCache(ctx, novelChapterKey(novelID, language, item.ChapterNumber))
		s.deleteCache(ctx, novelChapterFailureKey(novelID, language, item.ChapterNumber))
	}
	return nil
}
