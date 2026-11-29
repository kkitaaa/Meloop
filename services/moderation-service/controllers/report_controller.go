package controllers

import (
	"encoding/json"
	"errors"
	"io"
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

func (ctrl *ReportController) UpdateStatus(c *gin.Context) {
	var request struct {
		Status     string `json:"status"`
		Note       string `json:"note"`
		Resolution string `json:"resolution"`
	}
	decoder := json.NewDecoder(io.LimitReader(c.Request.Body, 1<<20))
	if err := decoder.Decode(&request); err != nil {
		httpresponse.BadRequestGin(c, "El cuerpo de la solicitud debe ser JSON válido")
		return
	}
	if strings.TrimSpace(request.Status) == "" {
		httpresponse.BadRequestGin(c, "El campo status es obligatorio")
		return
	}
	result, err := ctrl.service.UpdateStatus(c.Request.Context(), services.UpdateReportStatusInput{
		ReportID: c.Param("id"), UserID: c.GetString(ContextUserIDKey),
		Status: request.Status, Note: request.Note, Resolution: request.Resolution,
	})
	switch {
	case errors.Is(err, repositories.ErrReportNotFound):
		httpresponse.NotFoundGin(c, "No se encontró el reporte")
	case errors.Is(err, repositories.ErrConflictOfInterest):
		httpresponse.ErrorGin(c, http.StatusForbidden, "CONFLICT_OF_INTEREST", "No puedes moderar contenido propio")
	case errors.Is(err, repositories.ErrAlreadyAssigned):
		httpresponse.ErrorGin(c, http.StatusConflict, "ALREADY_ASSIGNED", "El reporte ya fue asignado a otro moderador")
	case errors.Is(err, repositories.ErrInvalidTransition):
		httpresponse.ErrorGin(c, http.StatusConflict, "INVALID_TRANSITION", "La transición de estado no está permitida")
	case errors.Is(err, repositories.ErrReportStatusConflict):
		httpresponse.ErrorGin(c, http.StatusConflict, "STATUS_CONFLICT", "El estado del reporte cambió; vuelve a cargarlo")
	case errors.Is(err, repositories.ErrNotAssignedModerator):
		httpresponse.ErrorGin(c, http.StatusForbidden, "NOT_ASSIGNED", "Solo el moderador asignado puede realizar esta transición")
	case errors.Is(err, repositories.ErrInvalidResolution):
		httpresponse.ErrorGin(c, http.StatusBadRequest, "INVALID_RESOLUTION", "La resolución debe ser accion_aplicada o descartado")
	case errors.Is(err, repositories.ErrResolutionRequired):
		httpresponse.ErrorGin(c, http.StatusBadRequest, "RESOLUTION_REQUIRED", "Resolver el reporte requiere una resolución y una nota")
	case err != nil:
		ctrl.logger.Error("moderation_report_status_update_failed", "error", err)
		httpresponse.InternalErrorGin(c)
	default:
		httpresponse.SuccessGin(c, http.StatusOK, result)
	}
}

func (ctrl *ReportController) ApplyAction(c *gin.Context) {
	var req struct {
		Action       string `json:"action"`
		Reason       string `json:"reason"`
		Note         string `json:"note"`
		DurationDays int    `json:"duration_days"`
		Resolve      bool   `json:"resolve"`
	}
	if err := json.NewDecoder(io.LimitReader(c.Request.Body, 1<<20)).Decode(&req); err != nil {
		httpresponse.BadRequestGin(c, "El cuerpo debe ser JSON válido")
		return
	}
	result, err := ctrl.service.ApplyAction(c.Request.Context(), services.ApplyActionInput{ReportID: c.Param("id"), ModeratorID: c.GetString(ContextUserIDKey), Action: req.Action, Reason: req.Reason, Note: req.Note, DurationDays: req.DurationDays, Resolve: req.Resolve})
	switch {
	case errors.Is(err, repositories.ErrSanctionTooLow):
		httpresponse.ErrorGin(c, 422, "SANCTION_TOO_LOW", "La sanción no puede ser inferior a la última")
	case errors.Is(err, repositories.ErrNotAssignedModerator):
		httpresponse.ErrorGin(c, 403, "NOT_ASSIGNED", "El reporte no está asignado al moderador")
	case errors.Is(err, repositories.ErrReportStatusConflict):
		httpresponse.ErrorGin(c, 409, "INVALID_REPORT_STATUS", "El reporte debe estar en_revision")
	case errors.Is(err, repositories.ErrInvalidModerationAction), errors.Is(err, services.ErrInvalidAction):
		httpresponse.BadRequestGin(c, "La acción no corresponde al objetivo o sus parámetros son inválidos")
	case errors.Is(err, services.ErrActionEffectFailed):
		httpresponse.ErrorGin(c, 502, "MODERATION_TARGET_FAILED", "El servicio destino no pudo aplicar la acción")
	case errors.Is(err, repositories.ErrConflictOfInterest):
		httpresponse.ErrorGin(c, 403, "CONFLICT_OF_INTEREST", "No puedes moderar tu propio contenido")
	case err != nil:
		ctrl.logger.Error("moderation_action_failed", "error", err)
		httpresponse.InternalErrorGin(c)
	default:
		httpresponse.SuccessGin(c, http.StatusCreated, result)
	}
}
