package repositories

import (
	"context"
	"database/sql"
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
