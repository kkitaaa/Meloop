package controllers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/services"
)

type CommentController struct {
	service           *services.CommentService
	restrictionClient *services.PostingRestrictionChecker
}

func NewCommentController(service *services.CommentService, restrictionClient ...*services.PostingRestrictionChecker) *CommentController {
	var checker *services.PostingRestrictionChecker
	if len(restrictionClient) > 0 {
		checker = restrictionClient[0]
	}
	return &CommentController{
		service:           service,
		restrictionClient: checker,
	}
}

func resolveCommentActorID(c *gin.Context, bodyAuthorID string) string {
	if ctxUserID := c.GetString("userID"); ctxUserID != "" {
		return ctxUserID
	}
	return bodyAuthorID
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "author id is required"})
		return
	}

	actorID := resolveCommentActorID(c, request.AuthorID)
	if !enforcePostingAllowed(c, controller.restrictionClient, actorID) {
		return
	}

	created, err := controller.service.CreateComment(postID, request)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, created)
}

// CreateReply crea una respuesta asociada a un comentario.
func (controller *CommentController) CreateReply(c *gin.Context) {
	postID := c.Param("id")
	commentID := c.Param("commentId")

	var request models.CreateCommentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	if request.AuthorID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "author id is required"})
		return
	}

	actorID := resolveCommentActorID(c, request.AuthorID)
	if !enforcePostingAllowed(c, controller.restrictionClient, actorID) {
		return
	}

	created, err := controller.service.CreateReply(commentID, postID, request)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, created)
}

// GetComments maneja la obtención del listado paginado y anidado
func (controller *CommentController) GetComments(c *gin.Context) {
	postID := c.Param("id")
	requestingUserID := c.GetString("userID")

	limit := 10
	cursorStr := c.Query("cursor")
	var cursor time.Time
	if cursorStr != "" {
		parsedCursor, err := time.Parse(time.RFC3339, cursorStr)
		if err == nil {
			cursor = parsedCursor
		}
	}

	excludedUserIDs := getExcludedUsers(requestingUserID)

	comments, err := controller.service.GetThreadedComments(postID, cursor, limit, excludedUserIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error fetching comments"})
		return
	}

	var responseComments []models.CommentResponse
	var nextCursor string

	for _, c := range comments {
		var repliesDTO []models.CommentResponse
		for _, r := range c.Replies {
			repliesDTO = append(repliesDTO, mapToCommentResponse(r))
		}

		parentDTO := mapToCommentResponse(c)
		parentDTO.Replies = repliesDTO
		responseComments = append(responseComments, parentDTO)

		nextCursor = c.CreatedAt.Format(time.RFC3339)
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

func getExcludedUsers(userID string) []string {
	return []string{"user-bloqueado-1", "user-inactivo-2"}
}
