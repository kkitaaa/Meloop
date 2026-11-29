package controllers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/services"
	"github.com/meloop/services/common/httpresponse"
)

type ReportSubmissionController struct {
	service *services.ReportCreationService
}

func NewReportSubmissionController(service *services.ReportCreationService) *ReportSubmissionController {
	return &ReportSubmissionController{service: service}
}

func (ctrl *ReportSubmissionController) Create(c *gin.Context) {
	var request struct {
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Reason     string `json:"reason"`
		Detail     string `json:"detail"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		httpresponse.BadRequestGin(c, "El cuerpo de la solicitud debe ser JSON válido")
		return
	}
	result, err := ctrl.service.Create(c.Request.Context(), c.GetString(ContextUserIDKey), request.TargetType, request.TargetID, request.Reason, request.Detail)
	switch {
	case errors.Is(err, services.ErrInvalidReport):
		httpresponse.BadRequestGin(c, "El objetivo, tipo y motivo del reporte son obligatorios y válidos")
	case errors.Is(err, repositories.ErrDuplicateReport):
		httpresponse.ErrorGin(c, http.StatusConflict, "DUPLICATE_REPORT", "Ya existe un reporte abierto para este contenido")
	case errors.Is(err, repositories.ErrReportTargetNotFound):
		httpresponse.NotFoundGin(c, "No se encontró el contenido reportado")
	case err != nil:
		httpresponse.InternalErrorGin(c)
	default:
		httpresponse.SuccessGin(c, http.StatusCreated, result)
	}
}
