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
	router.Any("/recommendations", controllers.SessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))
	router.Any("/recommendations/*any", controllers.SessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))

	// Enrutar peticiones multimedia (conservando el prefijo /media en el destino)
	router.Any("/media", controllers.SessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))
	router.Any("/media/*any", controllers.SessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))

	// Enrutar notificaciones (conservando el prefijo /notifications en el destino)
	router.Any("/notifications", controllers.SessionAuth(), controllers.ProxyToService("NOTIFICATION_SERVICE_URL", "http://localhost:8088", ""))
	router.Any("/notifications/*any", controllers.SessionAuth(), controllers.ProxyToService("NOTIFICATION_SERVICE_URL", "http://localhost:8088", ""))

	// Enrutar peticiones versionadas v1
	router.Any("/v1/users", controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/v1/users/*any", controllers.ProxyToService("USER_SERVICE_URL", "http://localhost:8082", ""))
	router.Any("/v1/social/*any", controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", ""))
	router.Any("/v1/social", controllers.ProxyToService("SOCIAL_SERVICE_URL", "http://localhost:8086", "/v1/social"))
	router.Any("/v1/recommendations", controllers.SessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))
	router.Any("/v1/recommendations/*any", controllers.SessionAuth(), controllers.ProxyToService("RECOMMENDATION_SERVICE_URL", "http://localhost:8087", ""))

	router.Any("/v1/media", controllers.SessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))
	router.Any("/v1/media/*any", controllers.SessionAuth(), controllers.ProxyToService("MEDIA_SERVICE_URL", "http://localhost:8085", ""))

	// Enrutar peticiones de Post Service
	postServiceDefault := "http://localhost:8084"
	for _, prefix := range []string{
		"/api/v1/posts",
		"/v1/posts",
		"/v1/feed",
		"/v1/me",
		"/posts",
	} {
		router.Any(prefix,
			controllers.SessionAuth(),
			controllers.ProxyToService("POST_SERVICE_URL", postServiceDefault, ""),
		)
		router.Any(prefix+"/*any",
			controllers.SessionAuth(),
			controllers.ProxyToService("POST_SERVICE_URL", postServiceDefault, ""),
		)
	}

	// Enrutar peticiones de Music Service
	musicServiceDefault := "http://localhost:8091"
	for _, prefix := range []string{
		"/api/v1/music",
		"/v1/music",
		"/music",
	} {
		router.Any(prefix,
			controllers.SessionAuth(),
			controllers.ProxyToService("MUSIC_SERVICE_URL", musicServiceDefault, ""),
		)
		router.Any(prefix+"/*any",
			controllers.SessionAuth(),
			controllers.ProxyToService("MUSIC_SERVICE_URL", musicServiceDefault, ""),
		)
	}

	// Enrutar peticiones de gamificación. Solo el subárbol /admin exige sesión
	// y rol de administrador; el resto permanece tal como estaba.
	router.Any("/api/v1/gamification",
		controllers.RequireGamificationAdmin(),
		controllers.ProxyToService(
			"GAMIFICATION_SERVICE_URL",
			"http://gamification-service:8089",
			"",
		),
	)

	router.Any("/api/v1/gamification/*any",
		controllers.RequireGamificationAdmin(),
		controllers.ProxyToService(
			"GAMIFICATION_SERVICE_URL",
			"http://gamification-service:8089",
			"",
		),
	)
}
