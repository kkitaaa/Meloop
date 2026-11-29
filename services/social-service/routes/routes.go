package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
)

func SetupRoutes(router *gin.Engine, controller *controllers.FriendshipController) {
	SetupRoutesWithAuth(router, controller, controllers.AuthRequired())
}

func SetupRoutesWithAuth(
	router *gin.Engine,
	controller *controllers.FriendshipController,
	authMiddleware gin.HandlerFunc,
) {
	if authMiddleware == nil {
		authMiddleware = controllers.AuthRequired()
	}
	protected := router.Group("/friends")
	protected.Use(authMiddleware)
	{
		// RF-10 / RF-11: Solicitudes de amistad
		protected.POST("/requests", controller.Send)
		protected.GET("/requests/received", controller.Received)
		protected.GET("/requests/sent", controller.Sent)
		protected.POST("/requests/:id/accept", controller.Accept)
		protected.POST("/requests/:id/reject", controller.Reject)
		protected.POST("/requests/:id/cancel", controller.Cancel)

		// RF-12: Gestión de amigos
		protected.GET("", controller.ListFriends)
		protected.DELETE("/:id", controller.RemoveFriend)
		protected.GET("/:id/profile", controller.GetFriendProfile)
		protected.GET("/profile/:id", controller.GetFriendProfile)

		// RF-13: Bloqueo de usuarios y validación de interacciones
		protected.POST("/blocks", controller.BlockUser)
		protected.POST("/block", controller.BlockUser)
		protected.GET("/validate-interaction", controller.ValidateInteraction)
		protected.POST("/validate-interaction", controller.ValidateInteraction)
		protected.POST("/blocks/exclude", controller.ExcludeBlocked)

		// RF-14: Sugerencias de amistad
		protected.GET("/suggestions", controller.GetFriendSuggestions)
		protected.GET("/recommendations", controller.GetFriendSuggestions)
	}

	// Endpoint interno para comunicación entre microservicios (no requiere sesión JWT de usuario final)
	internal := router.Group("/internal")
	{
		internal.POST("/blocks/exclude", controller.ExcludeBlocked)
	}

	// Acceso directo a sugerencias de amistad
	suggestions := router.Group("/suggestions")
	suggestions.Use(authMiddleware)
	{
		suggestions.GET("", controller.GetFriendSuggestions)
	}
}

func SetupMutualFriendsRoutes(router *gin.Engine, controller *controllers.MutualFriendsController) {
	SetupMutualFriendsRoutesWithAuth(router, controller, controllers.AuthRequired())
}

func SetupMutualFriendsRoutesWithAuth(
	router *gin.Engine,
	controller *controllers.MutualFriendsController,
	authMiddleware gin.HandlerFunc,
) {
	if authMiddleware == nil {
		authMiddleware = controllers.AuthRequired()
	}
	users := router.Group("/users")
	users.Use(authMiddleware)
	users.GET("/:id/mutual-friends", controller.List)
}

// SetupSuggestionRoutes configura las rutas REST de sugerencias de amistad (RF-14).
func SetupSuggestionRoutes(router *gin.Engine, controller *controllers.SuggestionController) {
	SetupSuggestionRoutesWithAuth(router, controller, controllers.AuthRequired())
}

func SetupSuggestionRoutesWithAuth(
	router *gin.Engine,
	controller *controllers.SuggestionController,
	authMiddleware gin.HandlerFunc,
) {
	if authMiddleware == nil {
		authMiddleware = controllers.AuthRequired()
	}
	friends := router.Group("/friends")
	friends.Use(authMiddleware)
	{
		friends.GET("/suggestions", controller.GetFriendSuggestions)
		friends.GET("/recommendations", controller.GetFriendSuggestions)
	}

	suggestions := router.Group("/suggestions")
	suggestions.Use(authMiddleware)
	{
		suggestions.GET("", controller.GetFriendSuggestions)
	}
}
