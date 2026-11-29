package messaging

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/meloop/notification-service/services"
	"github.com/meloop/services/common/logging"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	exchange           = "meloop.events"
	queueName          = "notification.events"
	deadLetterExchange = "meloop.notifications.dead"
	deadLetterQueue    = "notification.events.dead"
	deadLetterKey      = "notification.dead"
	retryExchange      = "meloop.notifications.retry"
	retryHeader        = "x-notification-retry"
	maxRetryAttempts   = 3
)

var retryDelays = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}

var eventRoutingKeys = []string{
	"post.liked",
	"comment.liked",
	"like.created",
	"comment.created",
	"comment.commented",
	"comment.replied",
	"friend.requested",
	"friend.accepted",
	"message.sent",
	"report.created",
	"report.resolved",
	"report.escalated",
	"moderation.action",
	"moderation.action.applied",
	"user.level_up",
	"reward.unlocked",
}

type eventForwarder interface {
	Forward(amqp.Delivery, string, string, amqp.Table) error
}

type rabbitForwarder struct {
	channel  *amqp.Channel
	confirms <-chan amqp.Confirmation
	returns  <-chan amqp.Return
}

func (f rabbitForwarder) Forward(delivery amqp.Delivery, targetExchange, routingKey string, headers amqp.Table) error {
	return publishRouted(f.channel, delivery, targetExchange, routingKey, headers, f.confirms, f.returns)
}

func Run(ctx context.Context, rabbitURL string, processor *services.Processor) error {
	logger := logging.New("notification-service")
	connection, err := amqp.Dial(rabbitURL)
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	defer connection.Close()

	channel, err := connection.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	defer channel.Close()

	queue, err := declareTopology(channel)
	if err != nil {
		return err
	}
	deliveries, err := channel.Consume(queue.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("start notification consumer: %w", err)
	}
	if err := channel.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}
	confirms := channel.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := channel.NotifyReturn(make(chan amqp.Return, 1))
	logger.Info("event_consumer_started", "queue", queue.Name, "bindings", len(eventRoutingKeys))
	return consumeDeliveries(ctx, deliveries, processor, logger, rabbitForwarder{channel: channel, confirms: confirms, returns: returns})
}

func declareTopology(channel *amqp.Channel) (amqp.Queue, error) {
	if err := channel.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("declare events exchange: %w", err)
	}
	if err := channel.ExchangeDeclare(deadLetterExchange, "direct", true, false, false, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("declare dead-letter exchange: %w", err)
	}
	if err := channel.ExchangeDeclare(retryExchange, "direct", true, false, false, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("declare notification retry exchange: %w", err)
	}
	deadQueue, err := channel.QueueDeclare(deadLetterQueue, true, false, false, false, nil)
	if err != nil {
		return amqp.Queue{}, fmt.Errorf("declare dead-letter queue: %w", err)
	}
	if err := channel.QueueBind(deadQueue.Name, deadLetterKey, deadLetterExchange, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("bind dead-letter queue: %w", err)
	}
	queue, err := channel.QueueDeclare(queueName, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange":    deadLetterExchange,
		"x-dead-letter-routing-key": deadLetterKey,
	})
	if err != nil {
		return amqp.Queue{}, fmt.Errorf("declare notification queue: %w", err)
	}
	for _, routingKey := range eventRoutingKeys {
		if err := channel.QueueBind(queue.Name, routingKey, exchange, false, nil); err != nil {
			return amqp.Queue{}, fmt.Errorf("bind event %q: %w", routingKey, err)
		}
		for attempt, delay := range retryDelays {
			retryQueueName := retryQueue(routingKey, attempt+1)
			retryQueue, err := channel.QueueDeclare(retryQueueName, true, false, false, false, amqp.Table{
				"x-message-ttl":             int32(delay.Milliseconds()),
				"x-dead-letter-exchange":    exchange,
				"x-dead-letter-routing-key": routingKey,
			})
			if err != nil {
				return amqp.Queue{}, fmt.Errorf("declare retry queue %q: %w", retryQueueName, err)
			}
			if err := channel.QueueBind(retryQueue.Name, retryRoutingKey(routingKey, attempt+1), retryExchange, false, nil); err != nil {
				return amqp.Queue{}, fmt.Errorf("bind retry queue %q: %w", retryQueueName, err)
			}
		}
	}
	if err := channel.Qos(1, 0, false); err != nil {
		return amqp.Queue{}, fmt.Errorf("configure consumer prefetch: %w", err)
	}
	return queue, nil
}

func consumeDeliveries(ctx context.Context, deliveries <-chan amqp.Delivery, processor *services.Processor, logger interface {
	Error(string, ...any)
}, forwarder eventForwarder) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ delivery channel closed")
			}
			if err := handleDelivery(ctx, delivery, processor, logger, forwarder); err != nil {
				return err
			}
		}
	}
}

func handleDelivery(ctx context.Context, delivery amqp.Delivery, processor *services.Processor, logger interface {
	Error(string, ...any)
}, forwarder eventForwarder) error {
	if err := processor.Process(ctx, delivery.RoutingKey, delivery.MessageId, delivery.Body); err != nil {
		logger.Error("event_processing_failed", "event", delivery.RoutingKey, "error", err)
		if services.IsPermanent(err) {
			if rejectErr := delivery.Reject(false); rejectErr != nil {
				return fmt.Errorf("reject invalid event: %w", rejectErr)
			}
			return nil
		}
		attempt := retryCount(delivery.Headers) + 1
		if attempt > maxRetryAttempts {
			if publishErr := forwarder.Forward(delivery, deadLetterExchange, deadLetterKey, nil); publishErr != nil {
				return fmt.Errorf("publish exhausted event to dead-letter queue: %w", publishErr)
			}
			if ackErr := delivery.Ack(false); ackErr != nil {
				return fmt.Errorf("acknowledge dead-lettered event: %w", ackErr)
			}
			return nil
		}
		headers := amqp.Table{retryHeader: int32(attempt)}
		if publishErr := forwarder.Forward(delivery, retryExchange, retryRoutingKey(delivery.RoutingKey, attempt), headers); publishErr != nil {
			// Leave the original unacknowledged; closing the consumer channel will
			// return it to the main queue and the process-level reconnect backoff applies.
			return fmt.Errorf("publish event to retry queue: %w", publishErr)
		}
		if ackErr := delivery.Ack(false); ackErr != nil {
			return fmt.Errorf("acknowledge scheduled retry: %w", ackErr)
		}
		return nil
	}
	if err := delivery.Ack(false); err != nil {
		return fmt.Errorf("acknowledge processed event: %w", err)
	}
	return nil
}

func retryQueue(routingKey string, attempt int) string {
	return fmt.Sprintf("notification.retry.%s.%d", routingKey, attempt)
}

func retryRoutingKey(routingKey string, attempt int) string {
	return fmt.Sprintf("%s.%d", routingKey, attempt)
}

func retryCount(headers amqp.Table) int {
	switch value := headers[retryHeader].(type) {
	case int32:
		return int(value)
	case int64:
		return int(value)
	case int:
		return value
	case string:
		count, _ := strconv.Atoi(value)
		return count
	default:
		return 0
	}
}

func publishRouted(channel *amqp.Channel, delivery amqp.Delivery, targetExchange, routingKey string, headers amqp.Table, confirms <-chan amqp.Confirmation, returns <-chan amqp.Return) error {
	message := amqp.Publishing{
		Headers:         delivery.Headers,
		ContentType:     delivery.ContentType,
		ContentEncoding: delivery.ContentEncoding,
		DeliveryMode:    delivery.DeliveryMode,
		Priority:        delivery.Priority,
		CorrelationId:   delivery.CorrelationId,
		ReplyTo:         delivery.ReplyTo,
		Expiration:      delivery.Expiration,
		MessageId:       delivery.MessageId,
		Timestamp:       delivery.Timestamp,
		Type:            delivery.Type,
		UserId:          delivery.UserId,
		AppId:           delivery.AppId,
		Body:            delivery.Body,
	}
	if headers != nil {
		message.Headers = make(amqp.Table, len(delivery.Headers)+len(headers))
		for key, value := range delivery.Headers {
			message.Headers[key] = value
		}
		for key, value := range headers {
			message.Headers[key] = value
		}
	}
	if err := channel.Publish(targetExchange, routingKey, true, false, message); err != nil {
		return err
	}
	select {
	case confirmation := <-confirms:
		select {
		case returned := <-returns:
			return validateRoutedConfirmation(confirmation, &returned)
		default:
			return validateRoutedConfirmation(confirmation, nil)
		}
	case <-time.After(5 * time.Second):
		return errors.New("timed out waiting for RabbitMQ publisher confirm")
	}
}

func validateRoutedConfirmation(confirmation amqp.Confirmation, returned *amqp.Return) error {
	if !confirmation.Ack {
		return errors.New("RabbitMQ negatively acknowledged forwarded event")
	}
	if returned != nil {
		return fmt.Errorf("RabbitMQ returned unrouted event for %q: %s", returned.RoutingKey, returned.ReplyText)
	}
	return nil
}
