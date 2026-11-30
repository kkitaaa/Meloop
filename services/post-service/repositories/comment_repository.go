package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/services/common/outbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrParentPostNotFound      = errors.New("publicación no encontrada")
	ErrParentCommentNotFound   = errors.New("comentario padre no encontrado")
	ErrCommentNotFound         = errors.New("comentario no encontrado o sin permisos")
	ErrParentCommentWrongPost  = errors.New("el comentario padre pertenece a otra publicación")
	ErrMaxCommentDepthExceeded = errors.New("se excedió la profundidad máxima de respuestas")
)

const DefaultMaxCommentDepth = 2

type OutboxBuilder func(created models.Comment) (models.OutboxEvent, error)

type CommentRepository interface {
	Create(comment models.Comment) (models.Comment, error)
	CreateWithOutbox(comment models.Comment, buildOutbox OutboxBuilder) (models.Comment, error)
	GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error)
	GetPostAuthorID(postID string) (string, error)
	GetCommentAuthorID(postID, commentID string) (string, error)
	ListCommentAuthorIDs(postID string) ([]string, error)
	Delete(postID, commentID, authorID string) error
}

type PostgresCommentRepository struct {
	db *gorm.DB
}

func NewPostgresCommentRepository(db *gorm.DB) *PostgresCommentRepository {
	return &PostgresCommentRepository{db: db}
}

func (r *PostgresCommentRepository) Create(comment models.Comment) (models.Comment, error) {
	return r.CreateWithOutbox(comment, nil)
}

// CreateWithOutbox persiste el comentario y el evento en outbox_events dentro de la misma transacción SQL
func (r *PostgresCommentRepository) CreateWithOutbox(comment models.Comment, buildOutbox OutboxBuilder) (models.Comment, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// A reply must belong to the same post as its parent. Without this check,
		// a caller could attach a reply to a comment from another post.
		if comment.ParentCommentID != nil {
			var parentPostID string
			err := tx.Table("comentario").Select("id_publicacion").Where("id_comentario = ?", *comment.ParentCommentID).Take(&parentPostID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrParentCommentNotFound
			}
			if err != nil {
				return err
			}
			if parentPostID != comment.PostID {
				return ErrParentCommentWrongPost
			}
			var depth int
			err = tx.Raw(`WITH RECURSIVE ancestors AS (
				SELECT id_comentario, id_comentario_padre, 0 AS depth FROM comentario WHERE id_comentario = ?
				UNION ALL
				SELECT parent.id_comentario, parent.id_comentario_padre, ancestors.depth + 1
				FROM comentario parent JOIN ancestors ON parent.id_comentario = ancestors.id_comentario_padre
			) SELECT COALESCE(MAX(depth), 0) FROM ancestors`, *comment.ParentCommentID).Scan(&depth).Error
			if err != nil {
				return err
			}
			if depth+1 > DefaultMaxCommentDepth {
				return ErrMaxCommentDepthExceeded
			}
		}
		if err := tx.Create(&comment).Error; err != nil {
			return err
		}
		if buildOutbox != nil {
			outboxEv, err := buildOutbox(comment)
			if err != nil {
				return err
			}
			if err := tx.Create(&outboxEv).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.Comment{}, err
	}
	return comment, nil
}

// GetPostAuthorID recupera el id_usuario dueño de la publicación
func (r *PostgresCommentRepository) GetPostAuthorID(postID string) (string, error) {
	var authorID string
	err := r.db.Table("publicacion").
		Select("id_usuario").
		Where("id_publicacion = ?", postID).
		Scan(&authorID).Error
	if err != nil {
		return "", err
	}
	if authorID == "" {
		return "", ErrParentPostNotFound
	}
	return authorID, nil
}

// GetCommentAuthorID recupera el id_usuario dueño del comentario padre
func (r *PostgresCommentRepository) GetCommentAuthorID(postID, commentID string) (string, error) {
	var authorID string
	err := r.db.Table("comentario").
		Select("id_usuario").
		Where("id_comentario = ? AND id_publicacion = ?", commentID, postID).
		Scan(&authorID).Error
	if err != nil {
		return "", err
	}
	if authorID == "" {
		var exists int64
		if err := r.db.Table("comentario").Where("id_comentario = ?", commentID).Count(&exists).Error; err != nil {
			return "", err
		}
		if exists > 0 {
			return "", ErrParentCommentWrongPost
		}
		return "", ErrParentCommentNotFound
	}
	return authorID, nil
}

// Delete elimina un comentario verificando autoría
func (r *PostgresCommentRepository) Delete(postID, commentID, authorID string) error {
	res := r.db.Where("id_publicacion = ? AND id_comentario = ? AND id_usuario = ?", postID, commentID, authorID).Delete(&models.Comment{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCommentNotFound
	}
	return nil
}

func (r *PostgresCommentRepository) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	var events []models.OutboxEvent
	err := r.db.WithContext(ctx).Where("productor = ? AND fecha_publicacion IS NULL AND proximo_intento <= ?", "post-service", time.Now().UTC()).Order("fecha_creacion ASC").Limit(limit).Find(&events).Error
	return events, err
}

func (r *PostgresCommentRepository) MarkOutboxPublished(ctx context.Context, eventID string) error {
	return r.db.WithContext(ctx).Model(&models.OutboxEvent{}).Where("productor = ? AND id_evento = ? AND fecha_publicacion IS NULL", "post-service", eventID).Updates(map[string]any{"fecha_publicacion": time.Now().UTC(), "ultimo_error": ""}).Error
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
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("intentos").Where("productor = ? AND id_evento = ? AND fecha_publicacion IS NULL", "post-service", eventID).First(&event).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if err := tx.Model(&models.OutboxEvent{}).Where("productor = ? AND id_evento = ?", "post-service", eventID).Updates(map[string]any{"intentos": event.Attempts + 1, "proximo_intento": time.Now().UTC().Add(outbox.RetryDelay(event.Attempts)), "ultimo_error": message}).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

// GetThreadedComments obtiene comentarios principales con sus respuestas anidadas
func (r *PostgresCommentRepository) GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error) {
	var comments []models.Comment

	// Query base: Solo comentarios principales activos del post.
	query := r.db.Where("id_publicacion = ? AND id_comentario_padre IS NULL AND deleted_at IS NULL", postID)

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
		Preload("Replies", preloadQuery).
		Order("fecha_creacion DESC").
		Limit(limit).
		Find(&comments).Error

	return comments, err
}

func (r *PostgresCommentRepository) GetCommentAuthorID(commentID string) (string, error) {
	var authorID string
	err := r.db.Model(&models.Comment{}).Select("id_usuario").Where("id_comentario = ? AND deleted_at IS NULL", commentID).Take(&authorID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrCommentNotFound
	}
	if err != nil {
		return "", err
	}
	return authorID, nil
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
	return authorIDs, nil
}
	if err != nil {
		return nil, err
	}
	if authorIDs == nil {
		authorIDs = []string{}
	}
	return authorIDs, nil
}
