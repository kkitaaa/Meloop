package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/httpresponse"
)

type CommentController struct {
	service    *services.CommentService
	postAccess interface {
		EnsureCanInteract(context.Context, string, string) error
		EnsureCanInteractWithUser(context.Context, string, string) error
	}
	blockedUsers      services.BlockedUsersProvider
	notifyOutbox      func()
	restrictionClient *services.PostingRestrictionChecker
}

func NewCommentController(
	service *services.CommentService,
	postAccess interface {
		EnsureCanInteract(context.Context, string, string) error
		EnsureCanInteractWithUser(context.Context, string, string) error
	},
	blockedUsers services.BlockedUsersProvider,
	restrictionClient ...*services.PostingRestrictionChecker,
) *CommentController {
	var checker *services.PostingRestrictionChecker
	if len(restrictionClient) > 0 {
		checker = restrictionClient[0]
	}
	return &CommentController{
		service:           service,
		postAccess:        postAccess,
		blockedUsers:      blockedUsers,
		restrictionClient: checker,
	}
}

func (controller *CommentController) SetOutboxNotifier(notify func()) {
	controller.notifyOutbox = notify
}

func buildCommentCreatedOutbox(created models.Comment, authorID, targetAuthorID, targetType, targetID string) (models.OutboxEvent, error) {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	eventID := uuid.New().String()

	event := messaging.NormalizeCommentCreatedEvent(messaging.CommentCreatedEvent{
		EventID:         eventID,
		Event:           "comment.created",
		ActionType:      "COMMENT",
		CommentID:       created.ID,
		ActorID:         authorID,
		UserID:          authorID,
		CommentAuthorID: authorID,
		TargetOwnerID:   targetAuthorID,
		TargetAuthorID:  targetAuthorID,
		TargetType:      targetType,
		TargetID:        targetID,
		Timestamp:       nowStr,
		CreatedAt:       nowStr,
	})

	payload, err := json.Marshal(event)
	if err != nil {
		return models.OutboxEvent{}, err
	}

	return models.OutboxEvent{
		EventID:       eventID,
		Producer:      "post-service",
		ID:            eventID,
		AggregateType: "comment",
		AggregateID:   created.ID,
		EventType:     "comment.created",
		RoutingKey:    "comment.created",
		Payload:       payload,
		Status:        models.OutboxStatusPending,
		Attempts:      0,
		NextRetryAt:   now,
		NextAttemptAt: now,
	}, nil
}

// CreateComment persiste el comentario y su evento outbox en una transacción atómica
func (controller *CommentController) CreateComment(c *gin.Context) {
	if !controller.ready(c) {
		return
	}
	postID := c.Param("id")
	authorID := strings.TrimSpace(c.GetString("userID"))

	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}
	if !enforcePostingAllowed(c, controller.restrictionClient, authorID) {
		return
	}
	if err := controller.postAccess.EnsureCanInteract(c.Request.Context(), authorID, postID); err != nil {
		writeCommentAccessError(c, err)
		return
	}

	var request models.CreateCommentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	request.AuthorID = authorID

	targetAuthorID, err := controller.service.GetPostAuthorID(postID)
	if err != nil {
		if errors.Is(err, repositories.ErrParentPostNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error verificando publicación destino"})
		return
	}

	created, err := controller.service.CreateCommentWithOutbox(postID, request, func(saved models.Comment) (models.OutboxEvent, error) {
		return buildCommentCreatedOutbox(saved, authorID, targetAuthorID, "post", postID)
	})
	if err != nil {
		if errors.Is(err, services.ErrEmptyCommentContent) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if controller.notifyOutbox != nil {
		controller.notifyOutbox()
	}

	c.JSON(http.StatusCreated, created)
}

// CreateReply persiste la respuesta y su evento outbox en una transacción atómica
func (controller *CommentController) CreateReply(c *gin.Context) {
	if !controller.ready(c) {
		return
	}
	postID := c.Param("id")
	commentID := c.Param("commentId")
	authorID := strings.TrimSpace(c.GetString("userID"))

	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}
	if !enforcePostingAllowed(c, controller.restrictionClient, authorID) {
		return
	}
	if err := controller.postAccess.EnsureCanInteract(c.Request.Context(), authorID, postID); err != nil {
		writeCommentAccessError(c, err)
		return
	}
	targetAuthorID, err := controller.service.GetCommentAuthorID(postID, commentID)
	if err != nil {
		if errors.Is(err, repositories.ErrParentCommentWrongPost) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		} else if errors.Is(err, repositories.ErrParentCommentNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		} else {
			httpresponse.InternalErrorGin(c)
		}
		return
	}
	if err := controller.postAccess.EnsureCanInteractWithUser(c.Request.Context(), authorID, targetAuthorID); err != nil {
		writeCommentAccessError(c, err)
		return
	}

	var request models.CreateCommentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	request.AuthorID = authorID

	created, err := controller.service.CreateReplyWithOutbox(commentID, postID, request, func(saved models.Comment) (models.OutboxEvent, error) {
		return buildCommentCreatedOutbox(saved, authorID, targetAuthorID, "comment", commentID)
	})
	if err != nil {
		if errors.Is(err, repositories.ErrParentCommentWrongPost) || errors.Is(err, repositories.ErrMaxCommentDepthExceeded) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, services.ErrEmptyCommentContent) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if controller.notifyOutbox != nil {
		controller.notifyOutbox()
	}

	c.JSON(http.StatusCreated, created)
}

// DeleteComment elimina un comentario propio
func (controller *CommentController) DeleteComment(c *gin.Context) {
	postID := c.Param("id")
	commentID := c.Param("commentId")
	authorID := strings.TrimSpace(c.GetString("userID"))
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	if err := controller.service.DeleteComment(postID, commentID, authorID); err != nil {
		if errors.Is(err, repositories.ErrCommentNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error al eliminar comentario"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "comentario eliminado correctamente"})
}

func (controller *CommentController) GetComments(c *gin.Context) {
	if !controller.ready(c) {
		return
	}
	postID := c.Param("id")
	requestingUserID := c.GetString("userID")
	if err := controller.postAccess.EnsureCanInteract(c.Request.Context(), requestingUserID, postID); err != nil {
		writeCommentAccessError(c, err)
		return
	}

	limit := 10
	cursorStr := c.Query("cursor")
	var cursor time.Time
	if cursorStr != "" {
		parsedCursor, err := time.Parse(time.RFC3339, cursorStr)
		if err == nil {
			cursor = parsedCursor
		}
	}

	// 2. Consultar solo autores que aparecen en los comentarios de esta publicación.
	candidateAuthorIDs, err := controller.service.ListCommentAuthorIDs(postID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudieron cargar los autores de comentarios"})
		return
	}
	excludedUserIDs, err := controller.blockedUsers.BlockedWith(c.Request.Context(), requestingUserID, candidateAuthorIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudieron cargar los bloqueos"})
		return
	}

	comments, err := controller.service.GetThreadedComments(postID, cursor, limit, excludedUserIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error fetching comments"})
		return
	}

	// 4. Mapear a DTO (JSON listo para pintar en Frontend)
	responseComments := make([]models.CommentResponse, 0, len(comments))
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

func writeCommentAccessError(c *gin.Context, err error) {
	if errors.Is(err, services.ErrBlocked) {
		writeBlockedError(c)
		return
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, repositories.ErrPostNotFound) || errors.Is(err, repositories.ErrCommentNotFound) {
		httpresponse.NotFoundGin(c, "publicación o comentario no encontrado")
		return
	}
	httpresponse.InternalErrorGin(c)
}

func (controller *CommentController) ready(c *gin.Context) bool {
	if controller.service == nil || controller.postAccess == nil || controller.blockedUsers == nil {
		httpresponse.InternalErrorGin(c)
		return false
	}
	return true
}
