package controllers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type CommentController struct {
	service *services.CommentService
}

func NewCommentController(service *services.CommentService) *CommentController {
	return &CommentController{
		service: service,
	}
}

// CreateComment crea un comentario principal en una publicación.
func (controller *CommentController) CreateComment(c *gin.Context) {
	postID := c.Param("id")

	var request models.CreateCommentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	if request.AuthorID == "" {
		request.AuthorID = c.GetString("userID")
	}
	if request.AuthorID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "author id is required"})
		return
	}

	created, err := controller.service.CreateComment(postID, request)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, created)
}

// CreateReply crea una respuesta asociada a un comentario (FED-01).
func (controller *CommentController) CreateReply(c *gin.Context) {
	postID := c.Param("id")
	commentID := c.Param("commentId")

	var request models.CreateCommentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	if request.AuthorID == "" {
		request.AuthorID = c.GetString("userID")
	}
	if request.AuthorID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "author id is required"})
		return
	}

	created, err := controller.service.CreateReply(commentID, postID, request)
	if err != nil {
		if errors.Is(err, repositories.ErrParentCommentWrongPost) || errors.Is(err, repositories.ErrMaxCommentDepthExceeded) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, repositories.ErrParentCommentNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, created)
}

// GetComments maneja la obtención del listado paginado y anidado
func (controller *CommentController) GetComments(c *gin.Context) {
	postID := c.Param("id")

	limit := 10
	cursorStr := c.Query("cursor")
	var cursor time.Time
	if cursorStr != "" {
		parsedCursor, err := time.Parse(time.RFC3339, cursorStr)
		if err == nil {
			cursor = parsedCursor
		}
	}

	comments, err := controller.service.GetThreadedComments(postID, cursor, limit, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error fetching comments"})
		return
	}

	var responseComments []models.CommentResponse
	var nextCursor string

	for _, item := range comments {
		var repliesDTO []models.CommentResponse
		for _, r := range item.Replies {
			repliesDTO = append(repliesDTO, mapToCommentResponse(r))
		}

		parentDTO := mapToCommentResponse(item)
		parentDTO.Replies = repliesDTO
		responseComments = append(responseComments, parentDTO)

		nextCursor = item.CreatedAt.Format(time.RFC3339)
	}

	if len(comments) < limit {
		nextCursor = ""
	}

	c.JSON(http.StatusOK, models.PaginatedCommentsResponse{
		Comments:   responseComments,
		NextCursor: nextCursor,
	})
}

func mapToCommentResponse(c models.Comment) models.CommentResponse {
	return models.CommentResponse{
		ID:        c.ID,
		Content:   c.Content,
		CreatedAt: c.CreatedAt,
		Likes:     0,
		Author: models.AuthorInfo{
			ID:       c.AuthorID,
			Username: c.AuthorID,
			Avatar:   "https://avatar.placeholder.com/150",
		},
	}
}
