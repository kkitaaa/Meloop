package controllers

import (
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
)

var untrustedIdentityHeaders = []string{
	"X-User-ID",
	"X-User-Id",
	"X-User-Role",
	"X-Role",
}

func isInternalPath(targetPath string) bool {
	cleaned := path.Clean("/" + targetPath)
	return cleaned == "/internal" || strings.HasPrefix(cleaned, "/internal/")
}

// ProxyToService realiza un proxy inverso hacia un microservicio y maneja errores de comunicación
func ProxyToService(targetEnvVar string, defaultTarget string, stripPrefix string) gin.HandlerFunc {
	logger := logging.New("api-gateway")
	target := os.Getenv(targetEnvVar)
	if target == "" {
		target = defaultTarget
	}

	targetURL, err := url.Parse(target)
	if err != nil {
		logger.Error("proxy_target_invalid", "target_env", targetEnvVar, "error", err)
		panic(err)
	}

	proxy := httputil.NewSingleHostReverseProxy(targetURL)

	// Manejo personalizado de errores cuando el microservicio de destino no responde o falla
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		logger.Error("proxy_request_failed", "target_env", targetEnvVar, "method", r.Method, "path", r.URL.Path, "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)

		response := httpresponse.Response{
			Success: false,
			Data:    nil,
			Error: &httpresponse.ErrorBody{
				Code:    "BAD_GATEWAY",
				Message: "El microservicio de destino no está disponible o ha fallado la conexión",
				Details: err.Error(),
			},
		}
		_ = json.NewEncoder(w).Encode(response)
	}

	return func(c *gin.Context) {
		originalPath := c.Request.URL.Path

		// Recortar prefijo si está configurado
		if stripPrefix != "" && strings.HasPrefix(originalPath, stripPrefix) {
			c.Request.URL.Path = strings.TrimPrefix(originalPath, stripPrefix)
			if c.Request.URL.Path == "" {
				c.Request.URL.Path = "/"
			}
		}

		// Bloquear acceso externo a rutas internas de microservicios
		if isInternalPath(originalPath) || isInternalPath(c.Request.URL.Path) {
			httpresponse.ForbiddenGin(c, "Acceso denegado a ruta interna")
			return
		}

		// Eliminar cabeceras de identidad proporcionadas por el cliente y propagar solo la identidad verificada por el Gateway
		stripUntrustedIdentityHeaders(c.Request)
		if userID, exists := c.Get(ContextUserIDKey); exists {
			if value, ok := userID.(string); ok && strings.TrimSpace(value) != "" {
				c.Request.Header.Set("X-User-ID", strings.TrimSpace(value))
			}
		}
		if role, exists := c.Get(ContextUserRoleKey); exists {
			if value, ok := role.(string); ok && strings.TrimSpace(value) != "" {
				c.Request.Header.Set("X-User-Role", strings.TrimSpace(value))
			}
		}

		proxy.ServeHTTP(c.Writer, c.Request)
	}
}

func ProxyMusicToServices() gin.HandlerFunc {
	musicProxy := ProxyToService(
		"MUSIC_SERVICE_URL",
		"http://localhost:8091",
		"",
	)
	userProxy := ProxyToService(
		"USER_SERVICE_URL",
		"http://localhost:8082",
		"",
	)

	return func(c *gin.Context) {
		path := strings.TrimSuffix(c.Request.URL.Path, "/")
		if path == "/v1/music/preferences" || strings.HasPrefix(path, "/v1/music/preferences/") {
			userProxy(c)
			return
		}
		musicProxy(c)
	}
}
