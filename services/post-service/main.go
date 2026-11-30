package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	infraMinio "github.com/meloop/infrastructure/minio"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/routes"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/logging"
)

func initRedisForRestrictions() *redis.Client {
	rawURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if rawURL == "" {
		rawURL = "redis://127.0.0.1:6379/0"
	}

	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		opts = &redis.Options{
			Addr: rawURL,
		}
	}

	if pwd := strings.TrimSpace(os.Getenv("REDIS_PASSWORD")); pwd != "" {
		opts.Password = pwd
	}

	return redis.NewClient(opts)
}

func main() {
	logger := logging.New("post-service")
	logger.Info("service_started")

	minioClient, err := infraMinio.InitClient()
	if err != nil {
		log.Printf("Advertencia: No se pudo conectar a MinIO: %v", err)
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = os.Getenv("DB_URL")
	}
	if dbURL == "" {
		dbURL = "postgresql://postgres:postgres@127.0.0.1:15422/postgres"
	}

	db, err := gorm.Open(postgres.Open(dbURL), &gorm.Config{})
	if err != nil {
		log.Fatalf("Error crítico: No se pudo conectar a la base de datos: %v", err)
	}

	err = db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{})
	if err != nil {
		log.Fatalf("Error migrando la base de datos: %v", err)
	}

	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()

	redisClient := initRedisForRestrictions()
	defer redisClient.Close()

	restrictionChecker := services.NewPostingRestrictionChecker(os.Getenv("USER_SERVICE_URL"), redisClient)
	go messaging.RunRestrictionEventsConsumer(bgCtx, restrictionChecker)

	likeRepo := repositories.NewPostgresLikeRepository(db)
	likeService := services.NewLikeService(likeRepo)
	likeController := controllers.NewLikeController(likeService)

	commentRepo := repositories.NewPostgresCommentRepository(db)
	go messaging.RunCommentOutbox(bgCtx, commentRepo)
	commentService := services.NewCommentService(commentRepo)
	commentController := controllers.NewCommentController(commentService, restrictionChecker)
	commentLikeRepo := repositories.NewPostgresCommentLikeRepository(db)
	commentLikeService := services.NewCommentLikeService(commentLikeRepo)
	commentLikeController := controllers.NewCommentLikeController(commentLikeService)

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Error crítico al obtener la conexión SQL: %v", err)
	}

	postRepo := repositories.NewPostRepository(sqlDB)
	postService := services.NewPostService(postRepo)
	postController := controllers.NewPostController(postService, restrictionChecker)

	interactionController := controllers.NewInteractionController(restrictionChecker)

	feedRepo := repositories.NewPostgresFeedRepository(db)
	feedService := services.NewFeedService(feedRepo)
	feedController := controllers.NewFeedController(feedService)

	router := gin.Default()

	router.Use(func(c *gin.Context) {
		userID := c.GetHeader("X-User-ID")
		if userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	})

	routes.SetupRoutes(router, likeController, commentController, postController, minioClient)
	routes.SetupInteractionRoutes(router, interactionController)

	router.POST("/comments/:id/likes", commentLikeController.AddLike)
	router.DELETE("/comments/:id/likes/:userId", commentLikeController.RemoveLike)

	router.GET("/v1/feed", feedController.GetMainFeed)

	router.POST("/v1/posts/:id/like", likeController.AddLike)
	router.DELETE("/v1/posts/:id/like", likeController.RemoveLike)

	logger.Info("http_server_started", "port", "8084")
	if err := router.Run(":8084"); err != nil {
		log.Fatalf("Error al iniciar el servidor web: %v", err)
	}
}
