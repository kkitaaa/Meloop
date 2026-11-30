package main

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/api-gateway/controllers"
	"github.com/meloop/api-gateway/routes"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
	"github.com/meloop/services/common/security"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	logger := logging.New("api-gateway")
	if _, err := security.LoadInternalGatewayToken(); err != nil {
		logger.Error("internal_gateway_token_invalid", "error", err)
		os.Exit(1)
	}
	logger.Info("service_started", "port", port)
	router := gin.New()
	if err := router.SetTrustedProxies(trustedProxies(os.Getenv("TRUSTED_PROXIES"))); err != nil {
		logger.Warn("trusted_proxies_invalid", "error", err)
		// Sin proxies de confianza, ClientIP() usa únicamente el peer de la conexión.
		_ = router.SetTrustedProxies(nil)
	}
	router.Use(logging.GinMiddleware(logger))
	router.Use(httpresponse.GinRecoveryWithLogger(logger))
	router.Use(controllers.SwaggerUICORS())

	routes.SetupRoutes(router)

	if err := router.Run(":" + port); err != nil {
		logger.Error("service_stopped", "error", err)
	}
}

// trustedProxies devuelve las redes autorizadas para aportar X-Forwarded-For.
// Por defecto solo se confía en loopback: una cabecera aportada por un cliente
// no debe aceptarse como IP real. En Kubernetes hay que configurar
// explícitamente TRUSTED_PROXIES con la CIDR verificada de los pods del Ingress.
func trustedProxies(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{"127.0.0.1", "::1"}
	}
	var result []string
	for _, entry := range strings.Split(raw, ",") {
		if value := strings.TrimSpace(entry); value != "" {
			result = append(result, value)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
