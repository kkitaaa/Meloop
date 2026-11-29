package controllers

import (
	"errors"
	"net/http"
	"strconv"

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
		userID = ctx.GetString("userID")
	}
	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "X-User-ID header es requerido para identificar al usuario"})
		return
	}

	mode := ctx.DefaultQuery("mode", "recent")
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "10"))

	feed, err := c.service.GetFeedWithMode(userID, mode, page, limit)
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
