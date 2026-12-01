package episode

import (
	"context"
	"fmt"
	"micro_anime/internal/domain"
)

type MetadataProvider interface {
	Detail(ctx context.Context, id string) (*domain.Anime, error)
}

type KitsuFinder interface {
	FindEpisodes(ctx context.Context, animeID string, titles []string, totalEpisodes int, year int) ([]domain.Episode, error)
}

type Provider struct {
	metadata domain.MetadataProvider
	upstream domain.EpisodeProvider
	kitsu    KitsuFinder
}

func NewProvider(m domain.MetadataProvider, u domain.EpisodeProvider, k KitsuFinder) *Provider {
	return &Provider{metadata: m, upstream: u, kitsu: k}
}

func isMismatched(eps []domain.Episode, anime *domain.Anime) bool {
	if len(eps) == 0 {
		return true
	}
	if anime == nil {
		return false
	}
	minEp := eps[0].Episode
	maxEp := eps[0].Episode
	hasEp1 := false

	for _, ep := range eps {
		if ep.Episode < minEp {
			minEp = ep.Episode
		}
		if ep.Episode > maxEp {
			maxEp = ep.Episode
		}
		if ep.Episode == 1 {
			hasEp1 = true
		}
	}

	// Case 1: All episodes in upstream have numbers greater than totalEpisodes
	// (e.g. Solo Leveling S1: totalEpisodes 12, but episodes returned are 13..25)
	if anime.TotalEpisodes > 0 && minEp > anime.TotalEpisodes {
		return true
	}

	// Case 2: Multi-episode series has missing episode 1 (e.g. One Piece starts at 130)
	if anime.TotalEpisodes > 1 && !hasEp1 && minEp > 1 {
		return true
	}

	// Case 3: Long series has severely truncated list (e.g. Naruto Shippuden has 500 eps but only 32 eps returned)
	if anime.TotalEpisodes > 50 && len(eps) < anime.TotalEpisodes/2 {
		return true
	}

	return false
}

func (p *Provider) enrichEpisodes(id string, eps []domain.Episode, anime *domain.Anime) []domain.Episode {
	if anime == nil {
		return eps
	}
	defaultThumb := anime.Banner
	if defaultThumb == "" {
		defaultThumb = anime.CoverImage
	}
	defaultDurSec := anime.Duration * 60
	if defaultDurSec <= 0 {
		defaultDurSec = 1440
	}

	out := make([]domain.Episode, 0, len(eps))
	for _, ep := range eps {
		if anime.TotalEpisodes > 0 && ep.Episode > anime.TotalEpisodes {
			continue
		}
		if ep.Thumbnail == "" {
			ep.Thumbnail = defaultThumb
		}
		if ep.DurationSeconds <= 0 {
			ep.DurationSeconds = defaultDurSec
		}
		if ep.Title == "" {
			ep.Title = fmt.Sprintf("Episode %d", ep.Episode)
		}
		out = append(out, ep)
	}
	return out
}

type detailAndEpisodesProvider interface {
	DetailAndEpisodes(ctx context.Context, id string) (*domain.Anime, []domain.Episode, error)
}

func (p *Provider) Episodes(ctx context.Context, id string) ([]domain.Episode, error) {
	var aniDetail *domain.Anime
	var upstreamEps []domain.Episode
	var upstreamErr error

	// Fast path: fetch AniList detail + streamingEpisodes in a single GraphQL request.
	if combined, ok := p.upstream.(detailAndEpisodesProvider); ok {
		aniDetail, upstreamEps, upstreamErr = combined.DetailAndEpisodes(ctx, id)
		if aniDetail != nil && aniDetail.Status == "NOT_YET_RELEASED" {
			return []domain.Episode{}, nil
		}
	} else {
		if p.metadata != nil {
			aniDetail, _ = p.metadata.Detail(ctx, id)
		}

		// If anime is not yet released, it has 0 episodes
		if aniDetail != nil && aniDetail.Status == "NOT_YET_RELEASED" {
			return []domain.Episode{}, nil
		}

		if p.upstream != nil {
			upstreamEps, upstreamErr = p.upstream.Episodes(ctx, id)
		}
	}

	// If upstream had no errors and data is valid (not mismatched and not empty), return it
	if upstreamErr == nil && len(upstreamEps) > 0 && !isMismatched(upstreamEps, aniDetail) {
		return p.enrichEpisodes(id, upstreamEps, aniDetail), nil
	}

	// If mismatched, empty, or upstream errored: try Kitsu fallback
	if p.kitsu != nil && aniDetail != nil {
		titles := append([]string{aniDetail.Title}, aniDetail.AlternativeTitles...)
		kitsuEps, err := p.kitsu.FindEpisodes(ctx, id, titles, aniDetail.TotalEpisodes, aniDetail.Year)
		if err == nil && len(kitsuEps) > 0 {
			return p.enrichEpisodes(id, kitsuEps, aniDetail), nil
		}
	}

	// If both upstream and fallback had 0 episodes, but anime is already released/airing and has totalEpisodes > 0:
	// Synthesize episode list so users can browse and watch all episodes!
	if aniDetail != nil && aniDetail.TotalEpisodes > 0 && aniDetail.Status != "NOT_YET_RELEASED" {
		var synthetic []domain.Episode
		thumb := aniDetail.Banner
		if thumb == "" {
			thumb = aniDetail.CoverImage
		}
		durSec := aniDetail.Duration * 60
		if durSec <= 0 {
			durSec = 1440
		}
		for i := 1; i <= aniDetail.TotalEpisodes; i++ {
			synthetic = append(synthetic, domain.Episode{
				AnimeID:         id,
				Episode:         i,
				Title:           fmt.Sprintf("Episode %d", i),
				Thumbnail:       thumb,
				Site:            "Official",
				DurationSeconds: durSec,
			})
		}
		return synthetic, nil
	}

	// Never return mismatched episodes (e.g. S2 episodes on S1)
	if aniDetail != nil && isMismatched(upstreamEps, aniDetail) {
		return []domain.Episode{}, nil
	}

	// If kitsu fallback could not resolve, return whatever upstream had
	if upstreamErr != nil {
		return nil, upstreamErr
	}
	return upstreamEps, nil
}
