package controllers

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/services"
	"github.com/meloop/music-service/spotify"
)

type MusicController struct {
	musicService  *services.MusicService
	searchService *services.MusicSearchService
	logger        *slog.Logger
}

// NewMusicController accepts the catalog service and, when supplied, the Spotify search service.
func NewMusicController(catalog any, dependencies ...any) *MusicController {
	ctrl := &MusicController{}
	dependencies = append([]any{catalog}, dependencies...)
	for _, dependency := range dependencies {
		switch value := dependency.(type) {
		case *services.MusicService:
			ctrl.musicService = value
		case *services.MusicSearchService:
			ctrl.searchService = value
		case *slog.Logger:
			ctrl.logger = value
		}
	}
	return ctrl
}

// SearchMusic searches Spotify-backed music using the provider search endpoint.
func (ctrl *MusicController) SearchMusic(c *gin.Context) {
	if ctrl.searchService == nil {
		c.JSON(http.StatusServiceUnavailable, models.ErrorResponse{Error: "MUSIC_PROVIDER_UNAVAILABLE", Message: "La búsqueda musical no está disponible"})
		return
	}
	resp, err := ctrl.searchService.Search(c.Request.Context(), c.Query("q"), c.Query("type"), c.Query("limit"), c.Query("offset"))
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			c.JSON(http.StatusBadRequest, models.ErrorResponse{Error: "INVALID_PARAMETER", Message: valErr.Message})
			return
		}
		var rateErr *spotify.RateLimitError
		if errors.As(err, &rateErr) {
			c.Header("Retry-After", rateErr.RetryAfter)
			c.JSON(http.StatusServiceUnavailable, models.ErrorResponse{Error: "MUSIC_RATE_LIMITED", Message: "Límite de consultas al proveedor musical alcanzado, intenta nuevamente más tarde"})
			return
		}
		if ctrl.logger != nil {
			ctrl.logger.Warn("music_search_provider_error", "error", err.Error())
		}
		c.JSON(http.StatusServiceUnavailable, models.ErrorResponse{Error: "MUSIC_PROVIDER_UNAVAILABLE", Message: "No se pudo completar la búsqueda musical en este momento"})
		return
	}
	c.JSON(http.StatusOK, resp)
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
