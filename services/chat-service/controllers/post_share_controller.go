package controllers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/meloop/chat-service/repositories"
	"github.com/meloop/services/common/httpresponse"
)

type PostShareRepository interface {
	PostExists(context.Context, string) (bool, error)
	CreatePostShare(context.Context, string, string, string) (string, error)
}

type PostShareController struct {
	repository PostShareRepository
}

func NewPostShareController(repository PostShareRepository) *PostShareController {
	return &PostShareController{repository: repository}
}

func (controller *PostShareController) Create(c *gin.Context) {
	var request struct {
		SenderID    string `json:"sender_id" binding:"required"`
		RecipientID string `json:"recipient_id" binding:"required"`
		PostID      string `json:"post_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		httpresponse.BadRequestGin(c, "sender_id, recipient_id y post_id son obligatorios")
		return
	}
	request.SenderID = strings.TrimSpace(request.SenderID)
	request.RecipientID = strings.TrimSpace(request.RecipientID)
	request.PostID = strings.TrimSpace(request.PostID)
	parsedSenderID, senderErr := uuid.Parse(request.SenderID)
	parsedRecipientID, recipientErr := uuid.Parse(request.RecipientID)
	parsedPostID, postErr := uuid.Parse(request.PostID)
	if senderErr != nil || recipientErr != nil || postErr != nil {
		httpresponse.BadRequestGin(c, "Los identificadores deben ser UUID válidos")
		return
	}
	request.SenderID = parsedSenderID.String()
	request.RecipientID = parsedRecipientID.String()
	request.PostID = parsedPostID.String()
	if request.SenderID == request.RecipientID {
		httpresponse.BadRequestGin(c, "Los datos del mensaje compartido no son válidos")
		return
	}

	exists, err := controller.repository.PostExists(c.Request.Context(), request.PostID)
	if err != nil {
		log.Printf("chat post-share validation failed: %v", err)
		httpresponse.InternalErrorGin(c)
		return
	}
	if !exists {
		httpresponse.NotFoundGin(c, "Publicación no encontrada")
		return
	}

	messageID, err := controller.repository.CreatePostShare(
		c.Request.Context(),
		request.SenderID,
		request.RecipientID,
		request.PostID,
	)
	if err != nil {
		if errors.Is(err, repositories.ErrPostNotFound) {
			httpresponse.NotFoundGin(c, "Publicación no encontrada")
			return
		}
		log.Printf("chat post-share persistence failed: %v", err)
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusCreated, gin.H{"message_id": messageID})
}
