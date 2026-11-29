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

type CommentRepository interface {
	Create(comment models.Comment) (models.Comment, error)
	GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error)
	GetCommentAuthorID(commentID string) (string, error)
	ListCommentAuthorIDs(postID string) ([]string, error)
}

var ErrCommentNotFound = errors.New("comment not found")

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
	// Exclusión de usuarios (bloqueados o inactivos) (RF-64, RN-17, RN-05)
	query = query.Where("id_usuario::text <> ALL(?::text[])", postgresTextArray(excludedUserIDs))

	// Ejecutar consulta principal y hacer Preload de las respuestas (también filtrando respuestas de usuarios excluidos)
	preloadQuery := func(db *gorm.DB) *gorm.DB {
		return db.Where("id_usuario::text <> ALL(?::text[])", postgresTextArray(excludedUserIDs)).
			Order("fecha_creacion ASC")
	}
	err := query.Preload("Replies", preloadQuery).Order("fecha_creacion DESC").Limit(limit).Find(&comments).Error
	return comments, err
}

func (r *PostgresCommentRepository) GetCommentAuthorID(commentID string) (string, error) {
	var comment models.Comment
	err := r.db.Select("id_usuario").Where("id_comentario = ?", commentID).First(&comment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrCommentNotFound
	}
	if err != nil {
		return "", err
	}
	return comment.AuthorID, nil
}

func (r *PostgresCommentRepository) ListCommentAuthorIDs(postID string) ([]string, error) {
	var authorIDs []string
	err := r.db.Model(&models.Comment{}).
		Distinct("id_usuario").
		Where("id_publicacion = ?", postID).
		Pluck("id_usuario", &authorIDs).Error
	if err != nil {
		return nil, err
	}
	if authorIDs == nil {
		authorIDs = []string{}
	}
	return authorIDs, nil
}
