package controllers

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
)

const (
	ContextUserIDKey   = "gateway_user_id"
	ContextUserRoleKey = "gateway_user_role"
)

type validatedSession struct {
	Success bool `json:"success"`
	Data    struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	} `json:"data"`
}

func stripUntrustedIdentityHeaders(r *http.Request) {
	for _, header := range untrustedIdentityHeaders {
		r.Header.Del(header)
	}
}

// BlockInternalRoutes rechaza el acceso externo a rutas /internal/* de microservicios.
func BlockInternalRoutes(stripPrefix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		originalPath := c.Request.URL.Path
		strippedPath := originalPath
		if stripPrefix != "" && strings.HasPrefix(originalPath, stripPrefix) {
			strippedPath = strings.TrimPrefix(originalPath, stripPrefix)
			if strippedPath == "" {
				strippedPath = "/"
			}
		}
		if isInternalPath(originalPath) || isInternalPath(strippedPath) {
			httpresponse.ForbiddenGin(c, "Acceso denegado a ruta interna")
			c.Abort()
			return
		}
		c.Next()
	}
}

// SessionAuth exige una sesión Bearer válida contra auth-service y propaga la identidad verificada.
func SessionAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !authenticateSession(c) {
			return
		}
		c.Next()
	}
}

// OptionalSessionAuth elimina encabezados de identidad no confiables y, si llega un token
// Authorization, lo valida contra auth-service y propaga la identidad verificada.
func OptionalSessionAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		stripUntrustedIdentityHeaders(c.Request)
		if strings.TrimSpace(c.GetHeader("Authorization")) == "" {
			c.Next()
			return
		}
		if !authenticateSession(c) {
			return
		}
		c.Next()
	}
}

func authenticateSession(c *gin.Context) bool {
	stripUntrustedIdentityHeaders(c.Request)

	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if authHeader == "" {
		httpresponse.UnauthorizedGin(c, "Token de sesion no proporcionado")
		c.Abort()
		return false
	}

	authURL := strings.TrimRight(os.Getenv("AUTH_SERVICE_URL"), "/")
	if authURL == "" {
		authURL = "http://localhost:8083"
	}

	request, err := http.NewRequestWithContext(
		c.Request.Context(),
		http.MethodGet,
		authURL+"/auth/validate",
		nil,
	)
	if err != nil {
		httpresponse.ErrorGin(c, http.StatusBadGateway, "BAD_GATEWAY", "No se pudo preparar la validacion de sesion")
		c.Abort()
		return false
	}
	request.Header.Set("Authorization", authHeader)

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		httpresponse.ErrorGin(c, http.StatusBadGateway, "BAD_GATEWAY", "El servicio de autenticacion no esta disponible")
		c.Abort()
		return false
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		httpresponse.UnauthorizedGin(c, "Sesion invalida o expirada")
		c.Abort()
		return false
	}
	if response.StatusCode != http.StatusOK {
		httpresponse.ErrorGin(c, http.StatusBadGateway, "BAD_GATEWAY", "El servicio de autenticacion no pudo validar la sesion")
		c.Abort()
		return false
	}

	var session validatedSession
	if err := json.NewDecoder(response.Body).Decode(&session); err != nil || !session.Success {
		httpresponse.ErrorGin(c, http.StatusBadGateway, "BAD_GATEWAY", "Respuesta invalida del servicio de autenticacion")
		c.Abort()
		return false
	}

	userID := strings.TrimSpace(session.Data.ID)
	if userID == "" {
		httpresponse.ErrorGin(c, http.StatusBadGateway, "BAD_GATEWAY", "El servicio de autenticacion no devolvio la identidad")
		c.Abort()
		return false
	}

	role := strings.ToLower(strings.TrimSpace(session.Data.Role))
	c.Request.Header.Set("X-User-ID", userID)
	if role != "" {
		c.Request.Header.Set("X-User-Role", role)
	}

	c.Set(ContextUserIDKey, userID)
	c.Set(ContextUserRoleKey, role)
	return true
}
