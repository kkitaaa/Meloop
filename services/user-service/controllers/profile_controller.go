package controllers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/user-service/models"
	"github.com/meloop/user-service/services"
)

// ProfileController gestiona el endpoint HTTP de edición de perfil (RF-07)
type ProfileController struct {
	profileService services.ProfileService
}

// NewProfileController crea una nueva instancia de ProfileController
func NewProfileController(profileService services.ProfileService) *ProfileController {
	return &ProfileController{profileService: profileService}
}

// UpdateProfile maneja la actualización del perfil del usuario autenticado (PUT /v1/users/me/profile - RF-07)
func (ctrl *ProfileController) UpdateProfile(c *gin.Context) {
	userID := c.GetString(ContextUserIDKey)
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}

	var req models.UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	updated, err := ctrl.profileService.UpdateProfile(c.Request.Context(), userID, &req)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpresponse.ErrValidation,
				valErr.Message,
				details,
			)
			return
		}

		if errors.Is(err, services.ErrUserNotFound) {
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
			return
		}

		if errors.Is(err, services.ErrMediaStorageFailed) {
			httpresponse.ErrorGin(
				c,
				http.StatusBadGateway,
				httpresponse.ErrInternal,
				"Error en el almacenamiento de objetos multimedia. La actualización del perfil fue cancelada para preservar la consistencia.",
			)
			return
		}

		if errors.Is(err, services.ErrMediaNotFound) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpresponse.ErrValidation,
				"El archivo multimedia especificado no existe en el almacenamiento",
				map[string]string{"issue": "media_not_found"},
			)
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, updated)
}

// GetOwnProfile consulta el perfil del usuario autenticado (GET /v1/users/me/profile - RF-06)
func (ctrl *ProfileController) GetOwnProfile(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}

	ctrl.handleOwnProfile(c, userID)
}

// GetUserProfile consulta el perfil de otro usuario identificado por su ID (GET /v1/users/:id/profile - RF-06)
func (ctrl *ProfileController) GetUserProfile(c *gin.Context) {
	requestingUserID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if requestingUserID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}

	targetID := strings.TrimSpace(c.Param("id"))
	if targetID == "" {
		httpresponse.NotFoundGin(c, "Usuario no encontrado")
		return
	}

	// Si el ID solicitado es "me" o coincide con el propio solicitante, devolver perfil propio
	if targetID == "me" || targetID == requestingUserID {
		ctrl.handleOwnProfile(c, requestingUserID)
		return
	}

	profile, err := ctrl.profileService.GetThirdPartyProfile(c.Request.Context(), requestingUserID, targetID)
	if err != nil {
		if errors.Is(err, services.ErrBlocked) {
			// RN-09: Recurso no disponible ante bloqueo bidireccional sin confirmar existencia
			httpresponse.NotFoundGin(c, "Perfil no disponible")
			return
		}
		if errors.Is(err, services.ErrUserNotFound) {
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, profile)
}

func (ctrl *ProfileController) handleOwnProfile(c *gin.Context, userID string) {
	profile, err := ctrl.profileService.GetOwnProfile(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, services.ErrUserNotFound) {
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, profile)
}

// SearchUsers busca usuarios reales por username respetando bloqueos bidireccionales (GET /v1/search/users).
func (ctrl *ProfileController) SearchUsers(c *gin.Context) {
	viewerID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if viewerID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}

	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		query = strings.TrimSpace(c.Query("query"))
	}

	limit := 20
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			httpresponse.BadRequestGin(c, "El parámetro limit debe ser un entero positivo")
			return
		}
		limit = parsed
	}

	result, err := ctrl.profileService.SearchUsers(c.Request.Context(), viewerID, query, limit)
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, result)
}
