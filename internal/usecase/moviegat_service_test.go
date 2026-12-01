package usecase

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"micro_anime/internal/domain"
	"micro_anime/internal/platform/apperror"
	"micro_anime/internal/platform/streamtoken"
)

type stubMoviegatCatalog struct {
	items  []domain.Moviegat
	detail map[string]*domain.Moviegat
}

func (s *stubMoviegatCatalog) List(ctx context.Context, q domain.MoviegatQuery) (domain.Page[domain.Moviegat], error) {
	if q.Keyword != "" {
		var matched []domain.Moviegat
		for _, item := range s.items {
			if strings.Contains(strings.ToLower(item.Title), strings.ToLower(q.Keyword)) {
				matched = append(matched, item)
			}
		}
		return domain.Page[domain.Moviegat]{Items: matched, Page: q.Page, Limit: q.Limit, Total: len(matched), TotalPages: 1}, nil
	}
	return domain.Page[domain.Moviegat]{Items: s.items, Page: q.Page, Limit: q.Limit, Total: len(s.items), TotalPages: 1}, nil
}
func (s *stubMoviegatCatalog) Detail(ctx context.Context, id string) (*domain.Moviegat, error) {
	if m, ok := s.detail[id]; ok {
		return m, nil
	}
	return nil, apperror.New(apperror.DataNotFound, nil)
}
func (s *stubMoviegatCatalog) DetailTV(ctx context.Context, id string) (*domain.Moviegat, error) {
	return s.Detail(ctx, id)
}
func (s *stubMoviegatCatalog) TVEpisodes(ctx context.Context, seriesID string, season int) ([]domain.MoviegatEpisode, error) {
	return []domain.MoviegatEpisode{{MovieID: seriesID, Season: season, Episode: 1, Title: "Episode 1"}}, nil
}
func (s *stubMoviegatCatalog) Genres(ctx context.Context) ([]string, error) {
	return []string{"Aksi", "Drama"}, nil
}

type memMoviegatStreamRepo struct {
	rows       map[string]*domain.MoviegatStreamRecord
	seriesRows map[string]*domain.MoviegatStreamRecord
}

func (m *memMoviegatStreamRepo) GetMoviegatStream(ctx context.Context, movieID string) (*domain.MoviegatStreamRecord, error) {
	return m.rows[movieID], nil
}
func (m *memMoviegatStreamRepo) HasMoviegatStream(ctx context.Context, movieID string) (bool, error) {
	_, ok := m.rows[movieID]
	return ok, nil
}
func (m *memMoviegatStreamRepo) ListMoviegatStreamIDs(ctx context.Context, movieIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	for _, id := range movieIDs {
		if _, ok := m.rows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}
func (m *memMoviegatStreamRepo) SaveMoviegatStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if m.rows == nil {
		m.rows = make(map[string]*domain.MoviegatStreamRecord)
	}
	m.rows[rec.MovieID] = rec
	return nil
}
func (m *memMoviegatStreamRepo) GetMoviegatSeriesStream(ctx context.Context, seriesID string, season, episode int) (*domain.MoviegatStreamRecord, error) {
	return m.seriesRows[seriesID], nil
}
func (m *memMoviegatStreamRepo) HasMoviegatSeriesStream(ctx context.Context, seriesID string) (bool, error) {
	_, ok := m.seriesRows[seriesID]
	return ok, nil
}
func (m *memMoviegatStreamRepo) ListMoviegatSeriesStreamIDs(ctx context.Context, seriesIDs []string) (map[string]bool, error) {
	out := make(map[string]bool)
	for _, id := range seriesIDs {
		if _, ok := m.seriesRows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}
func (m *memMoviegatStreamRepo) ListMoviegatSeriesStreamEpisodes(ctx context.Context, seriesID string, season int) (map[int]bool, error) {
	out := make(map[int]bool)
	if r, ok := m.seriesRows[seriesID]; ok && r.Season == season {
		out[r.Episode] = true
	}
	return out, nil
}
func (m *memMoviegatStreamRepo) SaveMoviegatSeriesStream(ctx context.Context, rec *domain.MoviegatStreamRecord) error {
	if m.seriesRows == nil {
		m.seriesRows = make(map[string]*domain.MoviegatStreamRecord)
	}
	m.seriesRows[rec.MovieID] = rec
	return nil
}

type memMoviegatSubStore struct {
	data map[string]string
}

func (m *memMoviegatSubStore) GetSubtitleContent(ctx context.Context, animeID string, episode int, lang string) (string, bool, error) {
	v, ok := m.data[animeID+":"+lang]
	return v, ok, nil
}

type stubMoviegatExtSub struct {
	byIMDB map[string][]domain.Subtitle
}

func (s *stubMoviegatExtSub) LookupMovieByIMDB(ctx context.Context, imdbID string) []domain.Subtitle {
	return s.byIMDB[imdbID]
}
func (s *stubMoviegatExtSub) LookupSeriesByIMDB(ctx context.Context, imdbID string, season, episode int) []domain.Subtitle {
	return s.byIMDB[imdbID]
}

func TestMoviegatServiceStreamAndSubtitles(t *testing.T) {
	sealer := streamtoken.New("test-secret-key-for-moviegat-unit-tests-123456")
	catalog := &stubMoviegatCatalog{
		items: []domain.Moviegat{{MovieID: "496243", Title: "Parasite"}},
		detail: map[string]*domain.Moviegat{
			"496243": {MovieID: "496243", IMDBID: "tt6751668", Title: "Parasite"},
			"100001": {MovieID: "100001", IMDBID: "tt0000001", Title: "EnglishOnly"},
			"100002": {MovieID: "100002", IMDBID: "tt0000002", Title: "NoSub"},
		},
	}
	repo := &memMoviegatStreamRepo{}
	subStore := &memMoviegatSubStore{data: map[string]string{}}
	extSub := &stubMoviegatExtSub{
		byIMDB: map[string][]domain.Subtitle{
			"tt6751668": {
				{Language: "Indonesian", URL: "https://subs.example.com/parasite-id.srt"},
				{Language: "English", URL: "https://subs.example.com/parasite-en.srt"},
			},
			"tt0000001": {
				{Language: "English", URL: "https://subs.example.com/en-only.srt"},
			},
		},
	}

	svc := NewMoviegatService(catalog, repo, subStore, extSub, sealer, "https://pandoria.web.id", nil)
	ctx := context.Background()

	// Before saving stream -> DNF and hasStream=false
	if _, err := svc.Stream(ctx, "496243", "1080p"); apperror.Map(err).Code != apperror.DataNotFound {
		t.Fatalf("expected DNF before stream save, got %v", err)
	}
	listPage, err := svc.List(ctx, domain.MoviegatQuery{Page: 1, Limit: 20})
	if err != nil || len(listPage.Items) != 1 || listPage.Items[0].HasStream {
		t.Fatalf("expected hasStream=false before save, got %+v err=%v", listPage.Items, err)
	}

	// Save multi-quality stream
	err = svc.SaveStream(ctx, &domain.MoviegatStreamRecord{
		MovieID:   "496243",
		StreamURL: "https://cdn.example.com/parasite/1080.m3u8",
		Quality:   "1080p",
		QualityStreams: map[string]domain.MoviegatQualitySource{
			"720p":  {URL: "https://cdn.example.com/parasite/720.m3u8"},
			"1080p": {URL: "https://cdn.example.com/parasite/1080.m3u8"},
			"480p":  {URL: "https://cdn.example.com/parasite/480.m3u8"},
		},
	})
	if err != nil {
		t.Fatalf("SaveStream failed: %v", err)
	}

	// List & Detail now report hasStream=true
	listPage, err = svc.List(ctx, domain.MoviegatQuery{Page: 1, Limit: 20})
	if err != nil || !listPage.Items[0].HasStream {
		t.Fatalf("expected hasStream=true in list after save")
	}
	det, err := svc.Detail(ctx, "496243")
	if err != nil || !det.HasStream {
		t.Fatalf("expected hasStream=true in detail after save")
	}

	// Qualities sorted descending
	qs, err := svc.Qualities(ctx, "496243")
	if err != nil || strings.Join(qs, ",") != "1080p,720p,480p" {
		t.Fatalf("unexpected qualities: %v err=%v", qs, err)
	}

	// Stream returns sealed opaque token (no upstream CDN URL leaked)
	st, err := svc.Stream(ctx, "496243", "720p")
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if st.Quality != "720p" || strings.Contains(st.URL, "cdn.example.com") {
		t.Fatalf("expected sealed 720p proxy URL, got %+v", st)
	}
	parsed, _ := url.Parse(st.URL)
	payload, err := sealer.Open(parsed.Query().Get("t"))
	if err != nil || payload.URL != "https://cdn.example.com/parasite/720.m3u8" {
		t.Fatalf("unexpected sealed payload: %+v err=%v", payload, err)
	}

	// Subtitles: native Indonesian + English tracks -> returns BOTH Indonesian and English
	subs, err := svc.Subtitles(ctx, "496243")
	if err != nil || len(subs) != 2 || subs[0].Language != "Indonesian" || subs[1].Language != "English" {
		t.Fatalf("expected Indonesian and English subtitles, got %+v err=%v", subs, err)
	}
	if strings.Contains(subs[0].URL, "subs.example.com") || strings.Contains(subs[1].URL, "subs.example.com") {
		t.Fatalf("upstream subtitle URL leaked: %+v", subs)
	}
	subParsed, _ := url.Parse(subs[0].URL)
	subPayload, err := sealer.Open(subParsed.Query().Get("t"))
	if err != nil || subPayload.Source != "id" || subPayload.Lang != "id" || subPayload.AnimeID != "mg:496243" {
		t.Fatalf("unexpected native id subtitle payload: %+v err=%v", subPayload, err)
	}
	subEnParsed, _ := url.Parse(subs[1].URL)
	subEnPayload, err := sealer.Open(subEnParsed.Query().Get("t"))
	if err != nil || subEnPayload.Source != "en" || subEnPayload.Lang != "en" || subEnPayload.AnimeID != "mg:496243" {
		t.Fatalf("unexpected native en subtitle payload: %+v err=%v", subEnPayload, err)
	}

	// Subtitles: English-only -> returns BOTH Indonesian (auto-translate from en) and English (native en)
	enSubs, err := svc.Subtitles(ctx, "100001")
	if err != nil || len(enSubs) != 2 || enSubs[0].Language != "Indonesian" || enSubs[1].Language != "English" {
		t.Fatalf("expected Indonesian+English subtitles from en-only source, got %+v err=%v", enSubs, err)
	}
	enParsed, _ := url.Parse(enSubs[0].URL)
	enPayload, err := sealer.Open(enParsed.Query().Get("t"))
	if err != nil || enPayload.Source != "en" || enPayload.Lang != "id" || enPayload.AnimeID != "mg:100001" {
		t.Fatalf("unexpected en->id subtitle payload: %+v err=%v", enPayload, err)
	}

	// Subtitles: Other-language-only (e.g. Turkish Dabbe) -> returns BOTH Indonesian and English (Source="auto")
	catalog.detail["100003"] = &domain.Moviegat{MovieID: "100003", IMDBID: "tt0000003", Title: "Dabbe Turkish Only"}
	extSub.byIMDB["tt0000003"] = []domain.Subtitle{{Language: "tur", URL: "https://subs.example.com/dabbe-tr.srt"}}
	trSubs, err := svc.Subtitles(ctx, "100003")
	if err != nil || len(trSubs) != 2 || trSubs[0].Language != "Indonesian" || trSubs[1].Language != "English" {
		t.Fatalf("expected Indonesian+English subtitles from Turkish fallback, got %+v err=%v", trSubs, err)
	}
	trIDParsed, _ := url.Parse(trSubs[0].URL)
	trIDPayload, err := sealer.Open(trIDParsed.Query().Get("t"))
	if err != nil || trIDPayload.Source != "auto" || trIDPayload.Lang != "id" {
		t.Fatalf("unexpected tur->id payload: %+v err=%v", trIDPayload, err)
	}
	trENParsed, _ := url.Parse(trSubs[1].URL)
	trENPayload, err := sealer.Open(trENParsed.Query().Get("t"))
	if err != nil || trENPayload.Source != "auto" || trENPayload.Lang != "en" {
		t.Fatalf("unexpected tur->en payload: %+v err=%v", trENPayload, err)
	}

	// Subtitles: DB permanent cache hit -> URL="cache://db" for cached track
	subStore.data["mg:496243:id"] = "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nHalo"
	subStore.data["mg:496243:en"] = "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nHello"
	cachedSubs, err := svc.Subtitles(ctx, "496243")
	if err != nil || len(cachedSubs) != 2 {
		t.Fatalf("expected 2 cached subtitles (id+en), got %+v err=%v", cachedSubs, err)
	}
	cParsed, _ := url.Parse(cachedSubs[0].URL)
	cPayload, err := sealer.Open(cParsed.Query().Get("t"))
	if err != nil || cPayload.URL != "cache://db" {
		t.Fatalf("expected cache://db payload, got %+v err=%v", cPayload, err)
	}

	// Subtitles: none available -> SNA
	if _, err := svc.Subtitles(ctx, "100002"); apperror.Map(err).Code != apperror.SubtitleUnavailable {
		t.Fatalf("expected SNA when no subtitle exists, got %v", err)
	}
}

type stubMoviegatResolver struct {
	movieCalls   int
	seriesCalls  int
	movieRecord  *domain.MoviegatStreamRecord
	seriesRecord *domain.MoviegatStreamRecord
	movieErr     error
	seriesErr    error
}

func (s *stubMoviegatResolver) ResolveMovieStream(ctx context.Context, movie *domain.Moviegat) (*domain.MoviegatStreamRecord, error) {
	s.movieCalls++
	return s.movieRecord, s.movieErr
}

func (s *stubMoviegatResolver) ResolveSeriesStream(ctx context.Context, series *domain.Moviegat, season, episode int) (*domain.MoviegatStreamRecord, error) {
	s.seriesCalls++
	return s.seriesRecord, s.seriesErr
}

func TestMoviegatService_CacheMiss_AutomaticResolution(t *testing.T) {
	sealer := streamtoken.New("test-secret-key-for-moviegat-resolver-tests-987654")
	catalog := &stubMoviegatCatalog{
		detail: map[string]*domain.Moviegat{
			"500001": {MovieID: "500001", Title: "Interstellar", Year: 2014},
			"94605":  {MovieID: "94605", Title: "Crash Landing on You", Year: 2019},
		},
	}
	repo := &memMoviegatStreamRepo{}
	resolver := &stubMoviegatResolver{
		movieRecord: &domain.MoviegatStreamRecord{
			MovieID:   "500001",
			StreamURL: "https://stream.example.com/interstellar.m3u8",
			Quality:   "1080p",
			QualityStreams: map[string]domain.MoviegatQualitySource{
				"1080p": {URL: "https://stream.example.com/interstellar-1080.m3u8"},
				"720p":  {URL: "https://stream.example.com/interstellar-720.m3u8"},
			},
		},
		seriesRecord: &domain.MoviegatStreamRecord{
			MovieID:   "94605",
			Season:    1,
			Episode:   1,
			StreamURL: "https://stream.example.com/cloy-s1e1.m3u8",
			Quality:   "720p",
			QualityStreams: map[string]domain.MoviegatQualitySource{
				"720p": {URL: "https://stream.example.com/cloy-720.m3u8"},
			},
		},
	}

	svc := NewMoviegatService(catalog, repo, nil, nil, sealer, "https://pandoria.web.id", nil)
	svc.SetResolver(resolver)
	ctx := context.Background()

	// 0. Before any DB save, already-aired movie with active auto-resolver reports HasStream=true.
	unsavedDetail, err := svc.Detail(ctx, "500001")
	if err != nil || !unsavedDetail.HasStream {
		t.Fatalf("expected unsaved aired movie with active resolver to report HasStream=true, got %+v err=%v", unsavedDetail, err)
	}

	// 1. Movie Cache Miss -> Triggers Resolver -> Saves to Repo
	st, err := svc.Stream(ctx, "500001", "1080p")
	if err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}
	if st == nil || !strings.Contains(st.URL, "/stream/proxy") || !strings.Contains(st.URL, "?t=") || st.Format == "" {
		t.Fatalf("expected sealed stream URL, got %+v", st)
	}
	if resolver.movieCalls != 1 {
		t.Fatalf("expected 1 resolver call, got %d", resolver.movieCalls)
	}

	// 2. Movie Cache Hit -> Does NOT trigger Resolver again
	st2, err := svc.Stream(ctx, "500001", "720p")
	if err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}
	if st2.Quality != "720p" {
		t.Fatalf("expected 720p quality, got %s", st2.Quality)
	}
	if resolver.movieCalls != 1 {
		t.Fatalf("expected resolver calls to stay 1, got %d", resolver.movieCalls)
	}

	// 3. Series Cache Miss -> Triggers Resolver -> Saves to Series Repo
	sst, err := svc.SeriesStream(ctx, "94605", 1, 1, "720p")
	if err != nil {
		t.Fatalf("unexpected series stream error: %v", err)
	}
	if sst == nil || !strings.Contains(sst.URL, "/stream/proxy") || !strings.Contains(sst.URL, "?t=") || sst.Format == "" {
		t.Fatalf("expected sealed series stream URL, got %+v", sst)
	}
	if resolver.seriesCalls != 1 {
		t.Fatalf("expected 1 series resolver call, got %d", resolver.seriesCalls)
	}

	// 4. Series Cache Hit -> Does NOT trigger Resolver again
	sst2, err := svc.SeriesStream(ctx, "94605", 1, 1, "auto")
	if err != nil {
		t.Fatalf("unexpected series stream error: %v", err)
	}
	if sst2.Quality != "720p" {
		t.Fatalf("expected 720p quality, got %s", sst2.Quality)
	}
	if resolver.seriesCalls != 1 {
		t.Fatalf("expected series resolver calls to stay 1, got %d", resolver.seriesCalls)
	}

	// 5. DB-backed HasStream: true for saved movie/episode, false for unsaved
	movieDetail, err := svc.Detail(ctx, "500001")
	if err != nil || !movieDetail.HasStream {
		t.Fatalf("expected HasStream=true for saved movie in DB, got %+v err=%v", movieDetail, err)
	}
	eps, err := svc.Episodes(ctx, "94605", 1)
	if err != nil || len(eps) == 0 || !eps[0].HasStream {
		t.Fatalf("expected HasStream=true for saved episode in DB, got %+v err=%v", eps, err)
	}

	// 6. Released vs future unreleased content helper check.
	if !isAiredContent("2010-07-16", 2010, "RELEASED") {
		t.Fatal("expected released 2010 movie to report aired=true")
	}
	if isAiredContent("2099-12-31", 2099, "PLANNED") {
		t.Fatal("expected future unreleased movie to report aired=false")
	}
}

func TestMoviegatService_SearchKeywordNormalization(t *testing.T) {
	catalog := &stubMoviegatCatalog{
		items: []domain.Moviegat{
			{MovieID: "1474861", Title: "Harusnya Horror", Year: 2026},
		},
	}
	svc := NewMoviegatService(catalog, nil, nil, nil, nil, "", nil)
	// Search with 1 'r' ("Harusnya Horor")
	page, err := svc.List(context.Background(), domain.MoviegatQuery{
		Keyword: "Harusnya Horor",
		Page:    1,
		Limit:   10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].MovieID != "1474861" {
		t.Fatalf("expected Harusnya Horror to be found with normalized spelling, got %+v", page.Items)
	}

	// Search with preposition "di" ("Petaka di Gunung Welirang")
	catalog.items = append(catalog.items, domain.Moviegat{
		MovieID: "1630865", Title: "Petaka Gunung Welirang", Year: 2026,
	})
	p2, err := svc.List(context.Background(), domain.MoviegatQuery{
		Keyword: "petaka di gunung welirang",
		Page:    1,
		Limit:   10,
	})
	if err != nil || len(p2.Items) != 1 || p2.Items[0].MovieID != "1630865" {
		t.Fatalf("expected Petaka Gunung Welirang to be found with stripped preposition, got %+v err=%v", p2.Items, err)
	}
}

type negTrackingMoviegatResolver struct {
	movieErr    error
	seriesErr   error
	movieNeg    map[string]bool
	seriesEpNeg map[string]bool
}

func (r *negTrackingMoviegatResolver) ResolveMovieStream(ctx context.Context, movie *domain.Moviegat) (*domain.MoviegatStreamRecord, error) {
	if r.movieErr != nil {
		if r.movieNeg == nil {
			r.movieNeg = make(map[string]bool)
		}
		r.movieNeg[movie.MovieID] = true
		return nil, r.movieErr
	}
	return nil, apperror.New(apperror.DataNotFound, nil)
}

func (r *negTrackingMoviegatResolver) ResolveSeriesStream(ctx context.Context, series *domain.Moviegat, season, episode int) (*domain.MoviegatStreamRecord, error) {
	if r.seriesErr != nil {
		if r.seriesEpNeg == nil {
			r.seriesEpNeg = make(map[string]bool)
		}
		r.seriesEpNeg[series.MovieID] = true
		return nil, r.seriesErr
	}
	return nil, apperror.New(apperror.DataNotFound, nil)
}

func (r *negTrackingMoviegatResolver) IsMovieStreamUnavailable(movieID string) bool {
	return r.movieNeg[movieID]
}

func (r *negTrackingMoviegatResolver) IsSeriesEpisodeStreamUnavailable(seriesID string, season, episode int) bool {
	return r.seriesEpNeg[seriesID]
}

func (r *negTrackingMoviegatResolver) ClearMovieNegativeCache(movieID string) {
	delete(r.movieNeg, movieID)
}

func (r *negTrackingMoviegatResolver) ClearSeriesEpisodeNegativeCache(seriesID string, season, episode int) {
	delete(r.seriesEpNeg, seriesID)
}

func TestMoviegatService_StreamStatusAndNegativeCacheSync(t *testing.T) {
	ctx := context.Background()
	movie := domain.Moviegat{
		MovieID:     "1541802",
		MediaType:   "movie",
		Title:       "Operasi Pesta Copet",
		Status:      "RELEASED",
		ReleaseDate: "2026-08-27",
		Year:        2026,
	}
	catalog := &stubMoviegatCatalog{
		items:  []domain.Moviegat{movie},
		detail: map[string]*domain.Moviegat{"1541802": &movie},
	}
	repo := &memMoviegatStreamRepo{}
	resolver := &negTrackingMoviegatResolver{
		movieErr:  apperror.New(apperror.DataNotFound, nil),
		seriesErr: apperror.New(apperror.DataNotFound, nil),
	}
	svc := NewMoviegatService(catalog, repo, nil, nil, streamtoken.New("secret"), "https://pandoria.web.id", nil)
	svc.SetResolver(resolver)

	// 1. Before any DNF attempt: released movie not in DB -> on_demand
	detail, err := svc.Detail(ctx, "1541802")
	if err != nil {
		t.Fatalf("detail err: %v", err)
	}
	if !detail.HasStream || detail.StreamStatus != domain.StreamStatusOnDemand {
		t.Fatalf("expected HasStream=true streamStatus=on_demand before DNF, got hasStream=%v streamStatus=%q", detail.HasStream, detail.StreamStatus)
	}

	// 2. Stream resolve fails with DNF -> marks unavailable
	if _, err := svc.Stream(ctx, "1541802", "auto"); err == nil {
		t.Fatal("expected DNF error from Stream")
	}

	// 3. After DNF: Detail and List both report hasStream=false, streamStatus=unavailable
	detail, err = svc.Detail(ctx, "1541802")
	if err != nil {
		t.Fatalf("detail after DNF err: %v", err)
	}
	if detail.HasStream || detail.StreamStatus != domain.StreamStatusUnavailable {
		t.Fatalf("expected HasStream=false streamStatus=unavailable after DNF, got hasStream=%v streamStatus=%q", detail.HasStream, detail.StreamStatus)
	}
	page, err := svc.List(ctx, domain.MoviegatQuery{Keyword: "Operasi Pesta Copet", Page: 1, Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("list after DNF err=%v items=%+v", err, page.Items)
	}
	if page.Items[0].HasStream || page.Items[0].StreamStatus != domain.StreamStatusUnavailable {
		t.Fatalf("expected list item HasStream=false streamStatus=unavailable, got hasStream=%v streamStatus=%q", page.Items[0].HasStream, page.Items[0].StreamStatus)
	}

	// 4. Saving manual stream clears negative cache and flips to ready
	err = svc.SaveStream(ctx, &domain.MoviegatStreamRecord{
		MovieID:   "1541802",
		StreamURL: "https://cdn.example.com/opc.m3u8",
		Quality:   "1080p",
	})
	if err != nil {
		t.Fatalf("SaveStream err: %v", err)
	}
	detail, err = svc.Detail(ctx, "1541802")
	if err != nil {
		t.Fatalf("detail after SaveStream err: %v", err)
	}
	if !detail.HasStream || detail.StreamStatus != domain.StreamStatusReady {
		t.Fatalf("expected HasStream=true streamStatus=ready after SaveStream, got hasStream=%v streamStatus=%q", detail.HasStream, detail.StreamStatus)
	}
}


