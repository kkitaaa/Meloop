package messaging

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	amqp "github.com/rabbitmq/amqp091-go"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// filteredOutboxStore delegates persistence to the real PostgreSQL repository,
// but restricts the dispatcher test to the two event IDs created by this test.
type filteredOutboxStore struct {
	base interface {
		ListPendingOutbox(context.Context, int) ([]models.OutboxEvent, error)
		MarkOutboxPublished(context.Context, string) error
		RecordOutboxFailure(context.Context, string, string) error
	}
	allowed map[string]struct{}
}

func (s filteredOutboxStore) ListPendingOutbox(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	events, err := s.base.ListPendingOutbox(ctx, 1000)
	if err != nil {
		return nil, err
	}
	filtered := make([]models.OutboxEvent, 0, len(events))
	for _, event := range events {
		if _, ok := s.allowed[event.EventID]; ok {
			filtered = append(filtered, event)
		}
		if len(filtered) == limit {
			break
		}
	}
	return filtered, nil
}

func (s filteredOutboxStore) MarkOutboxPublished(ctx context.Context, eventID string) error {
	return s.base.MarkOutboxPublished(ctx, eventID)
}

func (s filteredOutboxStore) RecordOutboxFailure(ctx context.Context, eventID, message string) error {
	return s.base.RecordOutboxFailure(ctx, eventID, message)
}

// TestOutboxRetriesPostAndCommentCreatedAfterRabbitMQRecovery exercises the
// real Postgres repositories and the production Outbox dispatcher. It first
// points the publisher at an unavailable broker, verifies both business
// writes and Outbox rows remain committed, then restores RabbitMQ and verifies
// each event is delivered once and marked as published.
func TestOutboxRetriesPostAndCommentCreatedAfterRabbitMQRecovery(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	rabbitURL := os.Getenv("TEST_RABBITMQ_URL")
	if databaseURL == "" || rabbitURL == "" {
		t.Skip("TEST_DATABASE_URL y TEST_RABBITMQ_URL son necesarias para la integración real de Outbox")
	}

	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// Register pool cleanup first: later cleanup functions remove test rows
	// before this connection pool is closed (testing.T cleanup is LIFO).
	t.Cleanup(func() { _ = sqlDB.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	var databaseName string
	if err := sqlDB.QueryRowContext(ctx, `SELECT current_database()`).Scan(&databaseName); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(databaseName), "test") {
		t.Fatalf("TEST_DATABASE_URL debe apuntar a una base de datos cuyo nombre incluya test; actual: %q", databaseName)
	}
	if err := db.AutoMigrate(&models.OutboxEvent{}, &models.Comment{}); err != nil {
		t.Fatalf("auto-migrate comment and outbox test tables: %v", err)
	}

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	postOwnerID := "post-outbox-owner-" + runID
	commentAuthorID := "post-outbox-commenter-" + runID
	for i, userID := range []string{postOwnerID, commentAuthorID} {
		if _, err := sqlDB.ExecContext(ctx, `
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
			VALUES ($1, $2, $3, $4)
		`, userID, fmt.Sprintf("outboxuser%d%s", i, runID), userID+"@example.test", "test-password-hash"); err != nil {
			t.Fatalf("insert test user %s: %v", userID, err)
		}
	}

	var postID, commentID, postEventID, commentEventID string
	t.Cleanup(func() {
		if commentID != "" {
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM comentario WHERE id_comentario = $1`, commentID)
		}
		if postEventID != "" && commentEventID != "" {
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM event_outbox WHERE id_evento IN ($1::uuid, $2::uuid)`, postEventID, commentEventID)
		}
		if postID != "" {
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM publicacion WHERE id_publicacion = $1`, postID)
		}
		_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM usuario WHERE id_usuario IN ($1, $2)`, postOwnerID, commentAuthorID)
	})

	// Point the producer at an unavailable broker before creating either
	// resource. Both repository operations must commit without RabbitMQ.
	t.Setenv("RABBITMQ_URL", "amqp://guest:guest@127.0.0.1:1/")
	t.Setenv("OUTBOX_MAX_RETRY_DELAY", "1s")

	postRepository := repositories.NewPostRepository(sqlDB)
	post, err := postRepository.CreatePost(ctx, repositories.CreatePostParams{AuthorID: postOwnerID, Content: "Outbox retry integration post"})
	if err != nil {
		t.Fatalf("create post while RabbitMQ publisher is unavailable: %v", err)
	}
	postID = post.ID

	commentRepository := repositories.NewPostgresCommentRepository(db)
	comment, err := commentRepository.CreateWithOutbox(models.Comment{
		PostID:   post.ID,
		AuthorID: commentAuthorID,
		Content:  "Outbox retry integration comment",
	}, func(saved models.Comment) (models.OutboxEvent, error) {
		eventID := uuid.NewString()
		now := time.Now().UTC().Format(time.RFC3339)
		payload, err := json.Marshal(CommentCreatedEvent{
			EventID: eventID, Event: "comment.created", ActionType: "COMMENT",
			CommentID: saved.ID, ActorID: commentAuthorID, UserID: commentAuthorID,
			CommentAuthorID: commentAuthorID, TargetOwnerID: postOwnerID,
			TargetAuthorID: postOwnerID, TargetType: "post", TargetID: post.ID,
			Timestamp: now, CreatedAt: now,
		})
		if err != nil {
			return models.OutboxEvent{}, err
		}
		return models.OutboxEvent{
			EventID:       eventID,
			Producer:      "post-service",
			RoutingKey:    "comment.created",
			Payload:       payload,
			NextAttemptAt: time.Now().UTC(),
		}, nil
	})
	if err != nil {
		t.Fatalf("create comment while RabbitMQ publisher is unavailable: %v", err)
	}
	commentID = comment.ID

	if err := sqlDB.QueryRowContext(ctx, `
		SELECT id_evento::text
		FROM event_outbox
		WHERE productor = 'post-service' AND routing_key = 'post.created'
		  AND payload->>'post_id' = $1 AND fecha_publicacion IS NULL
		ORDER BY fecha_creacion DESC LIMIT 1
	`, post.ID).Scan(&postEventID); err != nil {
		t.Fatalf("find persisted post.created Outbox event: %v", err)
	}
	if err := sqlDB.QueryRowContext(ctx, `
		SELECT id_evento::text
		FROM event_outbox
		WHERE productor = 'post-service' AND routing_key = 'comment.created'
		  AND payload->>'comment_id' = $1 AND fecha_publicacion IS NULL
		ORDER BY fecha_creacion DESC LIMIT 1
	`, comment.ID).Scan(&commentEventID); err != nil {
		t.Fatalf("find persisted comment.created Outbox event: %v", err)
	}

	// A one-second retry ceiling keeps the integration test fast while still
	// exercising the production retry scheduling code.
	store := filteredOutboxStore{
		base: commentRepository,
		allowed: map[string]struct{}{
			postEventID:    {},
			commentEventID: {},
		},
	}
	dispatchCommentOutbox(ctx, store, outboxIntegrationLogger{})

	for _, eventID := range []string{postEventID, commentEventID} {
		var attempts int
		var publishedAt sql.NullTime
		var lastError string
		if err := sqlDB.QueryRowContext(ctx, `
			SELECT intentos, fecha_publicacion, COALESCE(ultimo_error, '')
			FROM event_outbox WHERE id_evento = $1
		`, eventID).Scan(&attempts, &publishedAt, &lastError); err != nil {
			t.Fatalf("read failed Outbox state for %s: %v", eventID, err)
		}
		if attempts != 1 || publishedAt.Valid || lastError == "" {
			t.Fatalf("event %s after broker failure = attempts:%d published:%v lastError:%q; want one failed attempt and pending state", eventID, attempts, publishedAt.Valid, lastError)
		}
	}

	// Restore the real test broker and bind a temporary queue to both routes.
	connection, err := amqp.Dial(rabbitURL)
	if err != nil {
		t.Fatalf("connect to TEST_RABBITMQ_URL: %v", err)
	}
	defer connection.Close()
	channel, err := connection.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	if err := channel.ExchangeDeclare(exchange, exchangeType, true, false, false, false, nil); err != nil {
		t.Fatalf("declare event exchange: %v", err)
	}
	queue, err := channel.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		t.Fatalf("declare temporary queue: %v", err)
	}
	for _, routingKey := range []string{"post.created", "comment.created"} {
		if err := channel.QueueBind(queue.Name, routingKey, exchange, false, nil); err != nil {
			t.Fatalf("bind %s: %v", routingKey, err)
		}
	}
	deliveries, err := channel.Consume(queue.Name, "", false, false, true, false, nil)
	if err != nil {
		t.Fatalf("consume test queue: %v", err)
	}

	t.Setenv("RABBITMQ_URL", rabbitURL)
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		RunCommentOutbox(workerCtx, store)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()

	want := map[string]string{
		postEventID:    "post.created",
		commentEventID: "comment.created",
	}
	received := make(map[string]bool, len(want))
	for len(received) < len(want) {
		select {
		case <-ctx.Done():
			stopWorker()
			<-workerDone
			t.Fatalf("timed out waiting for Outbox retry delivery; received %v", received)
		case delivery, ok := <-deliveries:
			if !ok {
				stopWorker()
				<-workerDone
				t.Fatal("RabbitMQ delivery channel closed before both Outbox events arrived")
			}
			expectedRoute, exists := want[delivery.MessageId]
			if !exists {
				_ = delivery.Ack(false)
				continue
			}
			if delivery.RoutingKey != expectedRoute {
				_ = delivery.Ack(false)
				stopWorker()
				<-workerDone
				t.Fatalf("event %s arrived on route %q; want %q", delivery.MessageId, delivery.RoutingKey, expectedRoute)
			}
			var payload map[string]string
			if err := json.Unmarshal(delivery.Body, &payload); err != nil {
				_ = delivery.Ack(false)
				stopWorker()
				<-workerDone
				t.Fatalf("decode %s payload: %v", expectedRoute, err)
			}
			switch expectedRoute {
			case "post.created":
				if payload["post_id"] != post.ID || payload["user_id"] != postOwnerID {
					_ = delivery.Ack(false)
					stopWorker()
					<-workerDone
					t.Fatalf("post.created payload = %v; expected post_id=%q and user_id=%q", payload, post.ID, postOwnerID)
				}
			case "comment.created":
				if payload["comment_id"] != comment.ID || payload["comment_author_id"] != commentAuthorID || payload["target_author_id"] != postOwnerID || payload["target_type"] != "post" || payload["target_id"] != post.ID {
					_ = delivery.Ack(false)
					stopWorker()
					<-workerDone
					t.Fatalf("comment.created payload = %v; expected comment_id=%q, comment_author_id=%q, target_author_id=%q, target_type=post and target_id=%q", payload, comment.ID, commentAuthorID, postOwnerID, post.ID)
				}
			}
			if received[delivery.MessageId] {
				_ = delivery.Ack(false)
				stopWorker()
				<-workerDone
				t.Fatalf("duplicate RabbitMQ delivery for event %s", delivery.MessageId)
			}
			if err := delivery.Ack(false); err != nil {
				stopWorker()
				<-workerDone
				t.Fatalf("acknowledge %s: %v", delivery.MessageId, err)
			}
			received[delivery.MessageId] = true
		}
	}

	// Wait for the dispatcher to complete its DB updates and pass additional
	// polling cycles; already-published rows must not be sent again.
	publishedDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(publishedDeadline) {
		var unpublished int
		if err := sqlDB.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM event_outbox
			WHERE id_evento IN ($1::uuid, $2::uuid) AND fecha_publicacion IS NULL
		`, postEventID, commentEventID).Scan(&unpublished); err != nil {
			t.Fatalf("check Outbox publication state: %v", err)
		}
		if unpublished == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, eventID := range []string{postEventID, commentEventID} {
		var attempts int
		var publishedAt sql.NullTime
		var lastError string
		if err := sqlDB.QueryRowContext(ctx, `
			SELECT intentos, fecha_publicacion, COALESCE(ultimo_error, '')
			FROM event_outbox WHERE id_evento = $1
		`, eventID).Scan(&attempts, &publishedAt, &lastError); err != nil {
			t.Fatalf("read recovered Outbox state for %s: %v", eventID, err)
		}
		if attempts != 1 || !publishedAt.Valid || lastError != "" {
			t.Fatalf("event %s after recovery = attempts:%d published:%v lastError:%q; want one failed attempt, published timestamp, and cleared error", eventID, attempts, publishedAt.Valid, lastError)
		}
	}

	// The dispatcher polls once per second. Keep it alive for two more cycles
	// and make sure the published events are not emitted again.
	duplicateCheck := time.NewTimer(2200 * time.Millisecond)
	defer duplicateCheck.Stop()
	for {
		select {
		case delivery := <-deliveries:
			_ = delivery.Ack(false)
			stopWorker()
			<-workerDone
			t.Fatalf("duplicate delivery after publication: event=%s route=%s", delivery.MessageId, delivery.RoutingKey)
		case <-duplicateCheck.C:
			stopWorker()
			<-workerDone
			return
		case <-ctx.Done():
			stopWorker()
			<-workerDone
			t.Fatal("timed out while checking duplicate suppression")
		}
	}
}

type outboxIntegrationLogger struct{}

func (outboxIntegrationLogger) Error(string, ...any) {}
