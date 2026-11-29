package repositories

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

type CommentRepository interface {
	Create(comment models.Comment) (models.Comment, error)
	GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error)
}

type PostgresCommentRepository struct {
	db *gorm.DB
}

func NewPostgresCommentRepository(db *gorm.DB) *PostgresCommentRepository {
	return &PostgresCommentRepository{db: db}
}

func (r *PostgresCommentRepository) Create(comment models.Comment) (models.Comment, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&comment).Error; err != nil {
			return err
		}
		targetType, targetID := "post", comment.PostID
		if comment.ParentCommentID != nil {
			targetType, targetID = "comment", *comment.ParentCommentID
		}
		eventID := uuid.NewString()
		payload, err := json.Marshal(struct {
			EventID         string `json:"event_id"`
			CommentID       string `json:"comment_id"`
			CommentAuthorID string `json:"comment_author_id"`
			TargetType      string `json:"target_type"`
			TargetID        string `json:"target_id"`
			CreatedAt       string `json:"fecha"`
		}{eventID, comment.ID, comment.AuthorID, targetType, targetID, comment.CreatedAt.UTC().Format(time.RFC3339Nano)})
		if err != nil {
			return err
		}
		return tx.Create(&models.OutboxEvent{
			EventID:       eventID,
			RoutingKey:    "comment.created",
			Payload:       payload,
			NextAttemptAt: time.Now().UTC(),
		}).Error
	})
	if err != nil {
		return models.Comment{}, err
	}
	return comment, nil
}

func (r *PostgresCommentRepository) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	var events []models.OutboxEvent
	err := r.db.WithContext(ctx).
		Where("fecha_publicacion IS NULL AND proximo_intento <= ?", time.Now().UTC()).
		Order("fecha_creacion ASC").Limit(limit).Find(&events).Error
	return events, err
}

func (r *PostgresCommentRepository) MarkOutboxPublished(ctx context.Context, eventID string) error {
	return r.db.WithContext(ctx).Model(&models.OutboxEvent{}).
		Where("id_evento = ? AND fecha_publicacion IS NULL", eventID).
		Update("fecha_publicacion", time.Now().UTC()).Error
}

func (r *PostgresCommentRepository) RecordOutboxFailure(ctx context.Context, eventID, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	return r.db.WithContext(ctx).Model(&models.OutboxEvent{}).
		Where("id_evento = ? AND fecha_publicacion IS NULL", eventID).
		Updates(map[string]any{
			"intentos":        gorm.Expr("intentos + 1"),
			"proximo_intento": gorm.Expr("NOW() + INTERVAL '5 seconds'"),
			"ultimo_error":    message,
		}).Error
}

// GetThreadedComments obtiene comentarios principales con sus respuestas anidadas
func (r *PostgresCommentRepository) GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error) {
	var comments []models.Comment

	// Query base: Solo comentarios principales (ParentCommentID IS NULL) del Post
	query := r.db.Where("id_publicacion = ? AND id_comentario_padre IS NULL", postID)

	// Paginación por cursor (fecha de creación)
	if !cursor.IsZero() {
		query = query.Where("fecha_creacion < ?", cursor)
	}

	// Exclusión de usuarios (bloqueados o inactivos) (RF-64, RN-17, RN-05)
	if len(excludedUserIDs) > 0 {
		query = query.Where("id_usuario NOT IN ?", excludedUserIDs)
	}

	// Ejecutar consulta principal y hacer Preload de las respuestas (también filtrando respuestas de usuarios excluidos)
	preloadQuery := func(db *gorm.DB) *gorm.DB {
		if len(excludedUserIDs) > 0 {
			return db.Where("id_usuario NOT IN ?", excludedUserIDs).Order("fecha_creacion ASC")
		}
		return db.Order("fecha_creacion ASC")
	}

	err := query.
		Preload("Replies", preloadQuery). // Magia de GORM: trae las respuestas anidadas automáticamente
		Order("fecha_creacion DESC").
		Limit(limit).
		Find(&comments).Error

	return comments, err
}
