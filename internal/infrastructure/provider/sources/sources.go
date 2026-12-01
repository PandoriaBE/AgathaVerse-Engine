// Package sources defines the adapter boundary between the AgathaVerse engine
// and third-party media sources.
//
// Concrete source adapters are proprietary and are not part of the public
// distribution. This package ships only the contracts and a no-op
// implementation, so the engine builds and runs with every source disabled:
// metadata, catalog, accounts, history, subtitles and analytics keep working,
// while playback endpoints report that no source is available.
package sources

import (
	"context"
	"os"
	"strings"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

// ExtractedStream is the normalized result a stream extractor adapter returns.
type ExtractedStream struct {
	Stream          *domain.Stream
	Qualities       []string
	QualityStreams  map[string]string
	QualityReferers map[string]string
	QualityAudios   map[string]string
	Subtitles       []domain.Subtitle
	Referer         string
	Audio           string
}

// Extractor resolves a playable stream for an anime episode.
type Extractor interface {
	Extract(ctx context.Context, title string, episode int) (*ExtractedStream, error)
}

// Unavailable is the public no-op adapter. It satisfies
// domain.MoviegatStreamResolver and always reports that no source exists.
type Unavailable struct{}

var _ domain.MoviegatStreamResolver = Unavailable{}

func (Unavailable) ResolveMovieStream(context.Context, *domain.Moviegat) (*domain.MoviegatStreamRecord, error) {
	return nil, apperror.New(apperror.DataNotFound, nil)
}

func (Unavailable) ResolveSeriesStream(context.Context, *domain.Moviegat, int, int) (*domain.MoviegatStreamRecord, error) {
	return nil, apperror.New(apperror.DataNotFound, nil)
}

// IsMovieStreamUnavailable lets catalog responses mark titles as not streamable.
func (Unavailable) IsMovieStreamUnavailable(string) bool { return true }

// IsSeriesEpisodeStreamUnavailable lets catalog responses mark episodes as not streamable.
func (Unavailable) IsSeriesEpisodeStreamUnavailable(string, int, int) bool { return true }

// Source-specific network hints are injected at deploy time and never
// committed. Empty values disable the related behaviour.
var (
	// DefaultReferer is the Referer sent to the primary anime stream origin.
	DefaultReferer = os.Getenv("SOURCE_DEFAULT_REFERER")
	// LegacyMirrorHost identifies a legacy mirror whose URLs encode quality in the path.
	LegacyMirrorHost = strings.ToLower(os.Getenv("SOURCE_LEGACY_MIRROR_HOST"))
)

// IsLegacyMirrorURL reports whether u points at the configured legacy mirror.
func IsLegacyMirrorURL(u string) bool {
	return LegacyMirrorHost != "" && strings.Contains(strings.ToLower(u), LegacyMirrorHost)
}
