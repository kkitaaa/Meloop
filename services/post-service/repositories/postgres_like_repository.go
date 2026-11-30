package repositories

import (
	"encoding/json"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
		var existingCount int64
		if err := tx.Model(&models.Like{}).
			Where("id_publicacion = ? AND id_usuario = ? AND LOWER(tipo) = 'like'", like.PostID, like.UserID).
			Count(&existingCount).Error; err != nil {
			return err
		}
		if existingCount > 0 {
			return ErrLikeAlreadyExists
		}

		if like.ID == "" {
			like.ID = uuid.NewString()
		}
		if like.Type == "" {
			like.Type = "like"
		}

		result := tx.Clauses(clause.OnConflict{
			DoNothing: true,
		}).Create(&like)

		if result.Error != nil {
			return result.Error
		}

		if result.RowsAffected == 0 {
			return ErrLikeAlreadyExists
		}

		targetAuthorID, err := resolveLikeTargetAuthor(
			tx,
			"post",
			like.PostID,
		)
		if err != nil {
			return err
		}

		return insertLikeCreatedOutbox(
			tx,
			uuid.NewString(),
			like.UserID,
			"post",
			like.PostID,
			targetAuthorID,
		)
	})
}

func (r *PostgresLikeRepository) RemoveLike(postID, userID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where(
			"id_publicacion = ? AND id_usuario = ? AND LOWER(tipo) = 'like'",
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
	r.db.Model(&models.Like{}).
		Where("id_publicacion = ? AND id_usuario = ? AND LOWER(tipo) = 'like'", postID, userID).
		Count(&count)
	return count > 0
}

func (r *PostgresLikeRepository) CountLikes(postID string) int {
	var count int64
	r.db.Model(&models.Like{}).
		Where("id_publicacion = ? AND LOWER(tipo) = 'like'", postID).
		Count(&count)
	return int(count)
}
