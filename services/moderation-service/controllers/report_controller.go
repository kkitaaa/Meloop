package controllers

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/services"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
)

const defaultLimit = 20

type ReportController struct {
	service *services.ReportService
	logger  *slog.Logger
}

func NewReportController(service *services.ReportService) *ReportController {
	return &ReportController{service: service, logger: logging.New("moderation-controller")}
}

func (ctrl *ReportController) List(c *gin.Context) {
	limit := defaultLimit
	if value := c.Query("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			httpresponse.BadRequestGin(c, "El parámetro limit debe estar entre 1 y 100")
			return
		}
		limit = parsed
	}
	sort := strings.TrimSpace(c.DefaultQuery("sort", "due_asc"))
	if sort != "due_asc" {
		httpresponse.BadRequestGin(c, "El parámetro sort solo admite due_asc")
		return
	}
	result, err := ctrl.service.List(c.Request.Context(), services.ListReportsInput{
		UserID: c.GetString(ContextUserIDKey), Role: c.GetString(ContextUserRoleKey),
		Status: c.Query("status"), TargetType: c.Query("target_type"), Reason: c.Query("reason"),
		Limit: limit, Cursor: c.Query("cursor"),
	})
	if errors.Is(err, services.ErrInvalidCursor) {
		httpresponse.BadRequestGin(c, "El cursor no es válido")
		return
	}
	if err != nil {
		ctrl.logger.Error("moderation_report_list_failed", "error", err)
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *ReportController) Detail(c *gin.Context) {
	report, err := ctrl.service.Detail(
		c.Request.Context(), c.Param("id"), c.GetString(ContextUserIDKey), c.GetString(ContextUserRoleKey),
	)
	if errors.Is(err, repositories.ErrReportNotFound) {
		httpresponse.NotFoundGin(c, "No se encontró el reporte")
		return
	}
	if err != nil {
		ctrl.logger.Error("moderation_report_detail_failed", "error", err)
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, report)
}
