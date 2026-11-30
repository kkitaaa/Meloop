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
	postsGroup.POST("/:id/save", ctrl.SavePost)
	postsGroup.DELETE("/:id/save", ctrl.UnsavePost)
	postsGroup.POST("/:id/share", ctrl.SharePost)

	usersGroup := protected.Group("/api/v1/users")
	usersGroup.GET("/me/saved", ctrl.GetSavedPosts)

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
