package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/controllers"
)

func SetupRoutes(router *gin.Engine, musicController *controllers.MusicController) {
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"service": "music-service", "status": "ok"})
	})

	for _, prefix := range []string{"/api/v1/music", "/v1/music", "/music"} {
		group := router.Group(prefix)
		{
			group.GET("/search", musicController.Search)
			group.GET("/:id", musicController.GetSongByID)
			group.POST("", musicController.CreateSong)
		}
	}
}
