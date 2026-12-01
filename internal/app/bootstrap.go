package app

import (
	"context"
	"errors"
	"log/slog"
	"micro_anime/internal/config"
	delivery "micro_anime/internal/delivery/http"
	"micro_anime/internal/delivery/http/dto/response"
	"micro_anime/internal/delivery/http/handler"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/cache"
	"micro_anime/internal/infrastructure/database"
	"micro_anime/internal/infrastructure/observability"
	"micro_anime/internal/infrastructure/provider"
	"micro_anime/internal/infrastructure/provider/anilist"
	"micro_anime/internal/infrastructure/provider/episode"
	"micro_anime/internal/infrastructure/provider/hybrid"
	"micro_anime/internal/infrastructure/provider/kitsu"
	"micro_anime/internal/infrastructure/provider/movie"
	"micro_anime/internal/infrastructure/provider/novel"
	"micro_anime/internal/infrastructure/provider/sources"
	"micro_anime/internal/infrastructure/provider/subtitle"
	"micro_anime/internal/infrastructure/provider/tmdb"
	"micro_anime/internal/infrastructure/repository"
	"micro_anime/internal/platform/streamtoken"
	"micro_anime/internal/usecase"
	"net/http"
	"strings"
	"sync"
	"time"
)

func Bootstrap(ctx context.Context, c config.Config, logger *slog.Logger) (*http.Server, func(), error) {
	db, err := database.Open(c.DatabaseDSN)
	if err != nil {
		if strings.EqualFold(c.Environment, "production") {
			return nil, nil, err
		}
		logger.Warn("database initialization failed", "provider", "postgres", "internalError", "postgres driver initialization failed")
	}
	if db != nil && strings.EqualFold(c.Environment, "production") {
		if sqlDB, e := db.DB(); e == nil {
			pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
			pingErr := sqlDB.PingContext(pingCtx)
			pingCancel()
			if pingErr != nil {
				return nil, nil, pingErr
			}
		}
	}
	repo := repository.New(db)
	metrics := observability.New()
	unavailable := provider.Unavailable{}
	var metadata domain.MetadataProvider = unavailable
	var episodes domain.EpisodeProvider = unavailable
	var novelMetadata novel.MetadataClient
	var movieMetadata movie.MetadataClient
	if c.AniListEnabled {
		client := anilist.New(c.AniListEndpoint, c.AniListTimeout)
		metadata = measuredMetadata{MetadataProvider: client, metrics: metrics}
		kitsuClient := kitsu.New("https://kitsu.io", c.AniListTimeout)
		episodes = measuredEpisodes{EpisodeProvider: episode.NewProvider(metadata, client, kitsuClient), metrics: metrics}
		novelMetadata = client
		movieMetadata = client
	}
	memCache := cache.NewMemory(c.CacheTTL)
	var cachePort domain.Cache = memCache
	var redisCache *cache.Redis
	if c.RedisEnabled {
		redisCache = cache.New(c.RedisAddress, c.RedisPassword, c.CacheTTL)
		if pingErr := redisCache.Ping(ctx); pingErr != nil {
			logger.Warn("redis cache unavailable on startup; falling back to memory L1 with circuit breaker", "address", c.RedisAddress, "error", pingErr)
		} else {
			logger.Info("redis cache connected (tiered L1 memory + L2 redis active)", "address", c.RedisAddress)
		}
		cachePort = cache.NewTiered(memCache, redisCache)
	}
	// Stream extractor adapters are proprietary; the public build runs without one.
	var animeExtractor hybrid.StreamExtractor
	baseURL := strings.TrimRight(c.AppBaseURL, "/")
	if baseURL == "" {
		for _, origin := range c.CORSOrigins {
			if strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://") {
				baseURL = strings.TrimRight(origin, "/")
				break
			}
		}
	}
	if baseURL == "" {
		baseURL = "https://pandoria.web.id"
	}
	streamBaseURL := strings.TrimRight(c.StreamBaseURL, "/")
	if streamBaseURL == "" {
		streamBaseURL = baseURL
	}
	response.SetImageBaseURL(baseURL)
	tokenSealer := streamtoken.New(c.AuthSecret)
	extSub := subtitle.NewExternalProvider()
	extSub.SetSubDLKey(c.SubDLAPIKey)
	playbackProvider := hybrid.New(repo, metadata, animeExtractor, streamBaseURL)
	playbackProvider.SetTokenSealer(tokenSealer)
	playbackProvider.SetExternalSubtitleProvider(extSub)
	anime := usecase.NewAnimeService(metadata, episodes, cachePort)
	sharedTranslator := subtitle.NewTranslatorWithConfig(subtitle.TranslatorConfig{
		Provider:            c.TranslateProvider,
		AzureKey:            c.AzureTranslatorKey,
		AzureRegion:         c.AzureTranslatorRegion,
		DeepLKey:            c.DeepLAPIKey,
		MyMemoryEmail:       c.MyMemoryEmail,
		GoogleMinInterval:   c.TranslateGoogleInterval,
		GoogleMaxConcurrent: c.TranslateGoogleConcurrency,
		GoogleCooldown:      c.TranslateGoogleCooldown,
	})
	novelProvider := novel.NewProvider(novelMetadata, sharedTranslator, repo)
	novelService := usecase.NewNovelService(novelProvider, cachePort)
	moviePlayback := hybrid.NewMoviePlayback(repo, metadata, animeExtractor, streamBaseURL)
	moviePlayback.SetTokenSealer(tokenSealer)
	moviePlayback.SetExternalSubtitleProvider(extSub)
	movieProvider := movie.NewProvider(movieMetadata, moviePlayback)
	movieService := usecase.NewMovieService(movieProvider, cachePort)
	streamingService := usecase.NewStreamingService(playbackProvider, playbackProvider)
	streamingService.SetCache(cachePort)
	userService := usecase.NewUserService(repo, c.AuthSecret)
	userService.SetCache(cachePort)
	userService.SetResetEmailConfig(usecase.ResetEmailConfig{
		FrontendBaseURL: c.FrontendBaseURL,
		SMTPHost:        c.SMTPHost,
		SMTPPort:        c.SMTPPort,
		SMTPUser:        c.SMTPUser,
		SMTPPass:        c.SMTPPass,
		SMTPFrom:        c.SMTPFrom,
	})
	h := handler.New(anime, usecase.NewHistoryService(repo), streamingService, novelService, movieService, userService)
	h.SetTokenSealer(tokenSealer)
	h.SetTranslator(sharedTranslator)
	h.SetSubtitleFallback(repo, extSub)
	var tmdbCatalog domain.MoviegatCatalogProvider
	if c.TMDBAPIKey != "" {
		tmdbCatalog = tmdb.New(c.TMDBBaseURL, c.TMDBAPIKey, c.TMDBTimeout)
	}
	moviegatService := usecase.NewMoviegatService(tmdbCatalog, repo, repo, extSub, tokenSealer, streamBaseURL, cachePort)
	moviegatResolver := sources.Unavailable{}
	moviegatService.SetResolver(moviegatResolver)
	h.SetMoviegatService(moviegatService)
	heroService := usecase.NewHeroService(
		anime,
		moviegatService,
		novelService,
		usecase.NewHTTPCutoutClient(c.CutoutServiceURL),
		cachePort,
	)
	h.SetHeroService(heroService)
	userAnalytics := observability.NewUserAnalytics(redisCache, repo)
	h.SetUserAnalytics(userAnalytics)
	dailyAnalytics := observability.NewDailyAnalytics(repo, logger)
	h.SetDailyAnalytics(dailyAnalytics)
	gzipEnabled := c.HTTPGzipEnabled
	docsEnabled := c.DocsEnabled
	readyCheck := func(rctx context.Context) error {
		if db == nil {
			return errors.New("database not initialized")
		}
		sqlDB, e := db.DB()
		if e != nil {
			return e
		}
		return sqlDB.PingContext(rctx)
	}
	router := delivery.NewRouter(h, delivery.Options{
		Logger:            logger,
		Metrics:           metrics,
		Environment:       c.Environment,
		AuthSecret:        c.AuthSecret,
		AdminAPIKey:       c.AdminAPIKey,
		HTTPGzipEnabled:   &gzipEnabled,
		DocsEnabled:       &docsEnabled,
		ReadyCheck:        readyCheck,
		Timeout:           c.RequestTimeout,
		BodyLimit:         c.BodyLimit,
		RatePerMinute:     c.RatePerMinute,
		CORSOrigins:       c.CORSOrigins,
		TrustedProxies:    c.TrustedProxies,
		CloudflareEnabled: c.CloudflareEnabled,
		UserAnalytics:     userAnalytics,
		DailyAnalytics:    dailyAnalytics,
	})
	bgCtx, bgCancel := context.WithCancel(context.Background())
	var bgWG sync.WaitGroup
	if db != nil {
		done := dailyAnalytics.Start(bgCtx)
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			<-done
		}()
	}
	if db != nil {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			ticker := time.NewTicker(1 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					purgeCtx, cancel := context.WithTimeout(bgCtx, 10*time.Second)
					if pErr := repo.PurgeExpiredAuthTokens(purgeCtx); pErr != nil {
						logger.Warn("expired auth token cleanup failed", "error", pErr)
					}
					cancel()
				case <-bgCtx.Done():
					return
				}
			}
		}()
	}
	server := &http.Server{Addr: ":" + c.Port, Handler: router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: c.RequestTimeout + 5*time.Second, WriteTimeout: c.RequestTimeout + 5*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	cleanup := func() {
		bgCancel()
		h.Close()
		userService.Close()
		bgWG.Wait()
		_ = memCache.Close()
		if redisCache != nil {
			_ = redisCache.Close()
		}
		if db != nil {
			if sqlDB, e := db.DB(); e == nil {
				_ = sqlDB.Close()
			}
		}
	}
	return server, cleanup, nil
}
