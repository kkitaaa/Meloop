package main

import (
	"database/sql"
	"log"
	"os"

	"github.com/gin-gonic/gin"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/routes"
	"github.com/meloop/music-service/services"
	"github.com/meloop/services/common/logging"
)

func main() {
	logger := logging.New("music-service")
	logger.Info("service_started")

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = os.Getenv("DB_URL")
	}
	if dbURL == "" {
		dbURL = "postgresql://postgres:postgres@127.0.0.1:15422/postgres"
	}

	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		log.Fatalf("Error crítico: No se pudo inicializar conexión a PostgreSQL: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("Error crítico: No se pudo conectar a PostgreSQL: %v", err)
	}

	musicRepo := repositories.NewPostgresMusicRepository(db)
	musicService := services.NewMusicService(musicRepo)
	musicController := controllers.NewMusicController(musicService)

	router := gin.Default()
	router.Use(func(c *gin.Context) {
		if userID := c.GetHeader("X-User-ID"); userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	})

	routes.SetupRoutes(router, musicController)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8091"
	}

	logger.Info("http_server_started", "port", port)
	if err := router.Run(":" + port); err != nil {
		log.Fatalf("Error al iniciar music-service: %v", err)
	}
}
