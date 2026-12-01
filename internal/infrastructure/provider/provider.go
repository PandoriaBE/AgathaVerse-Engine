package provider

import (
	"context"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
)

// Unavailable is an explicit capability boundary, never a simulated success.
type Unavailable struct{}

func (Unavailable) List(context.Context, domain.ListQuery) (domain.Page[domain.Anime], error) {
	return domain.Page[domain.Anime]{}, apperror.New(apperror.MetadataUnavailable, nil)
}
func (Unavailable) Detail(context.Context, string) (*domain.Anime, error) {
	return nil, apperror.New(apperror.MetadataUnavailable, nil)
}
func (Unavailable) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	return domain.Page[domain.Studio]{}, apperror.New(apperror.MetadataUnavailable, nil)
}
func (Unavailable) Episodes(context.Context, string) ([]domain.Episode, error) {
	return nil, apperror.New(apperror.MetadataUnavailable, nil)
}
func (Unavailable) Stream(context.Context, domain.PlaybackRequest) (*domain.Stream, error) {
	return nil, apperror.New(apperror.ExtractorUnavailable, nil)
}
func (Unavailable) Qualities(context.Context, domain.PlaybackRequest) ([]string, error) {
	return nil, apperror.New(apperror.QualityUnavailable, nil)
}
func (Unavailable) Subtitles(context.Context, domain.PlaybackRequest) ([]domain.Subtitle, error) {
	return nil, apperror.New(apperror.SubtitleUnavailable, nil)
}
func (Unavailable) Start(context.Context, string, domain.PlaybackRequest) (*domain.DownloadJob, error) {
	return nil, apperror.New(apperror.Forbidden, nil)
}
