package usecase

import (
	"context"
	"errors"
	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"testing"
)

type metadataStub struct {
	err   error
	calls int
}

func (p *metadataStub) List(_ context.Context, q domain.ListQuery) (domain.Page[domain.Anime], error) {
	p.calls++
	return domain.Page[domain.Anime]{Items: []domain.Anime{{AnimeID: "20"}}, Page: q.Page, Limit: q.Limit}, p.err
}
func (p *metadataStub) Detail(context.Context, string) (*domain.Anime, error) {
	p.calls++
	return &domain.Anime{AnimeID: "20"}, p.err
}
func (p *metadataStub) Studios(context.Context, domain.StudioQuery) (domain.Page[domain.Studio], error) {
	p.calls++
	return domain.Page[domain.Studio]{Items: []domain.Studio{{ID: 569, Name: "MAPPA"}}}, p.err
}

type episodesStub struct{ err error }

func (p episodesStub) Episodes(context.Context, string) ([]domain.Episode, error) {
	return []domain.Episode{{AnimeID: "20", Episode: 1}, {AnimeID: "20", Episode: 3}}, p.err
}

type cacheDown struct{}

func (cacheDown) Get(context.Context, string, any) bool { return false }
func (cacheDown) Set(context.Context, string, any)      {}
func TestAnimeServices(t *testing.T) {
	p := &metadataStub{}
	s := NewAnimeService(p, episodesStub{}, cacheDown{})
	list, err := s.List(context.Background(), domain.ListQuery{Page: 1, Limit: 1})
	if err != nil || len(list.Items) != 1 || p.calls != 1 {
		t.Fatal(list, err)
	}
	a, err := s.Detail(context.Background(), "20")
	if err != nil || a.AnimeID != "20" {
		t.Fatal(a, err)
	}
	eps, err := s.Episodes(context.Background(), "20", 1, 1, "")
	if err != nil || len(eps.Items) != 1 || !eps.HasNextPage {
		t.Fatal(eps, err)
	}
	// Test order desc
	epsDesc, err := s.Episodes(context.Background(), "20", 1, 10, "desc")
	if err != nil || len(epsDesc.Items) != 2 || epsDesc.Items[0].Episode != 3 || epsDesc.Items[1].Episode != 1 {
		t.Fatalf("expected desc order [3, 1], got %+v", epsDesc.Items)
	}
	// Test order asc
	epsAsc, err := s.Episodes(context.Background(), "20", 1, 10, "asc")
	if err != nil || len(epsAsc.Items) != 2 || epsAsc.Items[0].Episode != 1 || epsAsc.Items[1].Episode != 3 {
		t.Fatalf("expected asc order [1, 3], got %+v", epsAsc.Items)
	}
	// Test invalid order
	_, err = s.Episodes(context.Background(), "20", 1, 10, "invalid")
	if apperror.Map(err).Code != "IVP" {
		t.Fatal("expected IVP for invalid order")
	}
	_, err = s.Episode(context.Background(), "20", 2)
	if apperror.Map(err).Code != "ENF" {
		t.Fatal(err)
	}
	ep, err := s.Episode(context.Background(), "20", 3)
	if err != nil || ep.Episode != 3 {
		t.Fatal(ep, err)
	}
	_, err = s.Episodes(context.Background(), "20", 100, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	p.err = apperror.New(apperror.MetadataTimeout, errors.New("timeout"))
	_, err = s.Detail(context.Background(), "20")
	if apperror.Map(err).Code != "MP1" {
		t.Fatal(err)
	}
	s = NewAnimeService(p, episodesStub{apperror.New(apperror.ExtractorUnavailable, nil)}, nil)
	_, err = s.Episodes(context.Background(), "20", 1, 10, "")
	if apperror.Map(err).Code != "AC2" {
		t.Fatal(err)
	}
	for _, q := range []domain.ListQuery{{Page: -1, Limit: 1}, {Page: 1, Limit: 101}} {
		_, err = s.List(context.Background(), q)
		if apperror.Map(err).Code != "IVP" {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"0", "-1", "20;rm -rf /", "$(whoami)", "999999999999999"} {
		_, err = s.Detail(context.Background(), id)
		if apperror.Map(err).Code != "AID" {
			t.Fatal(id, err)
		}
	}
}
