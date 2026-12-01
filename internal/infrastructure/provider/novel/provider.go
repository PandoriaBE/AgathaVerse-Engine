package novel

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sync/singleflight"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/provider/subtitle"
	"micro_anime/internal/platform/apperror"
	"sort"
	"strings"
	"sync"
	"time"
)

type MetadataClient interface {
	NovelList(ctx context.Context, q domain.NovelQuery) (domain.Page[domain.Novel], error)
	NovelDetail(ctx context.Context, id string) (*domain.Novel, error)
}

type Provider struct {
	metadata       MetadataClient
	translator     *subtitle.Translator
	repo           domain.NovelRepository
	scraper        *Scraper
	engScraper     *EnglishScraper
	jpSource *JPSource
	chapterGroup   singleflight.Group
}

func NewProvider(metadata MetadataClient, translator *subtitle.Translator, repo domain.NovelRepository) *Provider {
	return &Provider{
		metadata:       metadata,
		translator:     translator,
		repo:           repo,
		scraper:        NewScraper(),
		engScraper:     NewEnglishScraper(),
		jpSource: NewJPSource(),
	}
}

func (p *Provider) SetEnglishScraper(es *EnglishScraper) {
	p.engScraper = es
}

func (p *Provider) SetJPSource(ss *JPSource) {
	p.jpSource = ss
}

func buildNovelTitles(n *domain.Novel) []string {
	if n == nil {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return
		}
		k := strings.ToLower(trimmed)
		if !seen[k] {
			seen[k] = true
			out = append(out, trimmed)
		}
	}
	add(n.Title)
	for _, alt := range n.AlternativeTitles {
		add(alt)
	}
	return out
}

func sortCatalogMatches(items []domain.Novel, sortBy string) {
	sort.SliceStable(items, func(i, j int) bool {
		switch strings.ToLower(strings.TrimSpace(sortBy)) {
		case "score":
			if items[i].AverageScore != items[j].AverageScore {
				return items[i].AverageScore > items[j].AverageScore
			}
		case "recent":
			if items[i].Year != items[j].Year {
				return items[i].Year > items[j].Year
			}
		}
		if items[i].Popularity != items[j].Popularity {
			return items[i].Popularity > items[j].Popularity
		}
		return items[i].NovelID < items[j].NovelID
	})
}

type chapterLister interface {
	ListChapters(ctx context.Context, novelID string, language string) ([]domain.NovelChapter, error)
}

func normNovelKey(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = strings.TrimSuffix(s, " (light novel)")
	s = strings.TrimSuffix(s, " (novel)")
	s = strings.TrimSuffix(s, " (web novel)")
	return strings.TrimSpace(s)
}

func (p *Provider) hasReadableSource(ctx context.Context, item domain.Novel) bool {
	if findInCatalog(item.NovelID) != nil {
		return true
	}
	if knownENSlugs[item.NovelID] != "" || knownENAltSlugs[item.NovelID] != "" {
		return true
	}
	if _, ok := knownJPBooks[item.NovelID]; ok {
		return true
	}
	if p.scraper != nil {
		if _, ok := p.scraper.GetSlug(item.NovelID); ok {
			return true
		}
	}
	if lister, ok := p.repo.(chapterLister); ok {
		if rows, err := lister.ListChapters(ctx, item.NovelID, "id"); err == nil && len(rows) > 0 {
			return true
		}
	}

	titles := buildNovelTitles(&item)
	if len(titles) == 0 {
		return false
	}

	probeCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()

	// Fast JP source check first if title has Japanese runes (official JSON API ~200ms).
	if p.jpSource != nil {
		if b, err := p.jpSource.ResolveBook(probeCtx, item.NovelID, titles); err == nil && b != nil && b.TotalChapters > 0 {
			return true
		}
	}
	if p.engScraper != nil {
		if b, err := p.engScraper.ResolveBook(probeCtx, item.NovelID, titles); err == nil && b != nil && b.TotalChapters > 0 {
			return true
		}
	}
	return false
}

func (p *Provider) filterReadableNovels(ctx context.Context, items []domain.Novel) []domain.Novel {
	if len(items) == 0 {
		return items
	}
	// If all external scrapers were explicitly disabled (nil), do not drop metadata items.
	if p.engScraper == nil && p.jpSource == nil && p.scraper == nil {
		return items
	}
	okFlags := make([]bool, len(items))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		go func(idx int, n domain.Novel) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			okFlags[idx] = p.hasReadableSource(ctx, n)
		}(i, item)
	}
	wg.Wait()

	out := make([]domain.Novel, 0, len(items))
	for i, item := range items {
		if okFlags[i] {
			out = append(out, item)
		}
	}
	return out
}

func (p *Provider) List(ctx context.Context, q domain.NovelQuery) (domain.Page[domain.Novel], error) {
	var allCatMatches []domain.Novel
	var catMatches []domain.Novel
	hasFilter := q.Keyword != "" || len(q.Genres) > 0 || q.Status != "" || len(q.Authors) > 0 || q.Country != "" || q.Format != "" || len(q.Formats) > 0
	includeCatalogOnBrowse := q.Sort == "trending" || q.Sort == "recent" || q.Sort == "popularity" || q.Sort == "score" || q.Sort == ""
	if q.Page <= 1 && (hasFilter || includeCatalogOnBrowse) {
		allCatMatches = searchCatalog(q)
		sortCatalogMatches(allCatMatches, q.Sort)
		catMatches = allCatMatches
		// On unfiltered browse (e.g. /trending, /recent), cap curated showcase to half of the page
		// so readable AniList light novels (JP source/EN source/EN source) appear alongside curated web novels.
		if !hasFilter && q.Limit > 0 && len(catMatches) > q.Limit/2 {
			capCount := q.Limit / 2
			if capCount < 1 {
				capCount = 1
			}
			catMatches = catMatches[:capCount]
		}
	}

	var aniPage domain.Page[domain.Novel]
	var aniErr error
	if p.metadata != nil {
		aniQuery := q
		// Over-fetch slightly on unfiltered browse so filtering out unreadable print-only LNs still fills the page.
		if !hasFilter && includeCatalogOnBrowse && aniQuery.Limit > 0 && aniQuery.Limit < 20 {
			aniQuery.Limit = 20
		}
		aniPage, aniErr = p.metadata.NovelList(ctx, aniQuery)
		if aniErr == nil && !hasFilter && includeCatalogOnBrowse && len(aniPage.Items) > 0 {
			aniPage.Items = p.filterReadableNovels(ctx, aniPage.Items)
		}
	}

	if len(catMatches) > 0 || (!hasFilter && includeCatalogOnBrowse && len(allCatMatches) > 0) {
		seenID := make(map[string]struct{}, len(allCatMatches))
		seenTitle := make(map[string]struct{}, len(allCatMatches))
		merged := make([]domain.Novel, 0, len(allCatMatches)+len(aniPage.Items))
		addItem := func(item domain.Novel) bool {
			if _, ok := seenID[item.NovelID]; ok {
				return false
			}
			if tk := normNovelKey(item.Title); tk != "" {
				if _, ok := seenTitle[tk]; ok {
					return false
				}
				seenTitle[tk] = struct{}{}
			}
			seenID[item.NovelID] = struct{}{}
			merged = append(merged, item)
			return true
		}

		for _, item := range catMatches {
			addItem(item)
		}
		for _, item := range aniPage.Items {
			addItem(item)
		}
		// If unfiltered browse still has fewer items than requested limit after filtering unreadable AniList LNs,
		// backfill from remaining curated readable web novels so the home screen stays rich and 100% readable.
		if !hasFilter && q.Limit > 0 && len(merged) < q.Limit {
			for _, item := range allCatMatches {
				if len(merged) >= q.Limit {
					break
				}
				addItem(item)
			}
		}

		hasNext := aniPage.HasNextPage
		if q.Limit > 0 && len(merged) > q.Limit {
			merged = merged[:q.Limit]
			hasNext = true
		}
		total := aniPage.Total
		if total > 0 {
			total += len(catMatches)
		} else {
			total = len(merged)
		}
		return domain.Page[domain.Novel]{
			Items:       merged,
			Page:        q.Page,
			Limit:       q.Limit,
			Total:       total,
			HasNextPage: hasNext,
		}, nil
	}

	if aniErr != nil && len(catMatches) == 0 {
		if p.metadata == nil {
			return domain.Page[domain.Novel]{}, apperror.New(apperror.MetadataUnavailable, nil)
		}
		return aniPage, aniErr
	}

	if q.Limit > 0 && len(aniPage.Items) > q.Limit {
		aniPage.Items = aniPage.Items[:q.Limit]
	}
	aniPage.Limit = q.Limit
	return aniPage, nil
}

func (p *Provider) Detail(ctx context.Context, id string) (*domain.Novel, error) {
	if cat := findInCatalog(id); cat != nil {
		return &cat.Novel, nil
	}
	if p.metadata == nil {
		return nil, apperror.New(apperror.MetadataUnavailable, nil)
	}
	return p.metadata.NovelDetail(ctx, id)
}

func sanitizeChapterTitle(title string, num int, language string) string {
	t := strings.TrimSpace(title)
	if t != "" && !hasCJKRunes(t) {
		return t
	}
	if language == "en" {
		return fmt.Sprintf("Chapter %d", num)
	}
	return fmt.Sprintf("Bab %d", num)
}

func mergeSavedChapters(base []domain.NovelChapter, saved []domain.NovelChapter, language string) []domain.NovelChapter {
	if len(saved) == 0 {
		for i := range base {
			base[i].Title = sanitizeChapterTitle(base[i].Title, base[i].ChapterNumber, language)
		}
		return base
	}
	if len(base) == 0 {
		for i := range saved {
			saved[i].Title = sanitizeChapterTitle(saved[i].Title, saved[i].ChapterNumber, language)
		}
		return saved
	}
	byNum := make(map[int]domain.NovelChapter, len(base)+len(saved))
	for _, ch := range base {
		ch.Title = sanitizeChapterTitle(ch.Title, ch.ChapterNumber, language)
		byNum[ch.ChapterNumber] = ch
	}
	for _, ch := range saved {
		if existing, ok := byNum[ch.ChapterNumber]; ok {
			// Keep DB-saved title only if it is non-empty and free of raw CJK characters.
			if strings.TrimSpace(ch.Title) != "" && !hasCJKRunes(ch.Title) {
				existing.Title = strings.TrimSpace(ch.Title)
			}
			existing.Language = language
			byNum[ch.ChapterNumber] = existing
		} else {
			ch.Title = sanitizeChapterTitle(ch.Title, ch.ChapterNumber, language)
			ch.Language = language
			byNum[ch.ChapterNumber] = ch
		}
	}
	out := make([]domain.NovelChapter, 0, len(byNum))
	for _, ch := range byNum {
		out = append(out, ch)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ChapterNumber < out[j].ChapterNumber
	})
	return out
}

func (p *Provider) Chapters(ctx context.Context, id string, language string) ([]domain.NovelChapter, error) {
	if language == "" {
		language = "id"
	}
	var saved []domain.NovelChapter
	if lister, ok := p.repo.(chapterLister); ok {
		if rows, err := lister.ListChapters(ctx, id, language); err == nil && len(rows) > 0 {
			saved = rows
		}
	}
	if cat := findInCatalog(id); cat != nil {
		// Enrich catalog chapter list with real scraped chapter titles from EN source/EN source/EN source
		// so chapters beyond the curated ChapterTitles array display real titles instead of generic "Bab N".
		scrapedTitles := make(map[int]string)
		if p.engScraper != nil {
			listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			scrapedChaps, sErr := p.engScraper.ListChapters(listCtx, id, buildNovelTitles(&cat.Novel), language)
			cancel()
			if sErr == nil {
				for _, sc := range scrapedChaps {
					if sc.ChapterNumber > 0 && strings.TrimSpace(sc.Title) != "" {
						scrapedTitles[sc.ChapterNumber] = strings.TrimSpace(sc.Title)
					}
				}
			}
		}

		chapters := make([]domain.NovelChapter, 0, cat.Novel.TotalChapters)
		for i := 1; i <= cat.Novel.TotalChapters; i++ {
			title := fmt.Sprintf("Chapter %d", i)
			if language == "id" {
				title = fmt.Sprintf("Bab %d", i)
			}
			if kc, ok := cat.KnownChapters[i]; ok {
				if language == "id" {
					title = kc.TitleID
				} else {
					title = kc.TitleEN
				}
			} else if i <= len(cat.ChapterTitles) && strings.TrimSpace(cat.ChapterTitles[i-1]) != "" {
				title = fmt.Sprintf("Chapter %d: %s", i, cat.ChapterTitles[i-1])
				if language == "id" {
					title = strings.Replace(title, "Chapter", "Bab", 1)
				}
			} else if st, ok := scrapedTitles[i]; ok && st != "" {
				title = st
			}
			chapters = append(chapters, domain.NovelChapter{
				NovelID:       id,
				ChapterNumber: i,
				Title:         title,
				Language:      language,
			})
		}
		return mergeSavedChapters(chapters, saved, language), nil
	}

	novel, err := p.Detail(ctx, id)
	if err != nil {
		if len(saved) > 0 {
			return saved, nil
		}
		return nil, err
	}

	titles := buildNovelTitles(novel)

	// Resolve real chapters from English sources (EN source / EN source / EN source / EN source) first.
	if p.engScraper != nil && (len(titles) > 0 || knownENSlugs[id] != "" || knownENAltSlugs[id] != "") {
		listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		scrapedChaps, sErr := p.engScraper.ListChapters(listCtx, id, titles, language)
		cancel()
		if sErr == nil && len(scrapedChaps) > 0 {
			return mergeSavedChapters(scrapedChaps, saved, language), nil
		}
	}

	// Next try official Japanese Web Novel source (JP source / jp-source.example).
	if p.jpSource != nil && (len(titles) > 0 || knownJPBooks[id].Code != "") {
		listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		jpChaps, sErr := p.jpSource.ListChapters(listCtx, id, titles, language)
		cancel()
		if sErr == nil && len(jpChaps) > 0 {
			return mergeSavedChapters(jpChaps, saved, language), nil
		}
	}

	// Only fall back to TotalChapters count if a verified cn-source.example Chinese slug exists.
	if p.scraper != nil && novel.TotalChapters > 0 {
		if _, ok := p.scraper.GetSlug(id); ok {
			total := novel.TotalChapters
			if total > 500 {
				total = 500
			}
			chapters := make([]domain.NovelChapter, 0, total)
			for i := 1; i <= total; i++ {
				title := fmt.Sprintf("Chapter %d", i)
				if language == "id" {
					title = fmt.Sprintf("Bab %d", i)
				}
				chapters = append(chapters, domain.NovelChapter{
					NovelID:       id,
					ChapterNumber: i,
					Title:         title,
					Language:      language,
				})
			}
			return mergeSavedChapters(chapters, saved, language), nil
		}
	}

	// No verified readable source: return only DB-saved chapters (or empty slice, never fake placeholders).
	if len(saved) > 0 {
		return saved, nil
	}
	return []domain.NovelChapter{}, nil
}

func (p *Provider) Chapter(ctx context.Context, id string, chapterNumber int, language string) (*domain.ChapterContent, error) {
	if language == "" {
		language = "id"
	}
	sfKey := fmt.Sprintf("%s:%s:%d", id, language, chapterNumber)
	ch := p.chapterGroup.DoChan(sfKey, func() (any, error) {
		sharedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 55*time.Second)
		defer cancel()
		return p.loadChapter(sharedCtx, id, chapterNumber, language)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		if res.Val == nil {
			return nil, apperror.New(apperror.DataNotFound, errors.New("chapter text not found"))
		}
		return res.Val.(*domain.ChapterContent), nil
	}
}

func (p *Provider) loadChapter(ctx context.Context, id string, chapterNumber int, language string) (*domain.ChapterContent, error) {
	// 1. Check DB cache for requested language
	if p.repo != nil {
		if content, err := p.repo.GetChapter(ctx, id, chapterNumber, language); err == nil && content != nil && len(content.Paragraphs) > 0 {
			if len(content.Paragraphs) >= 10 || (p.scraper == nil && p.engScraper == nil) {
				return content, nil
			}
		}
	}

	cat := findInCatalog(id)
	// 1b. Serve full curated KnownChapters immediately (preserves crafted Indonesian chapters >= 5 paragraphs).
	if cat != nil {
		if kc, ok := cat.KnownChapters[chapterNumber]; ok {
			title := kc.TitleEN
			paras := kc.ContentEN
			if language == "id" {
				title = kc.TitleID
				paras = kc.ContentID
			}
			if len(paras) >= 5 {
				content := &domain.ChapterContent{
					NovelID:       id,
					ChapterNumber: chapterNumber,
					Title:         title,
					Language:      language,
					Paragraphs:    paras,
				}
				if p.repo != nil {
					_ = p.repo.SaveChapter(ctx, content)
				}
				return content, nil
			}
		}
	}

	// 1c. If requesting non-English and full English base chapter is already in DB,
	// translate directly from DB without hitting external novel scrapers again.
	if language != "en" && p.repo != nil {
		if enCached, err := p.repo.GetChapter(ctx, id, chapterNumber, "en"); err == nil && enCached != nil && len(enCached.Paragraphs) >= 10 {
			return p.translateAndPersistEnglish(ctx, id, chapterNumber, language, enCached.Title, enCached.Paragraphs), nil
		}
	}

	// Resolve novel metadata titles once for both English & Chinese scrapers.
	var detail *domain.Novel
	if cat != nil {
		n := cat.Novel
		detail = &n
	} else if p.metadata != nil {
		if d, dErr := p.metadata.NovelDetail(ctx, id); dErr == nil && d != nil {
			detail = d
		}
	}
	titles := buildNovelTitles(detail)

	// 2. Try English multi-source scraper (EN source pool) with strict title matching.
	if p.engScraper != nil && (len(titles) > 0 || knownENSlugs[id] != "" || knownENAltSlugs[id] != "") {
		engTitle, engParas, engErr := p.engScraper.FetchChapter(ctx, id, titles, chapterNumber)
		if engErr == nil && len(engParas) > 0 {
			enContent := &domain.ChapterContent{
				NovelID:       id,
				ChapterNumber: chapterNumber,
				Title:         engTitle,
				Language:      "en",
				Paragraphs:    engParas,
			}
			if p.repo != nil {
				_ = p.repo.SaveChapter(ctx, enContent)
			}
			if language == "en" {
				return enContent, nil
			}
			return p.translateAndPersistEnglish(ctx, id, chapterNumber, language, engTitle, engParas), nil
		}
	}

	// 2b. Try official Japanese Web Novel source (JP source / jp-source.example) and translate to requested language.
	if p.jpSource != nil && (len(titles) > 0 || knownJPBooks[id].Code != "") {
		jpTitle, jpParas, jpErr := p.jpSource.FetchChapter(ctx, id, titles, chapterNumber)
		if jpErr == nil && len(jpParas) > 0 {
			finalParas := jpParas
			finalTitle := jpTitle
			translatedCleanly := false
			if p.translator != nil {
				withTitle := make([]string, 0, len(jpParas)+1)
				withTitle = append(withTitle, jpTitle)
				withTitle = append(withTitle, jpParas...)
				if tr, trErr := p.translator.TranslateParagraphs(ctx, withTitle, language); len(tr) == len(withTitle) {
					if strings.TrimSpace(tr[0]) != "" {
						finalTitle = strings.TrimSpace(tr[0])
					}
					finalParas = tr[1:]
					translatedCleanly = (trErr == nil)
				}
			}
			if language == "id" {
				finalTitle = strings.Replace(finalTitle, "Chapter", "Bab", 1)
				if !strings.HasPrefix(strings.ToLower(finalTitle), "bab") {
					finalTitle = fmt.Sprintf("Bab %d: %s", chapterNumber, finalTitle)
				}
			} else if !strings.HasPrefix(strings.ToLower(finalTitle), "chapter") {
				finalTitle = fmt.Sprintf("Chapter %d: %s", chapterNumber, finalTitle)
			}
			content := &domain.ChapterContent{
				NovelID:       id,
				ChapterNumber: chapterNumber,
				Title:         finalTitle,
				Language:      language,
				Paragraphs:    finalParas,
				SkipCache:     !translatedCleanly,
			}
			if p.repo != nil && translatedCleanly {
				_ = p.repo.SaveChapter(ctx, content)
			}
			return content, nil
		}
	}

	// 3. Fallback to Chinese web novel scraper (cn-source.example) via verified slug mapping first,
	// or dynamic CJK title search only as a last resort after English & JP source scrapers fail.
	if p.scraper != nil {
		rawTitle, rawParas, err := p.scraper.FetchFullChapter(ctx, id, chapterNumber)
		if (err != nil || len(rawParas) == 0) && len(titles) > 0 {
			for _, t := range titles {
				if !hasCJKRunes(t) {
					continue
				}
				if slug, sErr := p.scraper.SearchSlug(ctx, t); sErr == nil && slug != "" {
					if rt, rp, fErr := p.scraper.FetchFullChapterWithSlug(ctx, slug, chapterNumber); fErr == nil && len(rp) > 0 {
						p.scraper.RegisterSlug(id, slug)
						rawTitle, rawParas, err = rt, rp, nil
						break
					}
				}
			}
		}
		if err == nil && len(rawParas) > 0 {
			targetLang := language
			var finalParas []string
			translatedCleanly := false
			if p.translator != nil {
				var trErr error
				finalParas, trErr = p.translator.TranslateParagraphs(ctx, rawParas, targetLang)
				translatedCleanly = (trErr == nil && len(finalParas) > 0)
			}
			if len(finalParas) == 0 {
				finalParas = rawParas
			}

			finalTitle := fmt.Sprintf("Bab %d: %s", chapterNumber, rawTitle)
			if targetLang == "en" {
				finalTitle = fmt.Sprintf("Chapter %d: %s", chapterNumber, rawTitle)
			}

			content := &domain.ChapterContent{
				NovelID:       id,
				ChapterNumber: chapterNumber,
				Title:         finalTitle,
				Language:      targetLang,
				Paragraphs:    finalParas,
				SkipCache:     !translatedCleanly,
			}
			if p.repo != nil && translatedCleanly {
				_ = p.repo.SaveChapter(ctx, content)
			}
			return content, nil
		}
	}

	// 4. Short curated KnownChapters fallback (e.g. if both scrapers are offline)
	if cat != nil {
		if kc, ok := cat.KnownChapters[chapterNumber]; ok {
			title := kc.TitleEN
			paras := kc.ContentEN
			if language == "id" {
				title = kc.TitleID
				paras = kc.ContentID
			}
			content := &domain.ChapterContent{
				NovelID:       id,
				ChapterNumber: chapterNumber,
				Title:         title,
				Language:      language,
				Paragraphs:    paras,
			}
			if p.repo != nil {
				_ = p.repo.SaveChapter(ctx, content)
			}
			return content, nil
		}
	}

	// 5. Fallback to English base chapter if cached in DB
	var enContent *domain.ChapterContent
	if p.repo != nil {
		if c, err := p.repo.GetChapter(ctx, id, chapterNumber, "en"); err == nil && c != nil {
			enContent = c
		}
	}

	if enContent == nil {
		if cat != nil && chapterNumber == 1 && len(cat.OpeningContent) > 0 {
			title := "Chapter 1: " + cat.ChapterTitles[0]
			enContent = &domain.ChapterContent{
				NovelID:       id,
				ChapterNumber: chapterNumber,
				Title:         title,
				Language:      "en",
				Paragraphs:    cat.OpeningContent,
			}
			if p.repo != nil {
				_ = p.repo.SaveChapter(ctx, enContent)
			}
		} else {
			return nil, apperror.New(apperror.DataNotFound, errors.New("chapter text not found"))
		}
	}

	if language == "en" {
		return enContent, nil
	}

	// 6. Translate English DB fallback paragraphs to target language
	return p.translateAndPersistEnglish(ctx, id, chapterNumber, language, enContent.Title, enContent.Paragraphs), nil
}

func (p *Provider) translateAndPersistEnglish(ctx context.Context, id string, chapterNumber int, language, engTitle string, engParas []string) *domain.ChapterContent {
	finalParas := engParas
	finalTitle := engTitle
	translatedCleanly := false
	if p.translator != nil {
		withTitle := make([]string, 0, len(engParas)+1)
		withTitle = append(withTitle, engTitle)
		withTitle = append(withTitle, engParas...)
		if tr, trErr := p.translator.TranslateParagraphs(ctx, withTitle, language); len(tr) == len(withTitle) {
			if strings.TrimSpace(tr[0]) != "" {
				finalTitle = strings.TrimSpace(tr[0])
			}
			finalParas = tr[1:]
			translatedCleanly = (trErr == nil)
		}
	}
	if language == "id" {
		finalTitle = strings.Replace(finalTitle, "Chapter", "Bab", 1)
		if !strings.HasPrefix(strings.ToLower(finalTitle), "bab") {
			finalTitle = fmt.Sprintf("Bab %d: %s", chapterNumber, finalTitle)
		}
	}
	idContent := &domain.ChapterContent{
		NovelID:       id,
		ChapterNumber: chapterNumber,
		Title:         finalTitle,
		Language:      language,
		Paragraphs:    finalParas,
		SkipCache:     !translatedCleanly,
	}
	if p.repo != nil && translatedCleanly {
		_ = p.repo.SaveChapter(ctx, idContent)
	}
	return idContent
}

func (p *Provider) SaveChapter(ctx context.Context, content *domain.ChapterContent) error {
	if p.repo == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	return p.repo.SaveChapter(ctx, content)
}

func (p *Provider) SaveChapters(ctx context.Context, contents []domain.ChapterContent) error {
	if p.repo == nil {
		return apperror.New(apperror.DatabaseUnavailable, nil)
	}
	return p.repo.SaveChapters(ctx, contents)
}
