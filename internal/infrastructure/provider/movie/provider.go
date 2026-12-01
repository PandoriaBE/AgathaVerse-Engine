package movie

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

type MetadataClient interface {
	MovieList(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error)
	MovieDetail(ctx context.Context, id string) (*domain.Movie, error)
}

type PlaybackProvider interface {
	Stream(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, error)
	Qualities(ctx context.Context, req domain.PlaybackRequest) ([]string, error)
	Subtitles(ctx context.Context, req domain.PlaybackRequest) ([]domain.Subtitle, error)
}

type Provider struct {
	metadata MetadataClient
	playback PlaybackProvider
}

func NewProvider(m MetadataClient, p PlaybackProvider) *Provider {
	return &Provider{metadata: m, playback: p}
}

func (p *Provider) List(ctx context.Context, q domain.MovieQuery) (domain.Page[domain.Movie], error) {
	if p.metadata == nil {
		return domain.Page[domain.Movie]{}, apperror.New(apperror.MetadataUnavailable, nil)
	}
	return p.metadata.MovieList(ctx, q)
}

func (p *Provider) Detail(ctx context.Context, id string) (*domain.Movie, error) {
	if p.metadata == nil {
		return nil, apperror.New(apperror.MetadataUnavailable, nil)
	}
	return p.metadata.MovieDetail(ctx, id)
}

type allPlaybackResolver interface {
	ResolveAll(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error)
}

func (p *Provider) Playback(ctx context.Context, req domain.PlaybackRequest) (*domain.Stream, []string, []domain.Subtitle, error) {
	if p.playback == nil {
		return nil, nil, nil, apperror.New(apperror.ExtractorUnavailable, nil)
	}
	req.Episode = 1
	if all, ok := p.playback.(allPlaybackResolver); ok {
		return all.ResolveAll(ctx, req)
	}
	stream, err := p.playback.Stream(ctx, req)
	if err != nil {
		return nil, nil, nil, err
	}
	qualities, _ := p.playback.Qualities(ctx, req)
	subtitles, _ := p.playback.Subtitles(ctx, req)
	return stream, qualities, subtitles, nil
}
