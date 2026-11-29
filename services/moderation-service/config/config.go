package config

import (
	"os"
	"time"
)

type Config struct {
	DatabaseURL             string
	AuthServiceURL          string
	UserServiceURL          string
	PostServiceURL          string
	InternalServiceToken    string
	TempRestrictionDuration time.Duration
	Port                    string
	RabbitMQURL             string
	EscalationInterval      time.Duration
	BannedTermsPath         string
}

func Load() Config {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://postgres:postgres@localhost:5432/meloop?sslmode=disable"
	}

	authServiceURL := os.Getenv("AUTH_SERVICE_URL")
	if authServiceURL == "" {
		authServiceURL = "http://localhost:8083"
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8089"
	}
	rabbitMQURL := os.Getenv("RABBITMQ_URL")
	if rabbitMQURL == "" {
		rabbitMQURL = "amqp://guest:guest@localhost:5672/"
	}
	escalationInterval := 15 * time.Minute
	if value := os.Getenv("REPORT_ESCALATION_INTERVAL"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil && parsed > 0 {
			escalationInterval = parsed
		}
	}

	userServiceURL := os.Getenv("USER_SERVICE_URL")
	if userServiceURL == "" {
		userServiceURL = "http://localhost:8082"
	}
	postServiceURL := os.Getenv("POST_SERVICE_URL")
	if postServiceURL == "" {
		postServiceURL = "http://localhost:8081"
	}
	duration := 7 * 24 * time.Hour
	if value := os.Getenv("TEMP_RESTRICTION_DURATION"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil && parsed > 0 {
			duration = parsed
		}
	}
	bannedTermsPath := os.Getenv("BANNED_TERMS_PATH")
	if bannedTermsPath == "" {
		bannedTermsPath = "config/banned_terms.yml"
	}
	return Config{DatabaseURL: databaseURL, AuthServiceURL: authServiceURL, UserServiceURL: userServiceURL, PostServiceURL: postServiceURL, InternalServiceToken: os.Getenv("MODERATION_INTERNAL_TOKEN"), TempRestrictionDuration: duration, Port: port, RabbitMQURL: rabbitMQURL, EscalationInterval: escalationInterval, BannedTermsPath: bannedTermsPath}
}
