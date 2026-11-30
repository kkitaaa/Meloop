package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL       string
	PasswordMinLength int
	RedisURL          string
	SessionTTL        time.Duration
	RecoveryTokenTTL  time.Duration
	RecoveryURLBase   string
	SMTPHost          string
	SMTPPort          int
	SMTPUser          string
	SMTPPassword      string
	SMTPFrom          string

	// Límite de intentos fallidos de login (RF-02).
	LoginAccountThreshold int
	LoginIPThreshold      int
	LoginWindow           time.Duration
	LoginBlockDuration    time.Duration
}

// positiveIntEnv devuelve el valor positivo de la variable de entorno o el
// predeterminado cuando está ausente, no es numérico o no es positivo.
func positiveIntEnv(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

// positiveMinutesEnv admite minutos fraccionarios para poder reducir las
// duraciones en pruebas de integración sin esperar 15 minutos reales.
func positiveMinutesEnv(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return time.Duration(parsed * float64(time.Minute))
}

func Load() *Config {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/meloop?sslmode=disable"
	}

	minLen := 8
	if minLenStr := os.Getenv("PASSWORD_MIN_LENGTH"); minLenStr != "" {
		if val, err := strconv.Atoi(minLenStr); err == nil && val > 0 {
			minLen = val
		}
	}

	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisPassword := os.Getenv("REDIS_PASSWORD")
		if redisPassword != "" {
			redisURL = "redis://:" + redisPassword + "@localhost:6379"
		} else {
			redisURL = "redis://localhost:6379"
		}
	}

	sessionTTL := 24 * time.Hour
	if ttlStr := os.Getenv("SESSION_TTL_HOURS"); ttlStr != "" {
		if val, err := strconv.Atoi(ttlStr); err == nil && val > 0 {
			sessionTTL = time.Duration(val) * time.Hour
		}
	}

	recoveryTTL := 30 * time.Minute
	if rTTLStr := os.Getenv("RECOVERY_TOKEN_TTL_MINUTES"); rTTLStr != "" {
		if val, err := strconv.Atoi(rTTLStr); err == nil && val > 0 {
			recoveryTTL = time.Duration(val) * time.Minute
		}
	}

	recoveryURLBase := os.Getenv("RECOVERY_URL_BASE")
	if recoveryURLBase == "" {
		recoveryURLBase = "http://localhost:8080/auth/password-recovery/reset?token="
	}

	smtpHost := os.Getenv("SMTP_HOST")
	smtpPort := 587
	if portStr := os.Getenv("SMTP_PORT"); portStr != "" {
		if val, err := strconv.Atoi(portStr); err == nil && val > 0 {
			smtpPort = val
		}
	}
	smtpUser := os.Getenv("SMTP_USER")
	smtpPass := os.Getenv("SMTP_PASSWORD")
	smtpFrom := os.Getenv("SMTP_FROM")
	if smtpFrom == "" {
		smtpFrom = "noreply@meloop.app"
	}

	return &Config{
		DatabaseURL:           dbURL,
		PasswordMinLength:     minLen,
		RedisURL:              redisURL,
		SessionTTL:            sessionTTL,
		RecoveryTokenTTL:      recoveryTTL,
		RecoveryURLBase:       recoveryURLBase,
		SMTPHost:              smtpHost,
		SMTPPort:              smtpPort,
		SMTPUser:              smtpUser,
		SMTPPassword:          smtpPass,
		SMTPFrom:              smtpFrom,
		LoginAccountThreshold: positiveIntEnv("AUTH_LOGIN_MAX_ACCOUNT_FAILURES", 5),
		LoginIPThreshold:      positiveIntEnv("AUTH_LOGIN_MAX_IP_FAILURES", 20),
		LoginWindow:           positiveMinutesEnv("AUTH_LOGIN_WINDOW_MINUTES", 15*time.Minute),
		LoginBlockDuration:    positiveMinutesEnv("AUTH_LOGIN_BLOCK_MINUTES", 15*time.Minute),
	}
}
