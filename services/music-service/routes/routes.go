package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/controllers"
)

func SetupRoutes(router *gin.Engine, musicController *controllers.MusicController) {
	for _, prefix := range []string{"/api/v1/music", "/music"} {
		group := router.Group(prefix)
		{
			group.GET("/search", musicController.Search)
			group.GET("/:id", musicController.GetSongByID)
			group.POST("", musicController.CreateSong)
		}
	}

	v1 := router.Group("/v1/music")
	v1.GET("/search", musicController.SearchMusic)
	v1.GET("/catalog/search", musicController.Search)
	v1.GET("/:id", musicController.GetSongByID)
	v1.POST("", musicController.CreateSong)
}
