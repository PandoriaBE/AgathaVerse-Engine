package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Name, Environment, Port, LogLevel                 string
	AppBaseURL, StreamBaseURL, FrontendBaseURL        string
	SMTPHost, SMTPUser, SMTPPass, SMTPFrom            string
	SMTPPort                                          int
	DatabaseDSN, RedisAddress, RedisPassword          string
	RedisEnabled, ExtractorEnabled, AniListEnabled       bool
	ExtractorExecutable, ExtractorScript, AniListEndpoint   string
	TMDBAPIKey, TMDBBaseURL                           string
	SubDLAPIKey                                       string
	CutoutServiceURL                                  string
	TranslateProvider, AzureTranslatorKey             string
	AzureTranslatorRegion, DeepLAPIKey, MyMemoryEmail string
	TranslateGoogleInterval, TranslateGoogleCooldown  time.Duration
	TranslateGoogleConcurrency                        int
	ExtractorTimeout, AniListTimeout, TMDBTimeout        time.Duration
	CacheTTL, RequestTimeout                          time.Duration
	ExtractorMaxConcurrent, RatePerMinute                int
	BodyLimit                                         int64
	AuthSecret, AdminAPIKey                           string
	HTTPGzipEnabled, DocsEnabled, CloudflareEnabled   bool
	CORSOrigins, TrustedProxies                       []string
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func Load() (Config, error) {
	c := Config{
		Name:                  env("APP_NAME", "micro_anime"),
		Environment:           env("APP_ENV", "development"),
		Port:                  env("APP_PORT", "8080"),
		LogLevel:              env("APP_LOG_LEVEL", "info"),
		AppBaseURL:            strings.TrimRight(os.Getenv("APP_BASE_URL"), "/"),
		StreamBaseURL:         strings.TrimRight(os.Getenv("STREAM_BASE_URL"), "/"),
		FrontendBaseURL:       strings.TrimRight(env("FRONTEND_BASE_URL", "https://anime.pandoria.web.id"), "/"),
		SMTPHost:              strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPUser:              os.Getenv("SMTP_USER"),
		SMTPPass:              os.Getenv("SMTP_PASS"),
		SMTPFrom:              env("SMTP_FROM", "no-reply@pandoria.web.id"),
		ExtractorExecutable:      env("EXTRACTOR_EXECUTABLE", "extractor"),
		ExtractorScript:          os.Getenv("EXTRACTOR_SCRIPT"),
		AniListEndpoint:       env("ANILIST_ENDPOINT", "https://graphql.anilist.co"),
		TMDBAPIKey:            strings.TrimSpace(os.Getenv("TMDB_API_KEY")),
		TMDBBaseURL:           strings.TrimRight(env("TMDB_BASE_URL", "https://api.themoviedb.org/3"), "/"),
		SubDLAPIKey:           strings.TrimSpace(os.Getenv("SUBDL_API_KEY")),
		CutoutServiceURL:      strings.TrimRight(env("CUTOUT_SERVICE_URL", "http://172.24.0.1:8791"), "/"),
		TranslateProvider:     strings.ToLower(strings.TrimSpace(env("TRANSLATE_PROVIDER", "auto"))),
		AzureTranslatorKey:    strings.TrimSpace(os.Getenv("AZURE_TRANSLATOR_KEY")),
		AzureTranslatorRegion: strings.TrimSpace(os.Getenv("AZURE_TRANSLATOR_REGION")),
		DeepLAPIKey:           strings.TrimSpace(os.Getenv("DEEPL_API_KEY")),
		MyMemoryEmail:         strings.TrimSpace(os.Getenv("TRANSLATE_MYMEMORY_EMAIL")),
		RedisPassword:         os.Getenv("REDIS_PASSWORD"),
		AuthSecret:            os.Getenv("AUTH_HMAC_SECRET"),
		AdminAPIKey:           strings.TrimSpace(os.Getenv("ADMIN_API_KEY")),
		CORSOrigins:           strings.Split(os.Getenv("CORS_ORIGINS"), ","),
		TrustedProxies:        splitCSV(env("TRUSTED_PROXIES", "127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16")),
	}
	var err error
	integer := func(name string, def, min, max int) int {
		v, e := strconv.Atoi(env(name, strconv.Itoa(def)))
		if e != nil || v < min || v > max {
			err = fmt.Errorf("konfigurasi %s harus %d..%d", name, min, max)
		}
		return v
	}
	c.SMTPPort = integer("SMTP_PORT", 587, 1, 65535)
	boolean := func(name string, def bool) bool {
		v, e := strconv.ParseBool(env(name, strconv.FormatBool(def)))
		if e != nil {
			err = fmt.Errorf("konfigurasi %s harus boolean", name)
		}
		return v
	}
	c.RedisEnabled = boolean("REDIS_ENABLED", false)
	c.ExtractorEnabled = boolean("EXTRACTOR_ENABLED", false)
	c.AniListEnabled = boolean("ANILIST_ENABLED", true)
	c.HTTPGzipEnabled = boolean("HTTP_GZIP_ENABLED", c.Environment != "production")
	c.DocsEnabled = boolean("DOCS_ENABLED", c.Environment != "production")
	c.CloudflareEnabled = boolean("CLOUDFLARE_ENABLED", false)
	c.ExtractorTimeout = time.Duration(integer("EXTRACTOR_TIMEOUT_SECONDS", 30, 1, 120)) * time.Second
	c.AniListTimeout = time.Duration(integer("ANILIST_TIMEOUT_SECONDS", 15, 1, 120)) * time.Second
	c.TMDBTimeout = time.Duration(integer("TMDB_TIMEOUT_SECONDS", 15, 1, 120)) * time.Second
	c.TranslateGoogleInterval = time.Duration(integer("TRANSLATE_GOOGLE_INTERVAL_MS", 350, 0, 5000)) * time.Millisecond
	c.TranslateGoogleConcurrency = integer("TRANSLATE_GOOGLE_CONCURRENCY", 2, 1, 4)
	c.TranslateGoogleCooldown = time.Duration(integer("TRANSLATE_GOOGLE_COOLDOWN_SECONDS", 120, 10, 1800)) * time.Second
	c.CacheTTL = time.Duration(integer("CACHE_DEFAULT_TTL_SECONDS", 3600, 1, 604800)) * time.Second
	c.RequestTimeout = time.Duration(integer("REQUEST_TIMEOUT_SECONDS", 45, 1, 180)) * time.Second
	c.ExtractorMaxConcurrent = integer("EXTRACTOR_MAX_CONCURRENT", 3, 1, 20)
	c.RatePerMinute = integer("RATE_LIMIT_PER_MINUTE", 120, 1, 100000)
	c.BodyLimit = int64(integer("REQUEST_BODY_LIMIT_BYTES", 16384, 256, 2097152))
	_ = integer("APP_PORT", 8080, 1, 65535)
	dbPort := integer("DATABASE_PORT", 5432, 1, 65535)
	redisPort := integer("REDIS_PORT", 6379, 1, 65535)
	c.RedisAddress = net.JoinHostPort(env("REDIS_HOST", "localhost"), strconv.Itoa(redisPort))
	ssl := env("DATABASE_SSLMODE", "disable")
	if ssl != "disable" && ssl != "require" && ssl != "verify-full" {
		err = fmt.Errorf("DATABASE_SSLMODE tidak valid")
	}
	dbHost := env("DATABASE_HOST", "localhost")
	dbURL := url.URL{Scheme: "postgres", User: url.UserPassword(env("DATABASE_USER", "postgres"), os.Getenv("DATABASE_PASSWORD")), Host: net.JoinHostPort(dbHost, strconv.Itoa(dbPort)), Path: "/" + env("DATABASE_NAME", "micro_anime")}
	query := url.Values{"sslmode": {ssl}, "connect_timeout": {"3"}}
	dbURL.RawQuery = query.Encode()
	c.DatabaseDSN = dbURL.String()
	if c.AuthSecret != "" && len(c.AuthSecret) < 32 {
		err = fmt.Errorf("AUTH_HMAC_SECRET minimal 32 karakter")
	}
	if c.Environment == "production" && len(c.AuthSecret) < 32 {
		err = fmt.Errorf("AUTH_HMAC_SECRET wajib pada production")
	}
	isInternalDB := dbHost == "postgres" || dbHost == "localhost" || dbHost == "127.0.0.1" || dbHost == "::1" || boolean("DATABASE_ALLOW_INSECURE_INTERNAL", false)
	if c.Environment == "production" && ssl == "disable" && !isInternalDB {
		err = fmt.Errorf("production memerlukan DATABASE_SSLMODE=require atau verify-full")
	}
	if c.LogLevel != "debug" && c.LogLevel != "info" && c.LogLevel != "warn" && c.LogLevel != "error" {
		err = fmt.Errorf("APP_LOG_LEVEL tidak valid")
	}
	endpoint, e := url.Parse(c.AniListEndpoint)
	if e != nil || endpoint.Host == "" || endpoint.Scheme != "https" || endpoint.User != nil {
		err = fmt.Errorf("ANILIST_ENDPOINT harus HTTPS tanpa credential")
	}
	if strings.TrimSpace(c.ExtractorExecutable) == "" {
		err = fmt.Errorf("EXTRACTOR_EXECUTABLE wajib")
	}
	return c, err
}
func env(name, def string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return def
}
