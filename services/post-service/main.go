package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	infraMinio "github.com/meloop/infrastructure/minio"
	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/middlewares"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/routes"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/logging"
)

func loadDotEnvIfPresent(paths ...string) {
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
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
			val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if (strings.HasPrefix(key, "REDIS_") || key == "AUTH_SERVICE_URL" || key == "SOCIAL_SERVICE_URL" || key == "SOCIAL_SERVICE_INTERNAL_TOKEN" || key == "CHAT_SERVICE_URL" || key == "CHAT_SERVICE_INTERNAL_TOKEN" || key == "POST_SHARING_TIMEOUT") && os.Getenv(key) == "" {
				_ = os.Setenv(key, val)
			}
		}
		_ = f.Close()
	}
}

func newRedisClientFromEnv() (*redis.Client, string, error) {
	if rawURL := strings.TrimSpace(os.Getenv("REDIS_URL")); rawURL != "" {
		opts, err := redis.ParseURL(rawURL)
		if err != nil {
			return nil, rawURL, fmt.Errorf("REDIS_URL inválida: %w", err)
		}
		return redis.NewClient(opts), opts.Addr, nil
	}

	redisAddr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	redisDB := 0
	if rawDB := strings.TrimSpace(os.Getenv("REDIS_DB")); rawDB != "" {
		parsedDB, err := strconv.Atoi(rawDB)
		if err != nil || parsedDB < 0 {
			return nil, redisAddr, fmt.Errorf("REDIS_DB inválido (%q): debe ser un entero >= 0", rawDB)
		}
		redisDB = parsedDB
	}
	return redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       redisDB,
	}), redisAddr, nil
}

func main() {
	loadDotEnvIfPresent(".env", "../.env", "../../.env")
	cfg := config.Load()
	// 1. Inicializar el logger
	logger := logging.New("post-service")
	logger.Info("service_started")

	// 2. Inicializar el cliente de MinIO
	minioClient, err := infraMinio.InitClient()
	if err != nil {
		log.Printf("Advertencia: No se pudo conectar a MinIO: %v", err)
	}

	// 3. Conectar a Supabase Local (PostgreSQL)
	dbURL := cfg.DatabaseURL

	db, err := gorm.Open(postgres.Open(dbURL), &gorm.Config{})
	if err != nil {
		log.Fatalf("Error crítico: No se pudo conectar a la base de datos: %v", err)
	}

	// 4. Auto-migrar las tablas del módulo de likes, comentarios y publicaciones
	err = db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{})
	if err != nil {
		log.Fatalf("Error migrando la base de datos: %v", err)
	}

	// 5. Inyectar dependencias de Likes y Comentarios
	likeRepo := repositories.NewPostgresLikeRepository(db)
	likeService := services.NewLikeService(likeRepo)

	commentRepo := repositories.NewPostgresCommentRepository(db)
	outboxContext, cancelOutbox := context.WithCancel(context.Background())
	defer cancelOutbox()
	go messaging.RunCommentOutbox(outboxContext, commentRepo)
	commentService := services.NewCommentService(commentRepo)
	commentLikeRepo := repositories.NewPostgresCommentLikeRepository(db)
	commentLikeService := services.NewCommentLikeService(commentLikeRepo)
	commentLikeController := controllers.NewCommentLikeController(commentLikeService)

	// 6. Inyectar dependencias de Publicaciones (Post)
	// Extraemos la conexión base de SQL desde GORM para inyectarla en tu SQLPostRepository
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Error crítico al obtener la conexión SQL: %v", err)
	}

	postRepo := repositories.NewPostRepository(sqlDB)
	go services.RunMediaCleanup(outboxContext, postRepo, minioClient)
	postService := services.NewPostService(postRepo, minioClient)

	// 8. Inyectar dependencias del nuevo FEED PRINCIPAL
	redisURL := cfg.RedisURL
	if redisURL == "" {
		if redisPassword := os.Getenv("REDIS_PASSWORD"); redisPassword != "" {
			redisURL = "redis://:" + redisPassword + "@localhost:6379"
		} else {
			redisURL = "redis://localhost:6379"
		}
	}
	redisOptions, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("Error al configurar Redis para el feed: %v", err)
	}
	if cfg.RedisPassword != "" {
		redisOptions.Password = cfg.RedisPassword
	}
	redisTimeout := feedTimeout("FEED_REDIS_TIMEOUT", 50*time.Millisecond)
	redisOptions.DialTimeout = redisTimeout
	redisOptions.ReadTimeout = redisTimeout
	redisOptions.WriteTimeout = redisTimeout
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()

	socialServiceURL := os.Getenv("SOCIAL_SERVICE_URL")
	if socialServiceURL == "" {
		socialServiceURL = "http://localhost:8086"
	}
	recommendationServiceURL := os.Getenv("RECOMMENDATION_SERVICE_URL")
	if recommendationServiceURL == "" {
		recommendationServiceURL = "http://localhost:8087"
	}
	authServiceURL := os.Getenv("AUTH_SERVICE_URL")
	if authServiceURL == "" {
		authServiceURL = "http://localhost:8083"
	}
	postgresTimeout := feedTimeout("FEED_POSTGRES_TIMEOUT", 220*time.Millisecond)
	socialTimeout := feedTimeout("SOCIAL_BLOCKS_TIMEOUT", 400*time.Millisecond)
	recommendationTimeout := feedTimeout("FEED_RECOMMENDATION_TIMEOUT", 50*time.Millisecond)
	authTimeout := feedTimeout("AUTH_SERVICE_TIMEOUT", 5*time.Second)
	socialClient := services.NewSocialFeedClientWithToken(socialServiceURL, os.Getenv("SOCIAL_SERVICE_INTERNAL_TOKEN"), socialTimeout)
	blockedUsers := services.NewSocialBlockedUsers(socialClient)
	// Chat fue dado de baja; el endpoint de compartir responde como no disponible
	// hasta que exista un servicio de reemplazo.
	postService := services.NewPostService(postRepo, blockedUsers)
	mediaServiceURL := os.Getenv("MEDIA_SERVICE_URL")
	if mediaServiceURL == "" {
		mediaServiceURL = "http://localhost:8085"
	}
	postService.SetMediaVerifier(services.NewHTTPPostMediaVerifier(mediaServiceURL, 5*time.Second))
	postService.SetBlockedUsersProvider(blockedUsers)

	postController := controllers.NewPostController(postService)
	interactionController := controllers.NewInteractionController(postService)
	likeController := controllers.NewLikeController(likeService, postService)
	commentController := controllers.NewCommentController(commentService, postService, blockedUsers)

	// Compartir se habilita cuando chat-service está desplegado y configurado.
	chatServiceURL := strings.TrimSpace(os.Getenv("CHAT_SERVICE_URL"))
	chatServiceToken := strings.TrimSpace(os.Getenv("CHAT_SERVICE_INTERNAL_TOKEN"))
	if chatServiceURL != "" && chatServiceToken != "" {
		sharingTimeout := feedTimeout("POST_SHARING_TIMEOUT", 3*time.Second)
		postService.SetSharingDependencies(
			services.NewHTTPFriendshipValidator(socialServiceURL, sharingTimeout),
			services.NewHTTPPostShareSender(chatServiceURL, chatServiceToken, sharingTimeout),
		)
	}
	feedService := services.NewFeedService(
		repositories.NewPostgresFeedRepository(db, postgresTimeout),
		repositories.NewRedisFeedSnapshotStore(redisClient, redisTimeout),
		blockedUsers,
		services.NewHTTPFeedRecommendationProvider(recommendationServiceURL, recommendationTimeout),
	)
	feedService.SetWeights(cfg.FeedWeights)
	feedService.SetCandidatePoolMax(cfg.FeedCandidatePoolMax)
	feedController := controllers.NewFeedController(feedService, feedTimeout("FEED_REQUEST_TIMEOUT", 480*time.Millisecond))

	// 9. Configurar Redis para el limitador anti-spam.
	rdb, redisAddr, err := newRedisClientFromEnv()
	if err != nil {
		if strings.EqualFold(os.Getenv("REDIS_REQUIRED"), "true") {
			log.Fatalf("Error crítico en configuración de Redis: %v", err)
		}
		log.Printf("Advertencia: configuración de Redis inválida (%v); usando fallback anti-spam en memoria", err)
		rdb = nil
	}
	if rdb != nil {
		pingCtx, cancelPing := context.WithTimeout(context.Background(), 3*time.Second)
		if err := rdb.Ping(pingCtx).Err(); err != nil {
			_ = rdb.Close()
			rdb = nil
			if strings.EqualFold(os.Getenv("REDIS_REQUIRED"), "true") {
				cancelPing()
				log.Fatalf("Error crítico: Redis (%s) no disponible: %v", redisAddr, err)
			}
			log.Printf("Advertencia: Redis (%s) no disponible; usando fallback anti-spam en memoria: %v", redisAddr, err)
		} else {
			defer rdb.Close()
		}
		cancelPing()
	}

	// 10. Configurar rutas y middlewares.
	authValidator := middlewares.NewAuthServiceTokenValidator(authServiceURL)
	router := gin.Default()
	authMiddleware := controllers.AuthRequired(services.NewHTTPFeedIdentityVerifier(authServiceURL, authTimeout))
	router.Use(middlewares.OptionalAuthMiddleware(authValidator))
	router.Use(middlewares.AntiSpamMiddleware(rdb))

	// Rutas protegidas con autenticaci?n y middlewares.
	routes.SetupRoutes(router, authMiddleware, feedController, likeController, commentController, postController, interactionController, minioClient)
	routes.SetupCommentLikeRoutes(router, commentLikeController, authMiddleware)

	commentLikeRoutes := router.Group("")
	commentLikeRoutes.Use(authMiddleware)
	commentLikeRoutes.POST("/comments/:id/likes", commentLikeController.AddLike)
	commentLikeRoutes.DELETE("/comments/:id/likes", commentLikeController.RemoveLike)

	logger.Info("http_server_started", "port", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Error al iniciar el servidor web: %v", err)
	}
}

func feedTimeout(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	timeout, err := time.ParseDuration(value)
	if err != nil || timeout <= 0 {
		log.Fatalf("Valor inválido para %s: %q", key, value)
	}
	return timeout
}
