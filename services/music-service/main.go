package main

import (
	"context"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/music-service/config"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/routes"
	"github.com/meloop/music-service/services"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
)

func main() {
	logger := logging.New("music-service")
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		logger.Error("service_config_invalid", "error", err)
		os.Exit(1)
	}

	catalog, err := services.NewSpotifyCatalog(cfg)
	if err != nil {
		logger.Error("spotify_catalog_init_failed", "error", err)
		os.Exit(1)
	}
	var redisCache *services.RedisSearchCache
	if cfg.RedisURL != "" {
		cache, err := services.NewRedisSearchCache(cfg.RedisURL)
		if err != nil {
			logger.Error("search_cache_config_invalid", "error", err)
			os.Exit(1)
		}
		defer func() {
			if err := cache.Close(); err != nil {
				logger.Warn("search_cache_close_failed", "error", err)
			}
		}()
		catalog.SetSearchCache(cache)
		redisCache = cache
	} else {
		logger.Warn("search_cache_disabled", "reason", "REDIS_URL is not configured")
	}
	if cfg.DatabaseURL != "" {
		store, err := services.NewPostgresSongDetailStore(context.Background(), cfg.DatabaseURL)
		if err != nil {
			logger.Error("song_detail_store_config_invalid")
			os.Exit(1)
		}
		defer store.Close()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		defer func() {
			cancel()
			<-done
		}()
		go func() {
			defer close(done)
			ticker := time.NewTicker(30 * time.Minute)
			defer ticker.Stop()
			for {
				if err := store.ClearExpired(ctx); err != nil && ctx.Err() == nil {
					logger.Warn("song_detail_cache_cleanup_failed", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	} else {
		logger.Warn("song_detail_cache_disabled", "reason", "DATABASE_URL is not configured")
	}

	musicController := controllers.NewMusicController(catalog)
	musicController.SetPreferencesBatch(services.NewPreferencesBatchService(nil, nil))
	if cfg.DatabaseURL != "" {
		pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
		if err != nil {
			logger.Error("preference_database_config_invalid")
			os.Exit(1)
		}
		defer pool.Close()
		var preferenceCache services.PreferenceBatchCache
		if redisCache != nil && cfg.RabbitMQURL != "" {
			preferenceCache = redisCache
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			defer func() {
				cancel()
				<-done
			}()
			go func() {
				defer close(done)
				services.RunPreferenceEvents(ctx, pool, redisCache, cfg.RabbitMQURL)
			}()
		} else {
			logger.Warn("preference_batch_cache_disabled", "reason", "Redis and RabbitMQ must be configured")
		}
		musicController.SetPreferencesBatch(services.NewPreferencesBatchService(services.NewPostgresPreferenceBatchStore(pool), preferenceCache))
	}

	router := gin.New()
	router.Use(logging.GinMiddleware(logger))
	router.Use(httpresponse.GinRecoveryWithLogger(logger))
	routes.SetupRoutes(router, musicController)

	logger.Info("service_started", "port", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		logger.Error("service_stopped", "error", err)
		os.Exit(1)
	}
}
