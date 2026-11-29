package routes

import (
	"database/sql"
	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
)

func SetupInternalContentRoutes(router *gin.Engine, controller *controllers.ModerationContentController, serviceToken string, dbs ...*sql.DB) {
	internal := router.Group("/internal")
	internal.Use(controllers.InternalServiceRequired(serviceToken))
	internal.GET("/v1/content/:type/:id", controller.GetContent)
	if len(dbs) > 0 && dbs[0] != nil {
		actions := controllers.NewModerationActionController(dbs[0])
		internal.PATCH("/v1/posts/:id/visibility", actions.SetPostVisibility)
		internal.DELETE("/v1/comments/:id", actions.DeleteComment)
	}
}
