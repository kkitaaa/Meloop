package controllers

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/httpresponse"
)

type ModerationContentController struct {
	service *services.ModerationContentService
}

func NewModerationContentController(service *services.ModerationContentService) *ModerationContentController {
	return &ModerationContentController{service: service}
}

func (ctrl *ModerationContentController) GetContent(c *gin.Context) {
	contentType := c.Param("type")
	if contentType != "post" && contentType != "comment" {
		httpresponse.BadRequestGin(c, "Tipo de contenido inválido")
		return
	}
	contentID := strings.TrimSpace(c.Param("id"))
	viewerID := strings.TrimSpace(c.Query("viewer_id"))
	if contentID == "" || viewerID == "" {
		httpresponse.BadRequestGin(c, "Se requieren el ID del contenido y viewer_id")
		return
	}
	if ctrl.service == nil {
		httpresponse.InternalErrorGin(c)
		return
	}

	content, err := ctrl.service.GetContent(c.Request.Context(), contentType, contentID, viewerID)
	if errors.Is(err, sql.ErrNoRows) {
		httpresponse.NotFoundGin(c, "Contenido no encontrado")
		return
	}
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}
	c.JSON(http.StatusOK, content)
}
