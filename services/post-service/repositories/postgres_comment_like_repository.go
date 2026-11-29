package repositories

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

var (
	ErrCommentLikeAlreadyExists = errors.New("el usuario ya dio like a este comentario")
	ErrCommentLikeNotFound      = errors.New("like no encontrado")
)

type CommentLikeRepository interface {
	AddLike(like models.CommentLike) error
	RemoveLike(commentID, userID string) error
	HasLiked(commentID, userID string) bool
	CountLikes(commentID string) int
}

type PostgresCommentLikeRepository struct {
	db *gorm.DB
}

func NewPostgresCommentLikeRepository(db *gorm.DB) *PostgresCommentLikeRepository {
	return &PostgresCommentLikeRepository{db: db}
}

func (r *PostgresCommentLikeRepository) AddLike(like models.CommentLike) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var existing models.CommentLike
		err := tx.Where("id_comentario = ? AND id_usuario = ?", like.CommentID, like.UserID).First(&existing).Error
		if err == nil {
			return ErrLikeAlreadyExists
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&like).Error; err != nil {
			return err
		}
		eventID := uuid.NewString()
		payload, err := json.Marshal(struct {
			Event     string `json:"event"`
			EventID   string `json:"event_id"`
			UserID    string `json:"userId"`
			CommentID string `json:"commentId"`
		}{"CommentLiked", eventID, like.UserID, like.CommentID})
		if err != nil {
			return err
		}
		return insertGormOutbox(tx, "comment.liked", eventID, payload)
	})
}

func (r *PostgresCommentLikeRepository) RemoveLike(commentID, userID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where(
			"id_comentario = ? AND id_usuario = ?",
			commentID,
			userID,
		).Delete(&models.CommentLike{})

		if result.Error != nil {
			return result.Error
		}

		if result.RowsAffected == 0 {
			return ErrLikeNotFound
		}

		eventID := uuid.NewString()

		payload, err := json.Marshal(struct {
			Event     string `json:"event"`
			EventID   string `json:"event_id"`
			UserID    string `json:"userId"`
			CommentID string `json:"commentId"`
		}{
			"CommentUnliked",
			eventID,
			userID,
			commentID,
		})

		if err != nil {
			return err
		}

		return insertGormOutbox(tx, "comment.unliked", eventID, payload)
	})
}

func (r *PostgresCommentLikeRepository) HasLiked(commentID, userID string) bool {
	var count int64
	r.db.Model(&models.CommentLike{}).Where("id_comentario = ? AND id_usuario = ?", commentID, userID).Count(&count)
	return count > 0
}

func (r *PostgresCommentLikeRepository) CountLikes(commentID string) int {
	var count int64
	r.db.Model(&models.CommentLike{}).Where("id_comentario = ?", commentID).Count(&count)
	return int(count)
}
