package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/controllers"
	"github.com/meloop/services/common/httpresponse"
)

func SetupRoutes(router *gin.Engine, controller *controllers.ReportController, sanctions *controllers.SanctionController, validator controllers.SessionValidator) {
	router.GET("/health", func(c *gin.Context) {
		httpresponse.SuccessGin(c, http.StatusOK, gin.H{"status": "ok"})
	})

	reports := router.Group("/v1/moderation/reports")
	reports.Use(controllers.ModerationRequired(validator))
	{
		reports.GET("", controller.List)
		reports.GET("/:id", controller.Detail)
		reports.PATCH("/:id/status", controller.UpdateStatus)
	}
	users := router.Group("/v1/moderation/users/:id")
	users.Use(controllers.ModerationRequired(validator))
	{
		users.GET("/sanctions", sanctions.History)
		users.GET("/suggested-sanction", sanctions.Suggested)
		users.POST("/sanctions", sanctions.Apply)
	}
}
