package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/controllers"
	"github.com/meloop/services/common/httpresponse"
)

func SetupRoutes(router *gin.Engine, controller *controllers.ReportController, validator controllers.SessionValidator, submission *controllers.ReportSubmissionController, sanctions ...*controllers.SanctionController) {
	router.GET("/health", func(c *gin.Context) {
		httpresponse.SuccessGin(c, http.StatusOK, gin.H{"status": "ok"})
	})
	if submission != nil {
		router.POST("/v1/reports", controllers.AuthenticatedRequired(validator), submission.Create)
	}

	reports := router.Group("/v1/moderation/reports")
	reports.Use(controllers.ModerationRequired(validator))
	{
		reports.GET("", controller.List)
		reports.GET("/:id", controller.Detail)
		reports.PATCH("/:id/status", controller.UpdateStatus)
		reports.POST("/:id/actions", controller.ApplyAction)
	}
	if len(sanctions) > 0 && sanctions[0] != nil {
		users := router.Group("/v1/moderation/users/:id")
		users.Use(controllers.ModerationRequired(validator))
		{
			users.GET("/sanctions", sanctions[0].History)
			users.GET("/suggested-sanction", sanctions[0].Suggested)
			users.POST("/sanctions", sanctions[0].Apply)
		}
	}
}
