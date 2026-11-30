package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/notification-service/repositories"
	"github.com/meloop/notification-service/services"
	amqp "github.com/rabbitmq/amqp091-go"
)

func TestRabbitMQDeliveryPersistsNotificationInPostgres(t *testing.T) {
	rabbitURL := os.Getenv("TEST_RABBITMQ_URL")
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if rabbitURL == "" || databaseURL == "" {
		t.Skip("TEST_RABBITMQ_URL y TEST_DATABASE_URL son necesarias para la integración real")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(config.ConnConfig.Database), "test") {
		t.Fatal("TEST_DATABASE_URL debe apuntar a una base de datos cuyo nombre incluya test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	actorID, recipientID := "notification-rabbit-actor-"+runID, "notification-rabbit-recipient-"+runID
	for index, userID := range []string{actorID, recipientID} {
		_, err := pool.Exec(ctx, `INSERT INTO usuario (id_usuario, username, correo, contrasena_hash) VALUES ($1, $2, $3, $4)`,
			userID, fmt.Sprintf("nrabbit%s%d", runID, index), userID+"@example.test", "test-password-hash")
		if err != nil {
			t.Fatal(err)
		}
	}
	eventID := "notification-rabbit-event-" + runID
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notificacion WHERE id_evento = $1`, eventID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM usuario WHERE id_usuario = ANY($1)`, []string{actorID, recipientID})
	})

	connection, err := amqp.Dial(rabbitURL)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	consumerChannel, err := connection.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer consumerChannel.Close()
	if err := consumerChannel.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		t.Fatal(err)
	}
	queue, err := consumerChannel.QueueDeclare("", false, true, true, false, amqp.Table{
		"x-dead-letter-exchange":    deadLetterExchange,
		"x-dead-letter-routing-key": deadLetterKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := consumerChannel.QueueBind(queue.Name, "friend.requested", exchange, false, nil); err != nil {
		t.Fatal(err)
	}
	deliveries, err := consumerChannel.Consume(queue.Name, "", false, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}

	publisherChannel, err := connection.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer publisherChannel.Close()
	if err := publisherChannel.Confirm(false); err != nil {
		t.Fatal(err)
	}
	confirmations := publisherChannel.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := publisherChannel.NotifyReturn(make(chan amqp.Return, 1))
	body, err := json.Marshal(map[string]string{
		"event_id": eventID, "event": "friend.requested", "sender_id": actorID, "receiver_id": recipientID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := publisherChannel.Publish(exchange, "friend.requested", true, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, MessageId: eventID, Body: body,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case confirmation := <-confirmations:
		if !confirmation.Ack {
			t.Fatal("RabbitMQ negatively acknowledged the test event")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for RabbitMQ publisher confirmation")
	}
	select {
	case returned := <-returns:
		t.Fatalf("RabbitMQ returned the test event: %s", returned.ReplyText)
	default:
	}

	select {
	case delivery := <-deliveries:
		processor := services.NewProcessor(repositories.NewNotificationRepository(pool))
		logger := consumerTestLogger{}
		forwarder := rabbitForwarder{channel: publisherChannel, confirms: confirmations, returns: returns}
		if err := handleDelivery(ctx, delivery, processor, logger, forwarder); err != nil {
			t.Fatalf("handleDelivery() error = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for RabbitMQ delivery")
	}

	var actualRecipient, notificationType string
	if err := pool.QueryRow(ctx, `SELECT id_usuario, tipo FROM notificacion WHERE id_evento = $1`, eventID).Scan(&actualRecipient, &notificationType); err != nil {
		t.Fatal(err)
	}
	if actualRecipient != recipientID || notificationType != "friend.requested" {
		t.Fatalf("stored notification = (%q, %q), want (%q, friend.requested)", actualRecipient, notificationType, recipientID)
	}
}
