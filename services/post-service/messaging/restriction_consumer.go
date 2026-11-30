package messaging

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/services/common/logging"
	amqp "github.com/rabbitmq/amqp091-go"
)

type RestrictionCacheInvalidator interface {
	InvalidateUserRestriction(ctx context.Context, userID string)
}

type restrictionEventLogger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}

// RunRestrictionEventsConsumer consume eventos user.restricted y user.restriction.lifted
// desde RabbitMQ e invalida el caché en Redis para el usuario afectado.
func RunRestrictionEventsConsumer(ctx context.Context, invalidator RestrictionCacheInvalidator) {
	if invalidator == nil {
		return
	}

	logger := logging.New("post-service")

	for {
		if ctx.Err() != nil {
			return
		}

		if err := consumeRestrictionOnce(ctx, invalidator, logger); err != nil && ctx.Err() == nil {
			logger.Warn("restriction_consumer_disconnected", "error", err.Error())
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func consumeRestrictionOnce(ctx context.Context, invalidator RestrictionCacheInvalidator, logger restrictionEventLogger) error {
	conn, err := amqp.Dial(rabbitURL())
	if err != nil {
		return err
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(exchange, exchangeType, true, false, false, false, nil); err != nil {
		return err
	}

	queueName := "post-service.user-restrictions." + uuid.NewString()
	q, err := ch.QueueDeclare(queueName, false, true, true, false, nil)
	if err != nil {
		return err
	}

	for _, routingKey := range []string{"user.restricted", "user.restriction.lifted"} {
		if err := ch.QueueBind(q.Name, routingKey, exchange, false, nil); err != nil {
			return err
		}
	}

	deliveries, err := ch.Consume(q.Name, "", true, true, false, false, nil)
	if err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-deliveries:
			if !ok {
				return nil
			}
			userID := extractUserIDFromPayload(msg.Body)
			if userID != "" {
				invalidator.InvalidateUserRestriction(ctx, userID)
				logger.Info("restriction_cache_invalidated", "routing_key", msg.RoutingKey, "user_id", userID)
			}
		}
	}
}

func extractUserIDFromPayload(body []byte) string {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return ""
	}
	for _, key := range []string{"userId", "user_id", "userID", "target_user_id", "targetUserId", "id"} {
		if val, ok := raw[key]; ok {
			if str, ok := val.(string); ok && strings.TrimSpace(str) != "" {
				return strings.TrimSpace(str)
			}
		}
	}
	return ""
}
