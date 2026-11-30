package controllers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/logging"
)

type LikeController struct {
	service *services.LikeService
}

func NewLikeController(service *services.LikeService) *LikeController {
	return &LikeController{
		service: service,
	}
}

func (c *LikeController) AddLike(ctx *gin.Context) {
	postID := ctx.Param("postId")
	if postID == "" {
		postID = ctx.Param("id")
	}
	userID := ctx.GetString("userID")
	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}
	if postID == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "publicación requerida"})
		return
	}

	like, count, err := c.service.AddLike(postID, userID)
	if err != nil {
		if errors.Is(err, repositories.ErrLikeAlreadyExists) {
			ctx.JSON(http.StatusOK, gin.H{
				"already_liked": true,
				"like_count":    c.service.CountLikes(postID),
			})
			return
		}

		logging.New("post-service").Error(
			"like_creation_failed",
			"post_id", postID,
			"user_id", userID,
			"error", err,
		)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo registrar el like"})
		return
	}

	ctx.JSON(http.StatusCreated, gin.H{
		"like":          like,
		"like_count":    count,
		"already_liked": false,
	})
}

func (c *LikeController) RemoveLike(ctx *gin.Context) {
	postID := ctx.Param("postId")
	if postID == "" {
		postID = ctx.Param("id")
	}
	userID := ctx.GetString("userID")
	paramUserID := ctx.Param("userId")
	if userID == "" {
		userID = paramUserID
	} else if paramUserID != "" && paramUserID != userID {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "no tienes permisos para retirar este like"})
		return
	}

	if userID == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}
	if postID == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "publicación requerida"})
		return
	}

	count, err := c.service.RemoveLike(postID, userID)
	if err != nil {
		if errors.Is(err, repositories.ErrLikeNotFound) {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "like no encontrado"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo eliminar el like"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"message":    "like eliminado",
		"like_count": count,
	})
}
