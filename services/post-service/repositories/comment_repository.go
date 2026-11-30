package repositories

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

type CommentRepository interface {
	Create(comment models.Comment) (models.Comment, error)
	CreateWithOutbox(comment models.Comment, buildOutbox OutboxBuilder) (models.Comment, error)
	GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error)
	GetPostAuthorID(postID string) (string, error)
	GetCommentAuthorID(postID, commentID string) (string, error)
	Delete(postID, commentID, authorID string) error
	ListCommentAuthorIDs(postID string) ([]string, error)
	ListPendingOutbox(context.Context, int) ([]models.OutboxEvent, error)
	MarkOutboxPublished(context.Context, string) error
	RecordOutboxFailure(context.Context, string, string) error
}

type OutboxBuilder func(models.Comment) (models.OutboxEvent, error)

var ErrCommentNotFound = errors.New("comment not found")

type PostgresCommentRepository struct {
	db *gorm.DB
}

func NewPostgresCommentRepository(db *gorm.DB) *PostgresCommentRepository {
	return &PostgresCommentRepository{db: db}
}

func (r *PostgresCommentRepository) Create(comment models.Comment) (models.Comment, error) {
	if err := r.db.Create(&comment).Error; err != nil {
		return models.Comment{}, err
	}
	return comment, nil
}

func (r *PostgresCommentRepository) CreateWithOutbox(comment models.Comment, buildOutbox OutboxBuilder) (models.Comment, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&comment).Error; err != nil {
			return err
		}
		if buildOutbox == nil {
			return nil
		}
		event, err := buildOutbox(comment)
		if err != nil {
			return err
		}
		return tx.Create(&event).Error
	})
	if err != nil {
		return models.Comment{}, err
	}
	return comment, nil
}

// GetThreadedComments obtiene comentarios principales con sus respuestas anidadas
func (r *PostgresCommentRepository) GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error) {
	var comments []models.Comment

	// Query base: Solo comentarios principales (ParentCommentID IS NULL) del Post
	query := r.db.Where("id_publicacion = ? AND id_comentario_padre IS NULL AND deleted_at IS NULL", postID)

	// Paginación por cursor (fecha de creación)
	if !cursor.IsZero() {
		query = query.Where("fecha_creacion < ?", cursor)
	}

	// Exclusión de usuarios (bloqueados o inactivos) (RF-64, RN-17, RN-05)
	query = query.Where("id_usuario::text <> ALL(?::text[])", postgresTextArray(excludedUserIDs))

	// Ejecutar consulta principal y hacer Preload de las respuestas (también filtrando respuestas de usuarios excluidos)
	preloadQuery := func(db *gorm.DB) *gorm.DB {
		return db.Where("id_usuario::text <> ALL(?::text[]) AND deleted_at IS NULL", postgresTextArray(excludedUserIDs)).
			Order("fecha_creacion ASC")
	}

	err := query.
		Preload("Replies", preloadQuery). // Magia de GORM: trae las respuestas anidadas automáticamente
		Order("fecha_creacion DESC").
		Limit(limit).
		Find(&comments).Error

	return comments, err
}

func (r *PostgresCommentRepository) GetPostAuthorID(postID string) (string, error) {
	var authorID string
	err := r.db.Table("publicacion").Select("id_usuario").Where("id_publicacion = ? AND deleted_at IS NULL", postID).Scan(&authorID).Error
	if err != nil {
		return "", err
	}
	if authorID == "" {
		return "", sql.ErrNoRows
	}
	return authorID, nil
}

func (r *PostgresCommentRepository) GetCommentAuthorID(postID, commentID string) (string, error) {
	var comment models.Comment
	err := r.db.Select("id_usuario").Where("id_comentario = ? AND id_publicacion = ? AND deleted_at IS NULL", commentID, postID).First(&comment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrCommentNotFound
	}
	if err != nil {
		return "", err
	}
	return comment.AuthorID, nil
}

func (r *PostgresCommentRepository) Delete(postID, commentID, authorID string) error {
	result := r.db.Model(&models.Comment{}).
		Where("id_publicacion = ? AND id_comentario = ? AND id_usuario = ? AND deleted_at IS NULL", postID, commentID, authorID).
		Update("deleted_at", time.Now().UTC())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrCommentNotFound
	}
	return nil
}

func (r *PostgresCommentRepository) ListCommentAuthorIDs(postID string) ([]string, error) {
	var authorIDs []string
	err := r.db.Model(&models.Comment{}).
		Where("id_publicacion = ? AND deleted_at IS NULL", postID).
		Distinct().Pluck("id_usuario", &authorIDs).Error
	if err != nil {
		return nil, err
	}
	if authorIDs == nil {
		authorIDs = []string{}
	}
	return authorIDs, nil
}

func (r *PostgresCommentRepository) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	var events []models.OutboxEvent
	err := r.db.WithContext(ctx).
		Where("fecha_publicacion IS NULL AND proximo_intento <= ?", time.Now().UTC()).
		Order("fecha_creacion ASC").Limit(limit).Find(&events).Error
	return events, err
}

func (r *PostgresCommentRepository) MarkOutboxPublished(ctx context.Context, eventID string) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&models.OutboxEvent{}).
		Where("id_evento = ?", eventID).Update("fecha_publicacion", now).Error
}

func (r *PostgresCommentRepository) RecordOutboxFailure(ctx context.Context, eventID, message string) error {
	return r.db.WithContext(ctx).Model(&models.OutboxEvent{}).
		Where("id_evento = ?", eventID).
		Updates(map[string]any{"intentos": gorm.Expr("intentos + 1"), "ultimo_error": message, "proximo_intento": time.Now().UTC().Add(time.Minute)}).Error
}
