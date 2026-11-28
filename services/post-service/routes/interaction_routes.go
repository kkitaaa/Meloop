package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
)

func SetupInteractionRoutes(router *gin.Engine, ctrl *controllers.InteractionController, authMiddleware gin.HandlerFunc) {
	// Rutas oficiales consumidas por Flutter.
	savedGroup := router.Group("/v1/me", authMiddleware)
	{
		savedGroup.GET("/saved", ctrl.GetSavedPosts)
		savedGroup.POST("/saved", ctrl.SavePost)
		savedGroup.DELETE("/saved/:id", ctrl.UnsavePost)
	}

	versionedPosts := router.Group("/v1/posts", authMiddleware)
	versionedPosts.POST("/:id/share", ctrl.SharePost)
}
