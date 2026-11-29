package messaging

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/meloop/moderation-service/models"
	amqp "github.com/rabbitmq/amqp091-go"
)

const eventsExchange = "meloop.events"

type Publisher struct{ url string }

func NewPublisher(url string) *Publisher { return &Publisher{url: url} }

func (p *Publisher) PublishEvent(ctx context.Context, routingKey string, body []byte) error {
	conn, err := amqp.Dial(p.url)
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
		return err
	}
	if err := ch.PublishWithContext(ctx, eventsExchange, routingKey, false, false, amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body}); err != nil {
		return fmt.Errorf("publish %s: %w", routingKey, err)
	}
	return nil
}

func (p *Publisher) PublishReportEscalated(ctx context.Context, report models.EscalatedReport) error {
	body, err := json.Marshal(struct {
		Name     string `json:"name"`
		ReportID string `json:"report_id"`
	}{Name: "report.escalated", ReportID: report.ID})
	if err != nil {
		return fmt.Errorf("encode report escalation event: %w", err)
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
	if err := channel.ExchangeDeclare(eventsExchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare events exchange: %w", err)
	}
	if err := channel.PublishWithContext(ctx, eventsExchange, "report.escalated", false, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body,
	}); err != nil {
		return fmt.Errorf("publish report escalation event: %w", err)
	}
	return nil
}
