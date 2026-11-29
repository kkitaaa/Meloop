package config

import (
	"strings"
	"testing"
)

func TestLoadAndValidateSpotifySettings(t *testing.T) {
	t.Setenv("PORT", " 8123 ")
	t.Setenv("SPOTIFY_CLIENT_ID", " client ")
	t.Setenv("SPOTIFY_CLIENT_SECRET", " secret ")
	t.Setenv("SPOTIFY_MARKET", " cl ")
	t.Setenv("REDIS_URL", " redis://localhost:6379 ")
	t.Setenv("DATABASE_URL", " postgres://localhost/test ")
	cfg := Load()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8123" || cfg.SpotifyMarket != "CL" || cfg.SpotifyClientID != "client" ||
		cfg.SpotifyClientSecret != "secret" || cfg.RedisURL != "redis://localhost:6379" ||
		cfg.DatabaseURL != "postgres://localhost/test" {
		t.Fatalf("configuration was not normalized")
	}
}

func TestValidateRejectsIncompleteSettings(t *testing.T) {
	cases := []struct {
		config Config
		field  string
	}{
		{Config{SpotifyClientSecret: "secret", SpotifyMarket: "CL"}, "SPOTIFY_CLIENT_ID"},
		{Config{SpotifyClientID: "id", SpotifyMarket: "CL"}, "SPOTIFY_CLIENT_SECRET"},
		{Config{SpotifyClientID: "id", SpotifyClientSecret: "secret", SpotifyMarket: "invalid"}, "SPOTIFY_MARKET"},
	}
	for _, tc := range cases {
		if err := tc.config.Validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("validation error = %v, want %s", err, tc.field)
		}
	}
}
