package controllers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/client"
	"github.com/meloop/services/common/authz"
	"github.com/meloop/services/common/httpresponse"
)

const (
	ContextUserIDKey   = "moderation_user_id"
	ContextUserRoleKey = "moderation_user_role"
)

type SessionValidator interface {
	ValidateToken(context.Context, string) (client.ValidatedSession, error)
}

func ModerationRequired(validator SessionValidator) gin.HandlerFunc {
	return sessionRequired(validator, true)
}

// AuthenticatedRequired validates the session without requiring a moderator
// role; users need this middleware to submit content reports.
func AuthenticatedRequired(validator SessionValidator) gin.HandlerFunc {
	return sessionRequired(validator, false)
}

func sessionRequired(validator SessionValidator, moderatorOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
			httpresponse.UnauthorizedGin(c, "Token de sesión no proporcionado")
			c.Abort()
			return
		}
		token := strings.TrimSpace(header[len("Bearer "):])
		if token == "" {
			httpresponse.UnauthorizedGin(c, "Token de sesión no proporcionado")
			c.Abort()
			return
		}
		if validator == nil {
			httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "Servicio de autenticación no disponible")
			c.Abort()
			return
		}
		session, err := validator.ValidateToken(c.Request.Context(), token)
		if errors.Is(err, client.ErrInvalidSession) {
			httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
			c.Abort()
			return
		}
		if err != nil {
			httpresponse.ErrorGin(c, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "Servicio de autenticación no disponible")
			c.Abort()
			return
		}
		role, validRole := authz.NormalizeRole(session.Role)
		if strings.TrimSpace(session.UserID) == "" || !validRole {
			httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
			c.Abort()
			return
		}
		if moderatorOnly && role != authz.RoleModerador && role != authz.RoleAdmin {
			httpresponse.ForbiddenGin(c, "Se requiere rol de moderador o administrador")
			c.Abort()
			return
		}
		c.Request.Header.Del("X-User-ID")
		c.Request.Header.Del("X-User-Role")
		c.Request.Header.Del("X-Role")
		c.Set(ContextUserIDKey, strings.TrimSpace(session.UserID))
		c.Set(ContextUserRoleKey, role)
		c.Next()
	}
}
