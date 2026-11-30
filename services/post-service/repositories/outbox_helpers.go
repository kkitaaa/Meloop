package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

func insertGormOutbox(tx *gorm.DB, routingKey, eventID string, payload []byte) error {
	return tx.Create(&models.OutboxEvent{
		EventID:       eventID,
		Producer:      "post-service",
		RoutingKey:    routingKey,
		Payload:       payload,
		NextAttemptAt: time.Now().UTC(),
	}).Error
}

func insertSQLOutbox(ctx context.Context, tx *sql.Tx, routingKey, eventID string, payload []byte) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO event_outbox (id_evento, productor, routing_key, payload, proximo_intento)
		VALUES ($1, 'post-service', $2, $3::jsonb, NOW())`, eventID, routingKey, payload)
	return err
}

// resolveCommentTargetAuthor resolves the owner of the post or parent comment
// inside the same transaction that persists the comment and its Outbox event.
func resolveCommentTargetAuthor(tx *gorm.DB, targetType, targetID, postID string) (string, error) {
	var table, idColumn string
	switch targetType {
	case "post":
		table, idColumn = "publicacion", "id_publicacion"
	case "comment":
		table, idColumn = "comentario", "id_comentario"
	default:
		return "", fmt.Errorf("tipo de objetivo de comentario no soportado: %s", targetType)
	}

	query := tx.Table(table).Select("id_usuario").Where(idColumn+" = ?", targetID)
	if targetType == "comment" {
		query = query.Where("id_publicacion = ?", postID)
	}

	var authorID string
	result := query.Limit(1).Scan(&authorID)
	if result.Error != nil {
		return "", fmt.Errorf("resolver autor del objetivo %s %s: %w", targetType, targetID, result.Error)
	}
	if result.RowsAffected == 0 || authorID == "" {
		return "", fmt.Errorf("no se encontró el autor del objetivo %s %s", targetType, targetID)
	}
	return authorID, nil
}

func resolveLikeTargetAuthor(tx *gorm.DB, targetType, targetID string) (string, error) {
	var table, idColumn string

	switch targetType {
	case "post":
		table, idColumn = "publicacion", "id_publicacion"
	case "comment":
		table, idColumn = "comentario", "id_comentario"
	default:
		return "", fmt.Errorf("tipo de objetivo no soportado: %s", targetType)
	}

	var authorID string
	result := tx.Table(table).
		Select("id_usuario").
		Where(idColumn+" = ?", targetID).
		Limit(1).
		Scan(&authorID)

	if result.Error != nil {
		return "", result.Error
	}

	if result.RowsAffected == 0 || authorID == "" {
		return "", errors.New("objetivo del like no encontrado")
	}

	return authorID, nil
}

func insertLikeCreatedOutbox(
	tx *gorm.DB,
	eventID, likerID, targetType, targetID, targetAuthorID string,
) error {
	payload, err := json.Marshal(struct {
		EventID        string `json:"event_id"`
		Event          string `json:"event"`
		LikerID        string `json:"liker_id"`
		TargetType     string `json:"target_type"`
		TargetID       string `json:"target_id"`
		TargetAuthorID string `json:"target_author_id"`
	}{
		EventID:        eventID,
		Event:          "like.created",
		LikerID:        likerID,
		TargetType:     targetType,
		TargetID:       targetID,
		TargetAuthorID: targetAuthorID,
	})

	if err != nil {
		return fmt.Errorf("serializar evento like.created: %w", err)
	}

	return insertGormOutbox(tx, "like.created", eventID, payload)
}
