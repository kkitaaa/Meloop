package main

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	infraMinio "github.com/meloop/infrastructure/minio"
	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/routes"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/logging"
)

func main() {
	// 1. Inicializar logger y configuración externa (incluye pesos RF-26)
	logger := logging.New("post-service")
	logger.Info("service_started")

	cfg := config.Load()

	// 2. Inicializar cliente de MinIO
	minioClient, err := infraMinio.InitClient()
	if err != nil {
		log.Printf("Advertencia: No se pudo conectar a MinIO: %v", err)
	}

	// 3. Conectar a Supabase Local / PostgreSQL
	db, err := gorm.Open(postgres.Open(cfg.DatabaseURL), &gorm.Config{})
	if err != nil {
		log.Fatalf("Error crítico: No se pudo conectar a la base de datos: %v", err)
	}

	// 4. Auto-migrar las tablas del módulo de likes, comentarios y publicaciones
	err = db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{})
	if err != nil {
		log.Fatalf("Error migrando la base de datos: %v", err)
	}

	// 5. Inicializar cliente de caché Redis para el Feed
	feedCache := repositories.NewRedisFeedCache(
		cfg.RedisURL,
		cfg.RedisPassword,
		cfg.FeedCacheTTL,
		cfg.PreferencesCacheTTL,
	)
	if pingErr := feedCache.Ping(context.Background()); pingErr != nil {
		log.Printf("Advertencia: Redis no disponible (%v), el feed operará con fallback directo a PostgreSQL", pingErr)
	} else {
		defer feedCache.Close()
	}

	// 6. Inyectar dependencias de Likes y Comentarios
	likeRepo := repositories.NewPostgresLikeRepository(db)
	likeService := services.NewLikeService(likeRepo)
	likeController := controllers.NewLikeController(likeService)

	commentRepo := repositories.NewPostgresCommentRepository(db)
	outboxContext, cancelOutbox := context.WithCancel(context.Background())
	defer cancelOutbox()
	go messaging.RunCommentOutbox(outboxContext, commentRepo)
	commentService := services.NewCommentService(commentRepo)
	commentController := controllers.NewCommentController(commentService)
	commentLikeRepo := repositories.NewPostgresCommentLikeRepository(db)
	commentLikeService := services.NewCommentLikeService(commentLikeRepo)
	commentLikeController := controllers.NewCommentLikeController(commentLikeService)

	// 7. Inyectar dependencias de Publicaciones (Post)
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Error crítico al obtener la conexión SQL: %v", err)
	}

	postRepo := repositories.NewPostRepository(sqlDB)
	postService := services.NewPostService(postRepo)
	postController := controllers.NewPostController(postService)

	// 8. Inyectar dependencias del Feed Personalizado (RF-26)
	feedRepo := repositories.NewPostgresFeedRepository(db)
	feedRepo.SetMusicServiceURL(cfg.MusicServiceURL)
	feedService := services.NewFeedService(feedRepo, cfg.FeedWeights)
	feedService.SetCache(feedCache)
	feedService.SetCandidatePoolMax(cfg.FeedCandidatePoolMax)
	feedController := controllers.NewFeedController(feedService)

	// 9. Configurar Rutas
	router := gin.Default()

	router.Use(func(c *gin.Context) {
		userID := c.GetHeader("X-User-ID")
		if userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	})

	routes.SetupRoutes(router, likeController, commentController, postController, minioClient)

	router.POST("/comments/:id/likes", commentLikeController.AddLike)
	router.DELETE("/comments/:id/likes/:userId", commentLikeController.RemoveLike)

	router.GET("/v1/feed", feedController.GetMainFeed)
	router.POST("/v1/posts/:id/like", likeController.AddLike)
	router.DELETE("/v1/posts/:id/like", likeController.RemoveLike)

	logger.Info("http_server_started", "port", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Error al iniciar el servidor web: %v", err)
	}
}
