package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

type ContentProcessor interface {
	Process(context.Context, string, string) error
}

func Run(ctx context.Context, rabbitURL string, processor ContentProcessor) error {
	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if err := ch.ExchangeDeclare(eventsExchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare events exchange: %w", err)
	}
	queue, err := ch.QueueDeclare("moderation.content", true, false, false, false, nil)
	if err != nil {
		return err
	}
	for _, key := range []string{"post.created", "comment.created"} {
		if err := ch.QueueBind(queue.Name, key, eventsExchange, false, nil); err != nil {
			return err
		}
	}
	if err := ch.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(queue.Name, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ delivery channel closed")
			}
			targetType, targetID, parseErr := eventTarget(d.RoutingKey, d.Body)
			if parseErr != nil {
				_ = d.Reject(false)
				continue
			}
			if err := processor.Process(ctx, targetType, targetID); err != nil {
				_ = d.Nack(false, true)
				continue
			}
			if err := d.Ack(false); err != nil {
				return err
			}
		}
	}
}

func eventTarget(routingKey string, body []byte) (string, string, error) {
	var event map[string]json.RawMessage
	if err := json.Unmarshal(body, &event); err != nil {
		return "", "", err
	}
	typeName, idKey := "post", "post_id"
	if routingKey == "comment.created" {
		typeName, idKey = "comment", "comment_id"
	} else if routingKey != "post.created" {
		return "", "", errors.New("unsupported event")
	}
	for _, key := range []string{idKey, "id", "publicationId"} {
		if raw, ok := event[key]; ok {
			var id string
			if json.Unmarshal(raw, &id) == nil && id != "" {
				return typeName, id, nil
			}
			var number json.Number
			if json.Unmarshal(raw, &number) == nil && number.String() != "" {
				return typeName, number.String(), nil
			}
		}
	}
	return "", "", fmt.Errorf("%s event has no content id", routingKey)
}
