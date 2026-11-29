package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// FeedWeights define los pesos configurables para el ranking personalizado del feed (RF-26).
type FeedWeights struct {
	Recency        float64 `json:"w1_recency"`
	Popularity     float64 `json:"w2_popularity"`
	MusicAffinity  float64 `json:"w3_music_affinity"`
	SocialAffinity float64 `json:"w4_social_affinity"`
}

// Config centraliza la configuración externa de post-service.
type Config struct {
	DatabaseURL          string
	RedisURL             string
	RedisPassword        string
	MusicServiceURL      string
	Port                 string
	FeedCacheTTL         time.Duration
	PreferencesCacheTTL  time.Duration
	FeedCandidatePoolMax int
	FeedWeights          FeedWeights
}

// Load carga la configuración desde archivo JSON de pesos y variables de entorno.
func Load() *Config {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = strings.TrimSpace(os.Getenv("DB_URL"))
	}
	if dbURL == "" {
		dbURL = "postgresql://postgres:postgres@127.0.0.1:15422/postgres?sslmode=disable"
	}

	redisURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0"
	}

	musicServiceURL := strings.TrimSpace(os.Getenv("MUSIC_SERVICE_URL"))
	if musicServiceURL == "" {
		musicServiceURL = "http://localhost:8085"
	}

	port := strings.TrimSpace(os.Getenv("POST_SERVICE_PORT"))
	if port == "" {
		port = "8084"
	}

	feedCacheTTL := time.Duration(getEnvInt("FEED_CACHE_TTL_SECONDS", 60)) * time.Second
	prefsCacheTTL := time.Duration(getEnvInt("FEED_PREFS_CACHE_TTL_SECONDS", 300)) * time.Second
	candidatePoolMax := getEnvInt("FEED_CANDIDATE_POOL_MAX", 200)

	return &Config{
		DatabaseURL:          dbURL,
		RedisURL:             redisURL,
		RedisPassword:        strings.TrimSpace(os.Getenv("REDIS_PASSWORD")),
		MusicServiceURL:      musicServiceURL,
		Port:                 port,
		FeedCacheTTL:         feedCacheTTL,
		PreferencesCacheTTL:  prefsCacheTTL,
		FeedCandidatePoolMax: candidatePoolMax,
		FeedWeights:          loadFeedWeights(),
	}
}

func loadFeedWeights() FeedWeights {
	weights := FeedWeights{}

	configPath := strings.TrimSpace(os.Getenv("FEED_WEIGHTS_FILE"))
	if configPath == "" {
		candidates := []string{
			filepath.Join("config", "feed_weights.json"),
			filepath.Join("..", "config", "feed_weights.json"),
		}
		for _, candidate := range candidates {
			if _, err := os.Stat(candidate); err == nil {
				configPath = candidate
				break
			}
		}
	}

	if configPath != "" {
		if raw, err := os.ReadFile(configPath); err == nil {
			_ = json.Unmarshal(raw, &weights)
		}
	}

	weights.Recency = getEnvFloat("FEED_WEIGHT_RECENCY", weights.Recency)
	weights.Popularity = getEnvFloat("FEED_WEIGHT_POPULARITY", weights.Popularity)
	weights.MusicAffinity = getEnvFloat("FEED_WEIGHT_MUSIC_AFFINITY", weights.MusicAffinity)
	weights.SocialAffinity = getEnvFloat("FEED_WEIGHT_SOCIAL_AFFINITY", weights.SocialAffinity)

	return weights
}

func getEnvFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
