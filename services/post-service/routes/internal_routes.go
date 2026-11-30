package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
)

func SetupInternalContentRoutes(router *gin.Engine, controller *controllers.ModerationContentController, serviceToken string) {
	internal := router.Group("/internal")
	internal.Use(controllers.InternalServiceRequired(serviceToken))
	internal.GET("/v1/content/:type/:id", controller.GetContent)
}
