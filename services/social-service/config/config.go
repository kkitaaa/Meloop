package config

import "os"

type Config struct {
	DatabaseURL               string
	RabbitMQURL               string
	RedisURL                  string
	InternalServiceToken      string
	Port                      string
	AuthServiceURL            string
	MediaServiceURL           string
	MediaServiceInternalToken string
}

func Load() *Config {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://postgres:postgres@localhost:5432/meloop?sslmode=disable"
	}

	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0"
	}

	rabbitMQURL := os.Getenv("RABBITMQ_URL")
	if rabbitMQURL == "" {
		rabbitMQURL = "amqp://guest:guest@localhost:5672/"
	}

	authServiceURL := os.Getenv("AUTH_SERVICE_URL")
	if authServiceURL == "" {
		authServiceURL = "http://localhost:8083"
	}

	internalServiceToken := os.Getenv("SOCIAL_SERVICE_INTERNAL_TOKEN")

	mediaServiceURL := os.Getenv("MEDIA_SERVICE_URL")
	if mediaServiceURL == "" {
		mediaServiceURL = "http://localhost:8085"
	}

	port := os.Getenv("SOCIAL_SERVICE_PORT")
	if port == "" {
		port = "8086"
	}

	return &Config{
		DatabaseURL:               databaseURL,
		RedisURL:                  redisURL,
		RabbitMQURL:               rabbitMQURL,
		InternalServiceToken:      internalServiceToken,
		Port:                      port,
		AuthServiceURL:            authServiceURL,
		MediaServiceURL:           mediaServiceURL,
		MediaServiceInternalToken: os.Getenv("MEDIA_SERVICE_INTERNAL_TOKEN"),
	}
}
