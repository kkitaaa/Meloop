package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
)

func SetupRoutes(router *gin.Engine, controller *controllers.FriendshipController, validator controllers.SessionValidator, suggestionV1Controller ...*controllers.SuggestionV1Controller) {
	protected := router.Group("/friends")
	protected.Use(controllers.AuthRequired(validator))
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
		protected.DELETE("/blocks/:id", controller.UnblockUser)
		protected.GET("/validate-interaction", controller.ValidateInteraction)
		protected.POST("/validate-interaction", controller.ValidateInteraction)
		protected.POST("/blocks/exclude", controller.ExcludeBlocked)

		// RF-14: Sugerencias de amistad
		protected.GET("/suggestions", controller.GetFriendSuggestions)
		protected.GET("/recommendations", controller.GetFriendSuggestions)
	}

	versionedSocial := router.Group("/v1/social/users")
	versionedSocial.Use(controllers.AuthRequired(validator))
	versionedSocial.GET("/:id/mutual-friends", controller.GetMutualFriends)

	// Contrato versionado de sugerencias. Se registra de forma separada para no
	// alterar las rutas legacy (/friends/suggestions, /friends/recommendations y /suggestions).
	if len(suggestionV1Controller) > 0 && suggestionV1Controller[0] != nil {
		versionedSuggestions := router.Group("/v1/social")
		versionedSuggestions.Use(controllers.AuthRequired(validator))
		versionedSuggestions.GET("/suggestions", suggestionV1Controller[0].GetSuggestions)
	}

	// Endpoint interno para comunicación entre microservicios (no requiere token de sesión de usuario final)
	internal := router.Group("/internal")
	{
		internal.POST("/blocks/exclude", controller.ExcludeBlockedInternal)
	}

	// Acceso directo a sugerencias de amistad
	suggestions := router.Group("/suggestions")
	suggestions.Use(controllers.AuthRequired(validator))
	{
		suggestions.GET("", controller.GetFriendSuggestions)
	}
}

func SetupInternalCountRoutes(router *gin.Engine, controller *controllers.FriendshipController, token string) {
	internal := router.Group("/internal")
	internal.Use(controllers.InternalServiceRequired(token))
	internal.GET("/users/:id/friends/count", controller.GetFriendsCount)
}

// SetupSuggestionRoutes configura las rutas REST de sugerencias de amistad (RF-14).
func SetupSuggestionRoutes(router *gin.Engine, controller *controllers.SuggestionController, validator controllers.SessionValidator) {
	friends := router.Group("/friends")
	friends.Use(controllers.AuthRequired(validator))
	{
		friends.GET("/suggestions", controller.GetFriendSuggestions)
		friends.GET("/recommendations", controller.GetFriendSuggestions)
	}

	suggestions := router.Group("/suggestions")
	suggestions.Use(controllers.AuthRequired(validator))
	{
		suggestions.GET("", controller.GetFriendSuggestions)
	}
}
