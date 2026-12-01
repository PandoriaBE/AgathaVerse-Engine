package app

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/platform/apperror"
	"time"
)

type measuredMetadata struct {
	domain.MetadataProvider
	metrics *observability.Metrics
}

func (m measuredMetadata) List(ctx context.Context, q domain.ListQuery) (out domain.Page[domain.Anime], err error) {
	start := time.Now()
	defer func() { m.metrics.Provider("anilist", string(apperror.Map(err).Code), time.Since(start).Seconds()) }()
	return m.MetadataProvider.List(ctx, q)
}
func (m measuredMetadata) Detail(ctx context.Context, id string) (out *domain.Anime, err error) {
	start := time.Now()
	defer func() { m.metrics.Provider("anilist", string(apperror.Map(err).Code), time.Since(start).Seconds()) }()
	return m.MetadataProvider.Detail(ctx, id)
}
func (m measuredMetadata) Studios(ctx context.Context, q domain.StudioQuery) (out domain.Page[domain.Studio], err error) {
	start := time.Now()
	defer func() { m.metrics.Provider("anilist", string(apperror.Map(err).Code), time.Since(start).Seconds()) }()
	return m.MetadataProvider.Studios(ctx, q)
}

type measuredEpisodes struct {
	domain.EpisodeProvider
	metrics *observability.Metrics
}

func (m measuredEpisodes) Episodes(ctx context.Context, id string) (out []domain.Episode, err error) {
	start := time.Now()
	defer func() { m.metrics.Provider("anilist", string(apperror.Map(err).Code), time.Since(start).Seconds()) }()
	return m.EpisodeProvider.Episodes(ctx, id)
}
