package controllers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/media-service/models"
	"github.com/meloop/media-service/services"
	"github.com/meloop/services/common/httpresponse"
)

const ContextUserIDKey = "user_id"
const ContextAuthorizationKey = "authorization"

var ErrInvalidSession = errors.New("invalid session")
var ErrSessionServiceUnavailable = errors.New("session service unavailable")

type SessionVerifier interface {
	AuthenticatedUserID(ctx context.Context, authorization string) (string, error)
}

// MediaController gestiona los endpoints HTTP de multimedia para foto y banner de perfil (REI-03 / CU-03)
type MediaController struct {
	mediaService    services.MediaService
	sessionVerifier SessionVerifier
}

// NewMediaController crea una nueva instancia de MediaController
func NewMediaController(mediaService services.MediaService, sessionVerifiers ...SessionVerifier) *MediaController {
	var sessionVerifier SessionVerifier
	if len(sessionVerifiers) > 0 {
		sessionVerifier = sessionVerifiers[0]
	}
	return &MediaController{mediaService: mediaService, sessionVerifier: sessionVerifier}
}

func (ctrl *MediaController) RequireAuthenticatedSession(c *gin.Context) {
	parts := strings.Fields(strings.TrimSpace(c.GetHeader("Authorization")))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		httpresponse.UnauthorizedGin(c, "Token de sesión no proporcionado")
		c.Abort()
		return
	}
	if ctrl.sessionVerifier == nil {
		httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "Servicio de autenticación no disponible")
		c.Abort()
		return
	}

	authorization := "Bearer " + parts[1]
	userID, err := ctrl.sessionVerifier.AuthenticatedUserID(c.Request.Context(), authorization)
	if errors.Is(err, ErrInvalidSession) {
		httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
		c.Abort()
		return
	}
	if err != nil {
		httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "Servicio de autenticación no disponible")
		c.Abort()
		return
	}

	userID = strings.TrimSpace(userID)
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
		c.Abort()
		return
	}

	c.Set(ContextUserIDKey, userID)
	c.Set(ContextAuthorizationKey, authorization)
	c.Next()
}

// GeneratePresignedUpload genera una URL prefirmada para que el usuario autenticado cargue su foto o banner directamente a MinIO/S3 (REI-03)
func (ctrl *MediaController) GeneratePresignedUpload(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada para solicitar URL prefirmada")
		return
	}

	var req models.PresignedUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	resp, err := ctrl.mediaService.CreatePresignedUpload(c.Request.Context(), userID, &req)
	if err != nil {
		if errors.Is(err, services.ErrUnauthorized) {
			httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
			return
		}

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

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, resp)
}

// GeneratePresignedDownload solo entrega un enlace si el servicio confirma la autorización.
func (ctrl *MediaController) GeneratePresignedDownload(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada para solicitar URL de descarga")
		return
	}

	objectKey := strings.TrimSpace(c.Query("key"))
	if objectKey == "" {
		objectKey = strings.TrimSpace(c.Query("object_key"))
	}
	if objectKey == "" {
		httpresponse.BadRequestGin(c, "El parámetro 'key' u 'object_key' es obligatorio")
		return
	}

	response, err := ctrl.mediaService.CreatePresignedDownload(
		c.Request.Context(),
		userID,
		objectKey,
		c.GetString(ContextAuthorizationKey),
	)
	if err != nil {
		if errors.Is(err, services.ErrUnauthorized) {
			httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
			return
		}
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			httpresponse.ErrorWithDetailsGin(c, http.StatusBadRequest, httpresponse.ErrValidation, valErr.Message,
				map[string]string{"field": valErr.Field, "issue": valErr.Issue})
			return
		}
		if errors.Is(err, services.ErrAccessDenied) {
			httpresponse.ErrorGin(c, http.StatusForbidden, "MEDIA_ACCESS_DENIED", "No tienes permiso para acceder a este archivo")
			return
		}
		if errors.Is(err, services.ErrAuthorizationUnavailable) {
			httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "MEDIA_AUTHORIZATION_UNAVAILABLE", "No se pudo verificar el acceso al archivo")
			return
		}
		if errors.Is(err, services.ErrObjectNotFound) {
			httpresponse.NotFoundGin(c, "El archivo multimedia no existe en el almacenamiento")
			return
		}
		if errors.Is(err, services.ErrStorageUnreachable) {
			httpresponse.ErrorGin(c, http.StatusBadGateway, httpresponse.ErrInternal, "No se pudo conectar con el almacenamiento MinIO/S3")
			return
		}
		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, response)
}

// VerifyMedia verifica si un objeto ya fue subido exitosamente a MinIO/S3 antes de persistirlo en el perfil (CU-03)
func (ctrl *MediaController) VerifyMedia(c *gin.Context) {
	var objectKey string

	if c.Request.Method == http.MethodPost {
		var req models.VerifyMediaRequest
		if err := c.ShouldBindJSON(&req); err == nil && req.ObjectKey != "" {
			objectKey = req.ObjectKey
		}
	}

	if objectKey == "" {
		objectKey = c.Query("key")
		if objectKey == "" {
			objectKey = c.Query("object_key")
		}
	}

	if strings.TrimSpace(objectKey) == "" {
		httpresponse.BadRequestGin(c, "El parámetro 'object_key' o 'key' es obligatorio")
		return
	}

	resp, err := ctrl.mediaService.VerifyMedia(c.Request.Context(), objectKey)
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

		if errors.Is(err, services.ErrObjectNotFound) {
			httpresponse.NotFoundGin(c, "El archivo multimedia no existe en el almacenamiento")
			return
		}

		if errors.Is(err, services.ErrStorageUnreachable) {
			httpresponse.ErrorGin(c, http.StatusBadGateway, httpresponse.ErrInternal, "No se pudo conectar con el almacenamiento MinIO/S3")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, resp)
}

// ResolveProfileImageURLs devuelve URLs de descarga firmadas para fotos de perfil existentes.
func (ctrl *MediaController) ResolveProfileImageURLs(c *gin.Context) {
	var req models.ProfileImageURLsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	urls, err := ctrl.mediaService.ResolveProfileImageURLs(c.Request.Context(), req.ObjectKeys)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpresponse.ErrValidation,
				valErr.Message,
				map[string]string{"field": valErr.Field, "issue": valErr.Issue},
			)
			return
		}
		if errors.Is(err, services.ErrStorageUnreachable) {
			httpresponse.ErrorGin(c, http.StatusBadGateway, httpresponse.ErrInternal, "No se pudo conectar con el almacenamiento MinIO/S3")
			return
		}
		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, models.ProfileImageURLsResponse{URLs: urls})
}
