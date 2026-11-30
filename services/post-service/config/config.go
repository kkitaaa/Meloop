package config

import (
	"encoding/json"
	"math"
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
	InteractionRateLimit     int
	InteractionRateWindow    time.Duration
	InteractionBlockDuration time.Duration
	DatabaseURL              string
	RedisURL                 string
	RedisPassword            string
	Port                     string
	FeedCandidatePoolMax     int
	FeedWeights              FeedWeights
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

	port := strings.TrimSpace(os.Getenv("POST_SERVICE_PORT"))
	if port == "" {
		port = "8084"
	}

	candidatePoolMax := getEnvInt("FEED_CANDIDATE_POOL_MAX", 200)
	rateLimit := getEnvInt("POST_INTERACTION_RATE_LIMIT", 50)
	rateWindow := getEnvDuration("POST_INTERACTION_RATE_WINDOW", time.Hour)
	blockDuration := getEnvDuration("POST_INTERACTION_BLOCK_DURATION", 15*time.Minute)

	return &Config{
		InteractionRateLimit:     rateLimit,
		InteractionRateWindow:    rateWindow,
		InteractionBlockDuration: blockDuration,
		DatabaseURL:              dbURL,
		RedisURL:                 redisURL,
		RedisPassword:            strings.TrimSpace(os.Getenv("REDIS_PASSWORD")),
		Port:                     port,
		FeedCandidatePoolMax:     candidatePoolMax,
		FeedWeights:              loadFeedWeights(),
	}
}

func loadFeedWeights() FeedWeights {
	weights := FeedWeights{Recency: 0.35, Popularity: 0.25, MusicAffinity: 0.25, SocialAffinity: 0.15}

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
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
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

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
