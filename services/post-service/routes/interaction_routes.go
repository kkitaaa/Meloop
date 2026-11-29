package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
)

func SetupInteractionRoutes(router *gin.Engine, ctrl *controllers.InteractionController, authMiddleware gin.HandlerFunc) {
	protected := router.Group("")
	protected.Use(authMiddleware)
	setupInteractionRoutes(protected, ctrl)
}

func setupInteractionRoutes(protected *gin.RouterGroup, ctrl *controllers.InteractionController) {
	postsGroup := protected.Group("/api/v1/posts")
	{
		postsGroup.POST("/:id/save", ctrl.SavePost)     // Guardar (RF-23)[cite: 8]
		postsGroup.DELETE("/:id/save", ctrl.UnsavePost) // Quitar de guardados (RF-23)[cite: 8]
		postsGroup.POST("/:id/share", ctrl.SharePost)   // Compartir contenido (RF-24)[cite: 8]
	}

	// Grupo de rutas para el perfil del usuario
	usersGroup := protected.Group("/api/v1/users")
	{
		usersGroup.GET("/me/saved", ctrl.GetSavedPosts) // Consultar lista de guardados (RF-23)[cite: 8]
	}

	savedGroup := protected.Group("/v1/me")
	{
		savedGroup.GET("/saved", ctrl.GetSavedPosts)
		savedGroup.POST("/saved", ctrl.SavePost)
		savedGroup.DELETE("/saved/:id", ctrl.UnsavePost)
	}

	versionedPosts := protected.Group("/v1/posts")
	versionedPosts.POST("/:id/save", ctrl.SavePost)
	versionedPosts.DELETE("/:id/save", ctrl.UnsavePost)
	versionedPosts.POST("/:id/share", ctrl.SharePost)
}
