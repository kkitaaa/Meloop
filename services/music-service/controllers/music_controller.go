package controllers

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/services"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
)

var spotifyIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)

type Catalog interface {
	Search(context.Context, string, string, int, int) (map[string]any, error)
	Detail(context.Context, string, string) (map[string]any, error)
	GenreArtists(context.Context, string, int, string) (services.GenreArtistsPage, error)
}

func (ctrl *MusicController) GenreArtists(c *gin.Context) {
	limit, err := queryInt(c, "limit", 50)
	if err != nil || limit < 1 || limit > 50 {
		invalidParameter(c, "limit debe estar entre 1 y 50")
		return
	}
	page, err := ctrl.catalog.GenreArtists(c.Request.Context(), c.Param("genre"), limit, c.Query("cursor"))
	switch {
	case errors.Is(err, services.ErrGenreNotFound):
		httpresponse.ErrorGin(c, http.StatusNotFound, "GENRE_NOT_FOUND", "No se encontró el género musical")
	case errors.Is(err, services.ErrInvalidCursor):
		invalidParameter(c, "cursor inválido para esta consulta")
	case err != nil:
		writeCatalogError(c, err)
	default:
		c.JSON(http.StatusOK, page)
	}
}

type MusicController struct {
	catalog     Catalog
	preferences *services.PreferencesBatchService
}

func NewMusicController(catalog Catalog) *MusicController {
	return &MusicController{catalog: catalog}
}

func (ctrl *MusicController) SetPreferencesBatch(service *services.PreferencesBatchService) {
	ctrl.preferences = service
}

func (ctrl *MusicController) PreferencesBatch(c *gin.Context) {
	var request struct {
		UserIDs []string `json:"user_ids"`
		Types   []string `json:"types"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
	if err := c.ShouldBindJSON(&request); err != nil {
		invalidParameter(c, "solicitud de preferencias inválida")
		return
	}
	if ctrl.preferences == nil {
		httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "PREFERENCES_UNAVAILABLE", "El servicio de preferencias no está disponible")
		return
	}
	result, err := ctrl.preferences.Get(c.Request.Context(), request.UserIDs, request.Types)
	switch {
	case errors.Is(err, services.ErrTooManyUsers):
		httpresponse.ErrorGin(c, http.StatusUnprocessableEntity, "TOO_MANY_USERS", "El límite es de 200 usuarios")
	case errors.Is(err, services.ErrInvalidBatch):
		invalidParameter(c, "usuarios o tipos de preferencias inválidos")
	case err != nil:
		searchLogger := logging.New("music-service")
		searchLogger.Error("preferences_batch_failed", "error", err, "request_id", c.GetHeader("X-Request-ID"))
		httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "PREFERENCES_UNAVAILABLE", "No se pudieron consultar las preferencias")
	default:
		c.JSON(http.StatusOK, gin.H{"preferences": result})
	}
}

func (ctrl *MusicController) Search(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 100 {
		invalidParameter(c, "q debe contener entre 1 y 100 caracteres")
		return
	}

	itemType := c.DefaultQuery("type", "track")
	switch itemType {
	case "track", "artist", "album", "genre":
	default:
		invalidParameter(c, "type debe ser track, artist, album o genre")
		return
	}

	offset, err := queryInt(c, "offset", 0)
	if err != nil || offset < 0 || offset > 1000 {
		invalidParameter(c, "offset debe estar entre 0 y 1000")
		return
	}
	limit, err := queryInt(c, "limit", 10)
	if err != nil || limit < 1 || limit > 20 {
		invalidParameter(c, "limit debe estar entre 1 y 20")
		return
	}
	if itemType != "genre" && offset+limit > 1010 {
		invalidParameter(c, "offset y limit exceden el rango accesible de Spotify")
		return
	}

	result, err := ctrl.catalog.Search(c.Request.Context(), query, itemType, offset, limit)
	if err != nil {
		writeCatalogError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func invalidParameter(c *gin.Context, message string) {
	httpresponse.ErrorGin(c, http.StatusBadRequest, "INVALID_PARAMETER", message)
}

func (ctrl *MusicController) Track(c *gin.Context) {
	ctrl.detail(c, "tracks")
}

func (ctrl *MusicController) Artist(c *gin.Context) {
	ctrl.detail(c, "artists")
}

func (ctrl *MusicController) Album(c *gin.Context) {
	ctrl.detail(c, "albums")
}

func (ctrl *MusicController) detail(c *gin.Context, itemType string) {
	spotifyID := c.Param("id")
	if !spotifyIDPattern.MatchString(spotifyID) {
		invalidParameter(c, "id debe ser un ID de Spotify válido")
		return
	}

	result, err := ctrl.catalog.Detail(c.Request.Context(), itemType, spotifyID)
	if err != nil {
		writeCatalogError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func queryInt(c *gin.Context, key string, fallback int) (int, error) {
	raw := c.Query(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}

func writeCatalogError(c *gin.Context, err error) {
	var spotifyErr *services.SpotifyAPIError
	if errors.As(err, &spotifyErr) {
		switch spotifyErr.StatusCode {
		case http.StatusNotFound:
			httpresponse.ErrorGin(c, http.StatusNotFound, "MUSIC_NOT_FOUND", "No se encontró el elemento musical")
			return
		case http.StatusTooManyRequests:
			if spotifyErr.RetryAfter != "" {
				c.Header("Retry-After", spotifyErr.RetryAfter)
			}
			httpresponse.ErrorGin(
				c,
				http.StatusServiceUnavailable,
				"MUSIC_RATE_LIMITED",
				"Spotify limitó temporalmente las consultas",
			)
			return
		}
	}

	httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE", "No se pudo consultar el catálogo musical")
}
