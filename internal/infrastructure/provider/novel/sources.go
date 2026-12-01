package novel

import (
	"context"
	"errors"
	"micro_anime/internal/domain"
	"time"
	"unicode"
)

// Chapter source adapters are proprietary and not part of the public
// distribution. The types below keep the provider contract intact; their
// constructors return nil, which the provider treats as "source disabled"
// (metadata keeps working, chapters come only from the database).

var errSourceUnavailable = errors.New("chapter source not available in this distribution")

var (
	knownENSlugs    = map[string]string{}
	knownENAltSlugs = map[string]string{}
	knownJPBooks   = map[string]JPBook{}
)

func hasCJKRunes(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// Scraper is the CJK chapter source adapter (disabled).
type Scraper struct{}

func NewScraper() *Scraper { return nil }

func (*Scraper) GetSlug(string) (string, bool)                  { return "", false }
func (*Scraper) RegisterSlug(string, string)                    {}
func (*Scraper) SearchSlug(context.Context, string) (string, error) { return "", errSourceUnavailable }
func (*Scraper) FetchFullChapter(context.Context, string, int) (string, []string, error) {
	return "", nil, errSourceUnavailable
}
func (*Scraper) FetchFullChapterWithSlug(context.Context, string, int) (string, []string, error) {
	return "", nil, errSourceUnavailable
}

// EnglishBook describes a resolved book from the EN chapter source adapter.
type EnglishBook struct {
	Source        string
	Slug          string
	Title         string
	TotalChapters int
	ExpiresAt     time.Time
}

// EnglishScraper is the EN chapter source adapter (disabled).
type EnglishScraper struct{}

func NewEnglishScraper() *EnglishScraper { return nil }

func (*EnglishScraper) ResolveBook(context.Context, string, []string) (*EnglishBook, error) {
	return nil, errSourceUnavailable
}
func (*EnglishScraper) FetchChapter(context.Context, string, []string, int) (string, []string, error) {
	return "", nil, errSourceUnavailable
}
func (*EnglishScraper) ListChapters(context.Context, string, []string, string) ([]domain.NovelChapter, error) {
	return nil, errSourceUnavailable
}

// JPBook describes a resolved book from the JP chapter source adapter.
type JPBook struct {
	Code          string
	Title         string
	TotalChapters int
	ExpiresAt     time.Time
}

// JPSource is the JP chapter source adapter (disabled).
type JPSource struct{}

func NewJPSource() *JPSource { return nil }

func (*JPSource) ResolveBook(context.Context, string, []string) (*JPBook, error) {
	return nil, errSourceUnavailable
}
func (*JPSource) FetchChapter(context.Context, string, []string, int) (string, []string, error) {
	return "", nil, errSourceUnavailable
}
func (*JPSource) ListChapters(context.Context, string, []string, string) ([]domain.NovelChapter, error) {
	return nil, errSourceUnavailable
}
