package routes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/services"
	"github.com/meloop/services/common/httpresponse"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func SetupRoutes(router *gin.Engine, musicCtrl *controllers.MusicController) {
	router.GET("/health", func(c *gin.Context) {
		httpresponse.SuccessGin(c, http.StatusOK, gin.H{
			"service": "music-service",
			"status":  "ok",
		})
	})

	music := router.Group("/v1/music", musicRequestContext)
	music.GET("/search", musicCtrl.Search)
	music.GET("/tracks/:id", musicCtrl.Track)
	music.GET("/artists/:id", musicCtrl.Artist)
	music.GET("/albums/:id", musicCtrl.Album)
	internal := router.Group("/internal/v1/music", musicRequestContext)
	internal.GET("/genres/:genre/artists", musicCtrl.GenreArtists)
	internal.POST("/preferences/batch", musicCtrl.PreferencesBatch)
}

func musicRequestContext(c *gin.Context) {
	id := c.GetHeader("X-Request-ID")
	if !requestIDPattern.MatchString(id) {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			httpresponse.ErrorGin(c, http.StatusInternalServerError, "INTERNAL_ERROR", "No se pudo identificar la solicitud")
			c.Abort()
			return
		}
		id = hex.EncodeToString(random[:])
	}
	c.Header("X-Request-ID", id)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	ctx = services.WithRequestID(ctx, id)
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}
