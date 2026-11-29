package messaging

import (
	"context"
	"time"

	"github.com/meloop/services/common/logging"
	"github.com/meloop/services/common/outbox"
	"github.com/meloop/social-service/models"
)

type outboxStore interface {
	ListPendingOutbox(context.Context, int) ([]models.OutboxEvent, error)
	MarkOutboxPublished(context.Context, string) error
	RecordOutboxFailure(context.Context, string, string) error
}

func RunOutbox(ctx context.Context, publisher *Publisher, store outboxStore) {
	logger := logging.New("social-service")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		dispatchOutbox(ctx, publisher, store, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dispatchOutbox(ctx context.Context, publisher *Publisher, store outboxStore, logger interface {
	Error(string, ...any)
}) {
	events, err := store.ListPendingOutbox(ctx, 50)
	if err != nil {
		logger.Error("outbox_read_failed", "error", err)
		return
	}
	for _, event := range events {
		if ctx.Err() != nil {
			return
		}
		if err := publisher.PublishOutboxEvent(event.RoutingKey, event.EventID, event.Payload); err != nil {
			logger.Error("outbox_publish_failed", "event", event.RoutingKey, "event_id", event.EventID,
				"attempt", event.Attempts+1, "retry_in", outbox.RetryDelay(event.Attempts), "error", err)
			if recordErr := store.RecordOutboxFailure(ctx, event.EventID, err.Error()); recordErr != nil {
				logger.Error("outbox_failure_record_failed", "event_id", event.EventID, "error", recordErr)
			}
			continue
		}
		if err := store.MarkOutboxPublished(ctx, event.EventID); err != nil {
			logger.Error("outbox_mark_published_failed", "event_id", event.EventID, "error", err)
		}
	}
}
