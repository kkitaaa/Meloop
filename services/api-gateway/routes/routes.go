package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/api-gateway/controllers"
)

func SetupRoutes(router *gin.Engine) {
	router.GET("/health", controllers.Health)
	router.GET("/api/demo", controllers.DemoGet)
	router.POST("/api/demo", controllers.DemoPost)
	router.GET("/api/feed", controllers.Feed)

	// Enrutar dinámicamente peticiones bajo /test/* al microservicio de pruebas (recortando prefijo /test)
	router.Any("/test", controllers.ProxyToService("TEST_SERVICE_URL", "http://localhost:8081", "/test"))
	router.Any("/test/*any", controllers.ProxyToService("TEST_SERVICE_URL", "http://localhost:8081", "/test"))

	// Enrutar peticiones de usuarios (conservando el prefijo /users en el destino)
	router.Any("/users", controllers.SessionAuth(), controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/users/*any", controllers.SessionAuth(), controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))

	// Enrutar peticiones de autenticación (conservando el prefijo /auth en el destino)
	router.Any("/auth", controllers.ProxyToService("AUTH_SERVICE_URL", "http://localhost:8083", ""))
	router.Any("/auth/*any", controllers.ProxyToService("AUTH_SERVICE_URL", "http://localhost:8083", ""))

	// Enrutar peticiones de relaciones sociales (conservando el prefijo /friends en el destino)
	router.Any("/friends", controllers.SessionAuth(), controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", ""))
	router.Any("/friends/*any", controllers.SessionAuth(), controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", ""))

	// Enrutar peticiones de recomendaciones (conservando el prefijo /recommendations en el destino)
	router.Any("/recommendations", controllers.OptionalSessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))
	router.Any("/recommendations/*any", controllers.OptionalSessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))

	// Enrutar peticiones multimedia propagando identidad verificada cuando existe sesión Bearer
	router.Any("/media", controllers.OptionalSessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))
	router.Any("/media/*any", controllers.OptionalSessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))

	// Enrutar peticiones versionadas v1
	router.Any("/v1/users", controllers.SessionAuth(), controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/v1/users/*any", controllers.SessionAuth(), controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/v1/search/users", controllers.SessionAuth(), controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/v1/social", controllers.BlockInternalRoutes("/v1/social"), controllers.SessionAuth(), controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", "/v1/social"))
	router.Any("/v1/social/*any", controllers.BlockInternalRoutes("/v1/social"), controllers.SessionAuth(), controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", "/v1/social"))
	router.Any("/v1/media", controllers.OptionalSessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))
	router.Any("/v1/media/*any", controllers.OptionalSessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))
	router.Any("/v1/music", controllers.ProxyMusicToServices())
	router.Any("/v1/music/*any", controllers.ProxyMusicToServices())

	// Enrutar peticiones de gamificación propagando identidad verificada cuando existe sesión Bearer
	router.Any("/api/v1/gamification",
		controllers.OptionalSessionAuth(),
		controllers.ProxyToService(
			"GAMIFICATION_SERVICE_URL",
			"http://gamification-service:8089",
			"",
		),
	)

	router.Any("/api/v1/gamification/*any",
		controllers.OptionalSessionAuth(),
		controllers.ProxyToService(
			"GAMIFICATION_SERVICE_URL",
			"http://gamification-service:8089",
			"",
		),
	)
}
