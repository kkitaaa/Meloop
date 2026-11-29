package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/music-service/config"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/messaging"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/services"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database_connection_failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	spotify := services.NewSpotifyClient(cfg.SpotifyClientID, cfg.SpotifyClientSecret)
	publisher := messaging.NewPublisher(cfg.RabbitMQURL)
	service := services.NewPreferenceService(repositories.NewPreferenceRepository(pool), spotify, publisher, cfg.PreferenceLimit)
	handler := controllers.NewPreferenceController(service)
	validateHandler := controllers.NewMusicValidationController(spotify, repositories.NewTrackRepository(pool))
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "service": "music-service"})
	})
	mux.Handle("/v1/users/me/music-preferences", handler)
	mux.Handle("/v1/users/me/music-preferences/", handler)
	mux.Handle("/internal/v1/music/validate", validateHandler)
	address := ":" + strings.TrimPrefix(cfg.Port, ":")
	server := &http.Server{Addr: address, Handler: identityMiddleware(mux), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	logger.Info("service_started", "address", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("service_stopped", "error", err)
		os.Exit(1)
	}
}

func identityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/internal/v1/music/validate" {
			next.ServeHTTP(w, r)
			return
		}
		id := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if id == "" {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Se requiere una sesión autenticada")
			return
		}
		r.Header.Set("X-Authenticated-User-ID", id)
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
