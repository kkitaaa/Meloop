package messaging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

const exchange = "meloop.events"

type Publisher struct{ url string }

func NewPublisher(url string) *Publisher { return &Publisher{url: url} }
func (p *Publisher) PublishPreferencesChanged(ctx context.Context, userID string) error {
	eventID, err := uuid()
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"event_id": eventID, "event_type": "music.preferences.changed", "user_id": userID})
	if err != nil {
		return err
	}
	conn, err := amqp.Dial(p.url)
	if err != nil {
		return fmt.Errorf("connect to RabbitMQ: %w", err)
	}
	defer conn.Close()
	channel, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	defer channel.Close()
	if err := channel.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare events exchange: %w", err)
	}
	if err := channel.Confirm(false); err != nil {
		return err
	}
	acks := channel.NotifyPublish(make(chan amqp.Confirmation, 1))
	if err := channel.PublishWithContext(ctx, exchange, "music.preferences.changed", true, false, amqp.Publishing{ContentType: "application/json", MessageId: eventID, Body: body, DeliveryMode: amqp.Persistent}); err != nil {
		return err
	}
	select {
	case ack := <-acks:
		if !ack.Ack {
			return fmt.Errorf("RabbitMQ did not confirm preference event")
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}
func uuid() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	s := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", s[:8], s[8:12], s[12:16], s[16:20], s[20:]), nil
}
