package controllers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/social-service/services"
)

const (
	DefaultSuggestionV1Limit = services.DefaultSuggestionV1Limit
	MaxSuggestionV1Limit     = services.MaxSuggestionV1Limit
)

// SuggestionV1Controller expone únicamente el contrato versionado, sin envolver
// la respuesta en SuccessResponse ni modificar los handlers legacy.
type SuggestionV1Controller struct {
	service services.SuggestionV1Service
}

func NewSuggestionV1Controller(service services.SuggestionV1Service) *SuggestionV1Controller {
	return &SuggestionV1Controller{service: service}
}

func (ctrl *SuggestionV1Controller) GetSuggestions(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}

	rawLimit, limitProvided := c.GetQuery("limit")
	limit, ok := parseSuggestionV1Limit(rawLimit, limitProvided)
	if !ok {
		httpresponse.BadRequestGin(c, "El parámetro limit debe ser un entero entre 1 y 50")
		return
	}

	result, err := ctrl.service.GetSuggestions(c.Request.Context(), userID, limit)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func parseSuggestionV1Limit(raw string, provided bool) (int, bool) {
	if !provided {
		return DefaultSuggestionV1Limit, true
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > MaxSuggestionV1Limit {
		return 0, false
	}
	return limit, true
}

func (ctrl *SuggestionV1Controller) handleError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, services.ErrInvalidUser) {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}
	httpresponse.InternalErrorGin(c)
}
