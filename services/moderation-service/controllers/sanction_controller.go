package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/services"
	"github.com/meloop/services/common/httpresponse"
)

type SanctionController struct {
	service  *services.SanctionService
	usersURL string
	client   *http.Client
}

func NewSanctionController(service *services.SanctionService, usersURL string) *SanctionController {
	return &SanctionController{service: service, usersURL: strings.TrimRight(usersURL, "/"), client: &http.Client{Timeout: 5 * time.Second}}
}
func (ctrl *SanctionController) History(c *gin.Context) {
	items, err := ctrl.service.History(c.Request.Context(), c.Param("id"))
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, items)
}
func (ctrl *SanctionController) Suggested(c *gin.Context) {
	level, err := ctrl.service.Suggested(c.Request.Context(), c.Param("id"))
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"level": level})
}
func (ctrl *SanctionController) Apply(c *gin.Context) {
	var req struct {
		Level    string  `json:"level"`
		Reason   string  `json:"reason"`
		ReportID *string `json:"report_id"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		httpresponse.BadRequestGin(c, "El cuerpo de la solicitud debe ser JSON válido")
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		httpresponse.BadRequestGin(c, "El motivo es obligatorio")
		return
	}
	previous, err := ctrl.service.History(c.Request.Context(), c.Param("id"))
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}
	if len(previous) > 0 && sanctionSeverity(req.Level) < sanctionSeverity(previous[0].Level) {
		httpresponse.ErrorGin(c, http.StatusConflict, "SANCTION_TOO_LOW", "La sanción no puede ser inferior a la sanción previa")
		return
	}
	if req.Level == "suspension" {
		body, _ := json.Marshal(map[string]string{"reason": req.Reason})
		request, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPatch, ctrl.usersURL+"/users/admin/users/"+c.Param("id")+"/suspend", strings.NewReader(string(body)))
		if err != nil {
			httpresponse.InternalErrorGin(c)
			return
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", c.GetHeader("Authorization"))
		response, err := ctrl.client.Do(request)
		if err != nil {
			httpresponse.ErrorGin(c, http.StatusBadGateway, "USER_SERVICE_UNAVAILABLE", "No se pudo suspender la cuenta")
			return
		}
		response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
			return
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			httpresponse.ErrorGin(c, http.StatusBadGateway, "USER_SERVICE_ERROR", "No se pudo suspender la cuenta")
			return
		}
	}
	result, err := ctrl.service.Apply(c.Request.Context(), c.Param("id"), c.GetString(ContextUserIDKey), req.Level, req.Reason, req.ReportID)
	switch {
	case errors.Is(err, repositories.ErrSanctionTooLow):
		httpresponse.ErrorGin(c, http.StatusConflict, "SANCTION_TOO_LOW", "La sanción no puede ser inferior a la sanción previa")
	case errors.Is(err, repositories.ErrInvalidSanction):
		httpresponse.BadRequestGin(c, "Nivel de sanción inválido")
	case errors.Is(err, repositories.ErrSanctionUserNotFound):
		httpresponse.NotFoundGin(c, "Usuario no encontrado")
	case err != nil:
		ctrlErr(c, err)
	default:
		httpresponse.SuccessGin(c, http.StatusCreated, result)
	}
}
func ctrlErr(c *gin.Context, _ error) { httpresponse.InternalErrorGin(c) }
func sanctionSeverity(level string) int {
	switch level {
	case "warning":
		return 1
	case "temp_restriction":
		return 2
	case "suspension":
		return 3
	default:
		return 0
	}
}
