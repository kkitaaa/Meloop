package controllers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/services"
)

type FeedController struct {
	service *services.FeedService
}

func NewFeedController(service *services.FeedService) *FeedController {
	return &FeedController{service: service}
}

func (c *FeedController) GetMainFeed(ctx *gin.Context) {
	userID := ctx.GetHeader("X-User-ID")
	if userID == "" {
		if rawID, exists := ctx.Get("userID"); exists {
			if strID, ok := rawID.(string); ok {
				userID = strID
			}
		}
	}
	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "X-User-ID header es requerido para identificar al usuario"})
		return
	}

	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "10"))
	mode := strings.ToLower(strings.TrimSpace(ctx.DefaultQuery("mode", models.FeedModePersonalized)))
	if mode == "" {
		mode = models.FeedModePersonalized
	}

	feed, err := c.service.GetFeedWithMode(ctx.Request.Context(), userID, page, limit, mode)
	if err != nil {
		if errors.Is(err, services.ErrInvalidFeedMode) {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"error":   "no se pudo cargar el feed",
			"detalle": err.Error(),
		})
		return
	}

	if feed == nil {
		feed = []models.FeedPost{}
	}

	ctx.JSON(http.StatusOK, gin.H{
		"mode":  mode,
		"page":  page,
		"limit": limit,
		"data":  feed,
	})
}
