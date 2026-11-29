package repositories

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/social-service/models"
)

type OutboxRepository struct{ pool *pgxpool.Pool }

func NewOutboxRepository(pool *pgxpool.Pool) *OutboxRepository {
	return &OutboxRepository{pool: pool}
}

func (r *OutboxRepository) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id_evento::text, routing_key, payload, fecha_creacion,
			fecha_publicacion, intentos, proximo_intento, COALESCE(ultimo_error, '')
		FROM event_outbox
		WHERE fecha_publicacion IS NULL AND proximo_intento <= NOW()
		ORDER BY fecha_creacion
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]models.OutboxEvent, 0)
	for rows.Next() {
		var event models.OutboxEvent
		if err := rows.Scan(&event.EventID, &event.RoutingKey, &event.Payload, &event.CreatedAt,
			&event.PublishedAt, &event.Attempts, &event.NextAttemptAt, &event.LastError); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *OutboxRepository) MarkOutboxPublished(ctx context.Context, eventID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE event_outbox SET fecha_publicacion = NOW()
		WHERE id_evento = $1 AND fecha_publicacion IS NULL`, eventID)
	return err
}

func (r *OutboxRepository) RecordOutboxFailure(ctx context.Context, eventID, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE event_outbox
		SET intentos = intentos + 1,
		    proximo_intento = NOW() + INTERVAL '5 seconds',
		    ultimo_error = $2
		WHERE id_evento = $1 AND fecha_publicacion IS NULL`, eventID, message)
	return err
}
