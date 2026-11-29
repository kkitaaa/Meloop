package config

import "os"

type Config struct {
	DatabaseURL    string
	AuthServiceURL string
	Port           string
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

	return Config{DatabaseURL: databaseURL, AuthServiceURL: authServiceURL, Port: port}
}
