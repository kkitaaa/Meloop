package controllers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/services"
)

type MusicController struct {
	musicService *services.MusicService
}

func NewMusicController(musicService *services.MusicService) *MusicController {
	return &MusicController{musicService: musicService}
}

func parseMusicPagination(c *gin.Context) (int, int, bool) {
	limit := services.DefaultMusicSearchLimit
	offset := 0

	if rawLimit := c.Query("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "parámetro limit inválido"})
			return 0, 0, false
		}
		limit = parsed
	}

	if rawOffset := c.Query("offset"); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "parámetro offset inválido"})
			return 0, 0, false
		}
		offset = parsed
	}

	return limit, offset, true
}

// Search busca contenido musical por título, artista o spotify_id (CU-10)
func (ctrl *MusicController) Search(c *gin.Context) {
	limit, offset, ok := parseMusicPagination(c)
	if !ok {
		return
	}

	page, err := ctrl.musicService.SearchSongs(c.Request.Context(), models.SongSearchFilters{
		Query:       c.Query("q"),
		Artist:      c.Query("artist"),
		SpotifyID:   c.Query("spotify_id"),
		RequesterID: c.GetString("userID"),
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, page)
}

// GetSongByID obtiene una canción y sus publicaciones asociadas visibles (CU-10)
func (ctrl *MusicController) GetSongByID(c *gin.Context) {
	postsLimit := services.DefaultMusicSearchLimit
	if rawLimit := c.Query("posts_limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "parámetro posts_limit inválido"})
			return
		}
		postsLimit = parsed
	}

	detail, err := ctrl.musicService.GetSongDetail(
		c.Request.Context(),
		c.Param("id"),
		c.GetString("userID"),
		postsLimit,
	)
	if err != nil {
		if errors.Is(err, repositories.ErrSongNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, detail)
}

// CreateSong registra o actualiza una canción en el catálogo
func (ctrl *MusicController) CreateSong(c *gin.Context) {
	var req models.CreateSongRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos de canción inválidos"})
		return
	}

	song, err := ctrl.musicService.RegisterSong(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, services.ErrInvalidSongInput) || errors.Is(err, services.ErrInvalidSpotifyID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, song)
}
