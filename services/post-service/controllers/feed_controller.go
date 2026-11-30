package controllers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type FeedController struct {
	service        *services.FeedService
	requestTimeout time.Duration
}

func NewFeedController(service *services.FeedService, requestTimeout time.Duration) *FeedController {
	if requestTimeout <= 0 {
		requestTimeout = 480 * time.Millisecond
	}
	return &FeedController{service: service, requestTimeout: requestTimeout}
}

func (c *FeedController) GetMainFeed(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(ctx.Request.Context(), c.requestTimeout)
	defer cancel()

	userID := strings.TrimSpace(ctx.GetString("userID"))
	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": services.ErrInvalidFeedIdentity.Error()})
		return
	}

	limit := 20
	if rawLimit, exists := ctx.GetQuery("limit"); exists {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 50 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": services.ErrInvalidFeedLimit.Error()})
			return
		}
		limit = parsed
	}
	cursor := ctx.Query("cursor")
	if len(cursor) > 1024 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": services.ErrInvalidFeedCursor.Error()})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(ctx.DefaultQuery("mode", "personalized")))

	page, err := c.service.GetFeedWithMode(requestCtx, userID, limit, cursor, mode)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrInvalidFeedLimit), errors.Is(err, services.ErrInvalidFeedCursor), errors.Is(err, services.ErrInvalidFeedMode):
			ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, services.ErrFeedSnapshotExpired):
			ctx.JSON(http.StatusGone, gin.H{"error": err.Error()})
		case errors.Is(err, services.ErrFeedSnapshotUnavailable):
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		default:
			slog.Error("feed_request_failed", "user_id", userID, "error", err)
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo cargar el feed"})
		}
		return
	}

	if page.Posts == nil {
		page.Posts = []repositories.Post{}
	}
	ctx.JSON(http.StatusOK, gin.H{
		"mode":        mode,
		"limit":       limit,
		"data":        page.Posts,
		"next_cursor": page.NextCursor,
	})
}
