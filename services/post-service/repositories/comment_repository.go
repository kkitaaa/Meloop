package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"github.com/meloop/services/common/outbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const DefaultMaxCommentDepth = 2

var (
	ErrParentCommentNotFound   = errors.New("comentario padre no encontrado")
	ErrParentCommentWrongPost  = errors.New("el comentario padre pertenece a otra publicación")
	ErrMaxCommentDepthExceeded = errors.New("se alcanzó la profundidad máxima permitida para respuestas")
)

type CommentRepository interface {
	Create(comment models.Comment) (models.Comment, error)
	GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error)
}

type PostgresCommentRepository struct {
	db       *gorm.DB
	maxDepth int
}

func NewPostgresCommentRepository(db *gorm.DB) *PostgresCommentRepository {
	return &PostgresCommentRepository{
		db:       db,
		maxDepth: DefaultMaxCommentDepth,
	}
}

func (r *PostgresCommentRepository) SetMaxDepth(maxDepth int) {
	if maxDepth >= 0 {
		r.maxDepth = maxDepth
	}
}

func (r *PostgresCommentRepository) validateParentChain(tx *gorm.DB, postID string, parentCommentID string) error {
	currentID := parentCommentID
	depth := 1
	visited := make(map[string]struct{})

	for currentID != "" {
		if _, seen := visited[currentID]; seen {
			return ErrMaxCommentDepthExceeded
		}
		visited[currentID] = struct{}{}

		var parent struct {
			ID              string  `gorm:"column:id_comentario"`
			PostID          string  `gorm:"column:id_publicacion"`
			ParentCommentID *string `gorm:"column:id_comentario_padre"`
		}
		err := tx.Table("comentario").
			Select("id_comentario, id_publicacion, id_comentario_padre").
			Where("id_comentario = ?", currentID).
			First(&parent).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrParentCommentNotFound
			}
			return err
		}

		if parent.PostID != postID {
			return ErrParentCommentWrongPost
		}

		if depth > r.maxDepth {
			return ErrMaxCommentDepthExceeded
		}

		if parent.ParentCommentID == nil || *parent.ParentCommentID == "" {
			break
		}
		currentID = *parent.ParentCommentID
		depth++
	}

	return nil
}

func (r *PostgresCommentRepository) Create(comment models.Comment) (models.Comment, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if comment.ParentCommentID != nil && *comment.ParentCommentID != "" {
			if err := r.validateParentChain(tx, comment.PostID, *comment.ParentCommentID); err != nil {
				return err
			}
		}

		if err := tx.Create(&comment).Error; err != nil {
			return err
		}
		targetType, targetID := "post", comment.PostID
		if comment.ParentCommentID != nil && *comment.ParentCommentID != "" {
			targetType, targetID = "comment", *comment.ParentCommentID
		}
		targetAuthorID, err := resolveCommentTargetAuthor(tx, targetType, targetID, comment.PostID)
		if err != nil {
			return err
		}
		eventID := uuid.NewString()
		payload, err := json.Marshal(struct {
			EventID         string `json:"event_id"`
			CommentID       string `json:"comment_id"`
			CommentAuthorID string `json:"comment_author_id"`
			TargetAuthorID  string `json:"target_author_id"`
			TargetType      string `json:"target_type"`
			TargetID        string `json:"target_id"`
			CreatedAt       string `json:"fecha"`
		}{eventID, comment.ID, comment.AuthorID, targetAuthorID, targetType, targetID, comment.CreatedAt.UTC().Format(time.RFC3339Nano)})
		if err != nil {
			return err
		}
		return insertGormOutbox(tx, "comment.created", eventID, payload)
	})
	if err != nil {
		return models.Comment{}, err
	}
	return comment, nil
}

func (r *PostgresCommentRepository) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	var events []models.OutboxEvent
	err := r.db.WithContext(ctx).
		Where("productor = ? AND fecha_publicacion IS NULL AND proximo_intento <= ?", "post-service", time.Now().UTC()).
		Order("fecha_creacion ASC").Limit(limit).Find(&events).Error
	return events, err
}

func (r *PostgresCommentRepository) MarkOutboxPublished(ctx context.Context, eventID string) error {
	return r.db.WithContext(ctx).
		Model(&models.OutboxEvent{}).
		Where(
			"productor = ? AND id_evento = ? AND fecha_publicacion IS NULL",
			"post-service",
			eventID,
		).
		Updates(map[string]any{
			"fecha_publicacion": time.Now().UTC(),
			"ultimo_error":      "",
		}).Error
}

func (r *PostgresCommentRepository) RecordOutboxFailure(ctx context.Context, eventID, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	tx := r.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	var event models.OutboxEvent
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("intentos").Where("productor = ? AND id_evento = ? AND fecha_publicacion IS NULL", "post-service", eventID).First(&event).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if err := tx.Model(&models.OutboxEvent{}).Where("productor = ? AND id_evento = ?", "post-service", eventID).Updates(map[string]any{
		"intentos":        event.Attempts + 1,
		"proximo_intento": time.Now().UTC().Add(outbox.RetryDelay(event.Attempts)),
		"ultimo_error":    message,
	}).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

// GetThreadedComments obtiene comentarios principales con sus respuestas anidadas
func (r *PostgresCommentRepository) GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error) {
	var comments []models.Comment
	query := r.db.Where("id_publicacion = ? AND id_comentario_padre IS NULL", postID)
	if !cursor.IsZero() {
		query = query.Where("fecha_creacion < ?", cursor)
	}
	if len(excludedUserIDs) > 0 {
		query = query.Where("id_usuario NOT IN ?", excludedUserIDs)
	}
	preloadQuery := func(db *gorm.DB) *gorm.DB {
		if len(excludedUserIDs) > 0 {
			return db.Where("id_usuario NOT IN ?", excludedUserIDs).Order("fecha_creacion ASC")
		}
		return db.Order("fecha_creacion ASC")
	}
	err := query.Preload("Replies", preloadQuery).Order("fecha_creacion DESC").Limit(limit).Find(&comments).Error
	return comments, err
}
