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

func TestRabbitMQModerationEventsPersistNotificationsInPostgres(t *testing.T) {
	rabbitURL := os.Getenv("TEST_RABBITMQ_URL")
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if rabbitURL == "" || databaseURL == "" {
		t.Skip("TEST_RABBITMQ_URL y TEST_DATABASE_URL son necesarias para la integración real")
	}

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(poolConfig.ConnConfig.Database), "test") {
		t.Fatal("TEST_DATABASE_URL debe apuntar a una base de datos cuyo nombre incluya test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	moderatorID := "moderation-it-moderator-" + runID
	affectedID := "moderation-it-affected-" + runID
	reporterID := "moderation-it-reporter-" + runID
	adminOneID := "moderation-it-admin-one-" + runID
	adminTwoID := "moderation-it-admin-two-" + runID
	suspendedAdminID := "moderation-it-admin-suspended-" + runID
	userIDs := []string{moderatorID, affectedID, reporterID, adminOneID, adminTwoID, suspendedAdminID}
	reportID := "moderation-it-report-" + runID

	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, `DELETE FROM notificacion WHERE id_usuario = ANY($1::varchar[])`, userIDs); err != nil {
			t.Errorf("cleanup moderation test notifications: %v", err)
		}
		if _, err := pool.Exec(cleanupCtx, `DELETE FROM reporte WHERE id_reporte = $1`, reportID); err != nil {
			t.Errorf("cleanup moderation test report: %v", err)
		}
		if _, err := pool.Exec(cleanupCtx, `DELETE FROM usuario WHERE id_usuario = ANY($1::varchar[])`, userIDs); err != nil {
			t.Errorf("cleanup moderation test users: %v", err)
		}
	})

	type testUser struct {
		id          string
		role        string
		suspended   bool
		isModerator bool
	}
	users := []testUser{
		{id: moderatorID, role: "moderador", isModerator: true},
		{id: affectedID, role: "usuario"},
		{id: reporterID, role: "usuario"},
		{id: adminOneID, role: "admin"},
		{id: adminTwoID, role: "admin"},
		{id: suspendedAdminID, role: "admin", suspended: true},
	}
	for index, user := range users {
		_, err := pool.Exec(ctx, `
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash, rol, suspendido, es_moderador)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, user.id, fmt.Sprintf("modit%s%d", runID, index), user.id+"@example.test", "test-password-hash", user.role, user.suspended, user.isModerator)
		if err != nil {
			t.Fatalf("insert test user %q: %v", user.id, err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO reporte (id_reporte, id_usuario, id_objetivo, motivo, estado)
		VALUES ($1, $2, 1, 'integration test report', 'PENDIENTE')
	`, reportID, reporterID); err != nil {
		t.Fatalf("insert test report: %v", err)
	}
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
	queue, err := consumerChannel.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	moderationRoutes := []string{
		"moderation.action.applied",
		"report.resolved",
		"report.escalated",
	}
	for _, routingKey := range moderationRoutes {
		if err := consumerChannel.QueueBind(queue.Name, routingKey, exchange, false, nil); err != nil {
			t.Fatalf("bind %q: %v", routingKey, err)
		}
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

	processor := services.NewProcessor(repositories.NewNotificationRepository(pool))
	forwarder := rabbitForwarder{channel: publisherChannel, confirms: confirmations, returns: returns}
	publishAndProcess := func(routingKey, eventID string, payload map[string]string) {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s event: %v", routingKey, err)
		}
		if err := publisherChannel.Publish(exchange, routingKey, true, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    eventID,
			Body:         body,
		}); err != nil {
			t.Fatalf("publish %s: %v", routingKey, err)
		}
		select {
		case confirmation := <-confirmations:
			if !confirmation.Ack {
				t.Fatalf("RabbitMQ negatively acknowledged %s", routingKey)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for publisher confirmation of %s", routingKey)
		}
		select {
		case returned := <-returns:
			t.Fatalf("RabbitMQ returned %s: %s", routingKey, returned.ReplyText)
		default:
		}

		select {
		case delivery := <-deliveries:
			if delivery.RoutingKey != routingKey {
				t.Fatalf("received routing key %q, want %q", delivery.RoutingKey, routingKey)
			}
			if err := handleDelivery(ctx, delivery, processor, consumerTestLogger{}, forwarder); err != nil {
				t.Fatalf("process %s delivery: %v", routingKey, err)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s delivery", routingKey)
		}
	}

	appliedEventID := "moderation-applied-" + runID
	resolvedEventID := "report-resolved-" + runID
	escalatedEventID := "report-escalated-" + runID

	publishAndProcess("moderation.action.applied", appliedEventID, map[string]string{
		"event":            "moderation.action.applied",
		"event_id":         appliedEventID,
		"moderator_id":     moderatorID,
		"affected_user_id": affectedID,
		"action":           "suspension",
		"severity":         "high",
		"reason":           "integration test moderation action",
		"content_ref":      "post-integration-001",
		"ends_at":          "2026-12-01T12:00:00Z",
		"report_id":        reportID,
	})
	publishAndProcess("report.resolved", resolvedEventID, map[string]string{
		"event":     "report.resolved",
		"event_id":  resolvedEventID,
		"report_id": reportID,
	})
	escalatedPayload := map[string]string{
		"event":     "report.escalated",
		"event_id":  escalatedEventID,
		"report_id": reportID,
	}
	publishAndProcess("report.escalated", escalatedEventID, escalatedPayload)
	// Publishing the same escalation again must not create duplicate rows
	// for either administrator.
	publishAndProcess("report.escalated", escalatedEventID, escalatedPayload)

	assertNotification := func(eventID, expectedRecipient, expectedType, expectedActor, expectedTarget string) []byte {
		t.Helper()
		var recipient, notificationType, actor, target string
		var data []byte
		err := pool.QueryRow(ctx, `
			SELECT id_usuario, tipo, COALESCE(id_emisor, ''), COALESCE(id_objetivo, ''), datos
			FROM notificacion
			WHERE id_evento = $1
		`, eventID).Scan(&recipient, &notificationType, &actor, &target, &data)
		if err != nil {
			t.Fatalf("query notification %q: %v", eventID, err)
		}
		if recipient != expectedRecipient || notificationType != expectedType || actor != expectedActor || target != expectedTarget {
			t.Fatalf("notification %q = (%q, %q, %q, %q), want (%q, %q, %q, %q)",
				eventID, recipient, notificationType, actor, target,
				expectedRecipient, expectedType, expectedActor, expectedTarget)
		}
		return data
	}

	appliedData := assertNotification(appliedEventID, affectedID, "moderation.action.applied", moderatorID, "post-integration-001")
	if strings.Contains(string(appliedData), reporterID) || strings.Contains(string(appliedData), "reporter_id") {
		t.Fatalf("affected user's notification leaked reporter information: %s", appliedData)
	}
	assertNotification(resolvedEventID, reporterID, "report.resolved", "", reportID)

	var escalationCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM notificacion
		WHERE id_evento = ANY($1::text[])
	`, []string{escalatedEventID + ":" + adminOneID, escalatedEventID + ":" + adminTwoID, escalatedEventID + ":" + suspendedAdminID}).Scan(&escalationCount); err != nil {
		t.Fatal(err)
	}
	if escalationCount != 2 {
		t.Fatalf("escalation notification count = %d, want 2 active administrators (no duplicates and no suspended admin)", escalationCount)
	}
	assertNotification(escalatedEventID+":"+adminOneID, adminOneID, "report.escalated", "", reportID)
	assertNotification(escalatedEventID+":"+adminTwoID, adminTwoID, "report.escalated", "", reportID)
}
