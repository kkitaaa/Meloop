package controllers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
	"github.com/meloop/services/common/security"
)

// SignClientIP firma la IP resuelta por el Gateway para que Auth Service pueda
// distinguirla de una cabecera aportada por el cliente.
func SignClientIP(secret, clientIP string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(clientIP))
	return hex.EncodeToString(mac.Sum(nil))
}

// ProxyToService realiza un proxy inverso hacia un microservicio y maneja errores de comunicación
func ProxyToService(targetEnvVar string, defaultTarget string, stripPrefix string) gin.HandlerFunc {
	logger := logging.New("api-gateway")
	target := os.Getenv(targetEnvVar)
	internalGatewayToken, err := security.LoadInternalGatewayToken()
	if err != nil {
		logger.Error("internal_gateway_token_invalid", "error", err)
	}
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

		// El Gateway resuelve la IP del cliente con sus proxies de confianza.
		// Cualquier X-Client-IP aportada por el cliente se descarta. Solo se
		// envía IP y firma cuando el secreto compartido con Auth Service es
		// válido; sin secreto válido el servicio usará la IP peer de la conexión.
		c.Request.Header.Del("X-Client-IP")
		c.Request.Header.Del("X-Client-IP-Signature")
		if internalGatewayToken != "" {
			if clientIP := c.ClientIP(); clientIP != "" {
				c.Request.Header.Set("X-Client-IP", clientIP)
				c.Request.Header.Set("X-Client-IP-Signature", SignClientIP(internalGatewayToken, clientIP))
			}
		}

		c.Request.Header.Del("X-User-ID")
		c.Request.Header.Del("X-User-Id")
		c.Request.Header.Del("X-User-Role")
		c.Request.Header.Del("X-Role")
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

		// Recortar prefijo si está configurado
		if stripPrefix != "" && strings.HasPrefix(originalPath, stripPrefix) {
			c.Request.URL.Path = strings.TrimPrefix(originalPath, stripPrefix)
			if c.Request.URL.Path == "" {
				c.Request.URL.Path = "/"
			}
		}

		proxy.ServeHTTP(c.Writer, c.Request)
	}
}

// ProxyVersionedUsers keeps the existing /v1/users subtree on user-service
// while routing authenticated music preference requests to music-service.
func ProxyVersionedUsers() gin.HandlerFunc {
	userProxy := ProxyToService("USER_SERVICE_URL", "http://localhost:8082", "")
	musicProxy := ProxyToService("MUSIC_SERVICE_URL", "http://localhost:8090", "")
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path == "/v1/users/me/music-preferences" || strings.HasPrefix(path, "/v1/users/me/music-preferences/") {
			if !authenticateSession(c) {
				return
			}
			musicProxy(c)
			return
		}
		userProxy(c)
	}
}
