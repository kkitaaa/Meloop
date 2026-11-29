package repositories

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

type PostgresLikeRepository struct {
	db *gorm.DB
}

func NewPostgresLikeRepository(db *gorm.DB) *PostgresLikeRepository {
	return &PostgresLikeRepository{
		db: db,
	}
}

func (r *PostgresLikeRepository) AddLike(like models.Like) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var existing models.Like
		err := tx.Where("id_publicacion = ? AND id_usuario = ?", like.PostID, like.UserID).First(&existing).Error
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
			Event   string `json:"event"`
			EventID string `json:"event_id"`
			UserID  string `json:"userId"`
			PostID  string `json:"postId"`
		}{"PostLiked", eventID, like.UserID, like.PostID})
		if err != nil {
			return err
		}
		return insertGormOutbox(tx, "post.liked", eventID, payload)
	})
}

func (r *PostgresLikeRepository) RemoveLike(postID, userID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where(
			"id_publicacion = ? AND id_usuario = ?",
			postID,
			userID,
		).Delete(&models.Like{})

		if result.Error != nil {
			return result.Error
		}

		if result.RowsAffected == 0 {
			return ErrLikeNotFound
		}

		eventID := uuid.NewString()

		payload, err := json.Marshal(struct {
			Event   string `json:"event"`
			EventID string `json:"event_id"`
			UserID  string `json:"userId"`
			PostID  string `json:"postId"`
		}{
			"PostUnliked",
			eventID,
			userID,
			postID,
		})
		if err != nil {
			return err
		}

		return insertGormOutbox(
			tx,
			"post.unliked",
			eventID,
			payload,
		)
	})
}

func (r *PostgresLikeRepository) HasLiked(postID, userID string) bool {
	var count int64
	r.db.Model(&models.Like{}).Where("id_publicacion = ? AND id_usuario = ?", postID, userID).Count(&count)
	return count > 0
}

func (r *PostgresLikeRepository) CountLikes(postID string) int {
	var count int64
	r.db.Model(&models.Like{}).Where("id_publicacion = ?", postID).Count(&count)
	return int(count)
}
