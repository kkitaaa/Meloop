package main

import (
	"bufio"
	"context"
	"database/sql"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/meloop/music-service/config"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/routes"
	"github.com/meloop/music-service/services"
	"github.com/meloop/music-service/spotify"
	"github.com/meloop/services/common/logging"
)

const defaultPort = "8091"

func loadEnvFile(path string) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
}

func main() {
	loadEnvFile(".env")

	logger := logging.New("music-service")

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		dbURL = strings.TrimSpace(os.Getenv("DB_URL"))
	}
	if dbURL == "" {
		dbURL = "postgresql://postgres:postgres@127.0.0.1:15422/postgres?sslmode=disable"
	}

	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		logger.Error("database_init_failed", "error", err.Error())
		os.Exit(1)
	}
	defer db.Close()

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 5*time.Second)
	err = db.PingContext(startupCtx)
	cancelStartup()
	if err != nil {
		logger.Error("database_connection_failed", "error", err.Error())
		os.Exit(1)
	}

	tokenProvider, err := spotify.NewTokenProviderFromEnv()
	if err != nil {
		// La búsqueda en el catálogo local funciona aunque Spotify no esté configurado.
		logger.Error("spotify_init_failed", "error", err.Error())
		tokenProvider = nil
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, tokenErr := tokenProvider.Token(ctx); tokenErr != nil {
			logger.Error("spotify_initial_token_failed", "error", tokenErr.Error())
		} else {
			logger.Info("spotify_initial_token_obtained")
		}
		cancel()
	}

	router := gin.Default()
	router.Use(func(c *gin.Context) {
		if userID := c.GetHeader("X-User-ID"); userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	})
	router.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		if err := db.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"service": "music-service", "status": "unavailable"})
			return
		}

		status := "ok"
		if tokenProvider == nil {
			status = "degraded"
		} else {
			if _, tokenErr := tokenProvider.Token(ctx); tokenErr != nil {
				status = "degraded"
			}
		}
		c.JSON(http.StatusOK, gin.H{"service": "music-service", "status": status})
	})

	musicRepo := repositories.NewPostgresMusicRepository(db)
	musicService := services.NewMusicService(musicRepo)
	redisClient := config.NewRedisClient(logger)
	defer redisClient.Close()
	searchCache := services.NewRedisSearchCache(redisClient)
	searchClient := spotify.NewSearchClient(tokenProvider)
	searchService := services.NewMusicSearchService(searchClient, searchCache, logger)
	musicController := controllers.NewMusicController(musicService, searchService, logger)
	routes.SetupRoutes(router, musicController)

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = defaultPort
	}

	logger.Info("service_started", "port", port)
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("service_stopped_with_error", "error", err.Error())
		os.Exit(1)
	}
}
