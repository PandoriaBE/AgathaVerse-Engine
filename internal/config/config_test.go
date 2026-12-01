package config

import "testing"

func TestConfigurationValidation(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("AUTH_HMAC_SECRET", "")
	t.Setenv("ANILIST_ENDPOINT", "https://graphql.anilist.co")
	t.Setenv("APP_BASE_URL", "https://agstudio.web.id")
	c, err := Load()
	if err != nil || c.Port != "8080" {
		t.Fatal(c, err)
	}
	if c.AppBaseURL != "https://agstudio.web.id" {
		t.Fatalf("expected AppBaseURL to be loaded, got %q", c.AppBaseURL)
	}
	for _, tc := range []struct{ name, value string }{{"APP_PORT", "-1"}, {"REDIS_ENABLED", "bad"}, {"ANILIST_ENDPOINT", "http://localhost"}, {"AUTH_HMAC_SECRET", "short"}, {"APP_LOG_LEVEL", "verbose"}, {"DATABASE_SSLMODE", "unsafe"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.name, tc.value)
			if _, err := Load(); err == nil {
				t.Fatal("invalid accepted")
			}
		})
	}
}
