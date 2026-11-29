package controllers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/social-service/services"
)

const ContextUserIDKey = "user_id"

func AuthRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if value, exists := c.Get(ContextUserIDKey); exists {
			if userID, ok := value.(string); ok && strings.TrimSpace(userID) != "" {
				c.Set(ContextUserIDKey, strings.TrimSpace(userID))
				c.Next()
				return
			}
		}

		userID := strings.TrimSpace(c.GetHeader("X-User-ID"))
		if userID == "" {
			httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
			c.Abort()
			return
		}
		c.Set(ContextUserIDKey, userID)
		c.Next()
	}
}

// AuthRequiredWithSessionValidation valida el token Bearer real contra auth-service
// e ignora cualquier cabecera X-User-ID enviada por el cliente.
func AuthRequiredWithSessionValidation(validator services.SessionValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, err := validator.ValidateSession(c.Request.Context(), c.GetHeader("Authorization"))
		if err != nil {
			if errors.Is(err, services.ErrInvalidSession) {
				httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
				c.Abort()
				return
			}
			httpresponse.ErrorGin(
				c,
				http.StatusServiceUnavailable,
				"AUTH_SERVICE_UNAVAILABLE",
				"No se pudo validar la sesión de usuario",
			)
			c.Abort()
			return
		}
		if strings.TrimSpace(userID) == "" {
			httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
			c.Abort()
			return
		}
		c.Set(ContextUserIDKey, strings.TrimSpace(userID))
		c.Next()
	}
}
