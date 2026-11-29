package config

import (
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL         string
	RabbitMQURL         string
	SpotifyClientID     string
	SpotifyClientSecret string
	PreferenceLimit     int
	Port                string
}

func Load() Config {
	return Config{
		DatabaseURL:         env("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"),
		RabbitMQURL:         env("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/"),
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret: os.Getenv("SPOTIFY_CLIENT_SECRET"),
		PreferenceLimit:     positiveInt("MUSIC_PREFERENCE_LIMIT", 30),
		Port:                env("MUSIC_SERVICE_PORT", "8090"),
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func positiveInt(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}
