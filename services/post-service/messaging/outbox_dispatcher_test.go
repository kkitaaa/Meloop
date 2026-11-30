package messaging

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/post-service/models"
)

type outboxStoreStub struct {
	events       []models.OutboxEvent
	listErr      error
	markErr      error
	recordErr    error
	listedLimit  int
	marked       []string
	failureEvent []string
}

func (s *outboxStoreStub) ListPendingOutbox(_ context.Context, limit int) ([]models.OutboxEvent, error) {
	s.listedLimit = limit
	return s.events, s.listErr
}
func (s *outboxStoreStub) MarkOutboxPublished(_ context.Context, id string) error {
	s.marked = append(s.marked, id)
	return s.markErr
}
func (s *outboxStoreStub) RecordOutboxFailure(_ context.Context, id, _ string) error {
	s.failureEvent = append(s.failureEvent, id)
	return s.recordErr
}

type quietOutboxLogger struct{}

func (quietOutboxLogger) Error(string, ...any) {}

func TestRabbitURLDefaultsAndOverrides(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://custom:5672")
	if got := rabbitURL(); got != "amqp://custom:5672" {
		t.Fatalf("rabbitURL override = %q", got)
	}
	t.Setenv("RABBITMQ_URL", "")
	t.Setenv("RABBITMQ_USER", "")
	t.Setenv("RABBITMQ_PASSWORD", "")
	if got := rabbitURL(); got != "amqp://guest:guest@localhost:5672/" {
		t.Fatalf("rabbitURL defaults = %q", got)
	}
	t.Setenv("RABBITMQ_USER", "worker")
	t.Setenv("RABBITMQ_PASSWORD", "secret")
	if got := rabbitURL(); got != "amqp://worker:secret@localhost:5672/" {
		t.Fatalf("rabbitURL credentials = %q", got)
	}
}

func TestPublishersReturnConnectionFailures(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://guest:guest@127.0.0.1:1/")
	cases := []struct {
		name string
		call func() error
	}{
		{name: "post unliked", call: func() error { return PublishPostUnliked("user", "post") }},
		{name: "comment unliked", call: func() error { return PublishCommentUnliked("user", "comment") }},
		{name: "comment created", call: func() error { return PublishCommentCreated(CommentCreatedEvent{EventID: "event"}) }},
		{name: "outbox", call: func() error { return PublishOutboxEvent("post.created", "event", []byte(`{}`)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil {
				t.Fatal("expected connection error")
			}
		})
	}
}

func TestDispatcherRecordsPublishFailureAndStopsOnReadFailure(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://guest:guest@127.0.0.1:1/")
	store := &outboxStoreStub{events: []models.OutboxEvent{{EventID: "event-1", RoutingKey: "post.created", Payload: []byte(`{}`)}}}
	dispatchCommentOutbox(context.Background(), store, quietOutboxLogger{})
	if store.listedLimit != 50 || len(store.failureEvent) != 1 || store.failureEvent[0] != "event-1" || len(store.marked) != 0 {
		t.Fatalf("dispatcher state after publish failure: %#v", store)
	}
	store = &outboxStoreStub{listErr: errors.New("database unavailable")}
	dispatchCommentOutbox(context.Background(), store, quietOutboxLogger{})
	if len(store.marked) != 0 || len(store.failureEvent) != 0 {
		t.Fatalf("dispatcher should stop on read error: %#v", store)
	}
}

func TestRunCommentOutboxExitsForCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := &outboxStoreStub{}
	RunCommentOutbox(ctx, store)
	if store.listedLimit != 50 {
		t.Fatalf("initial dispatch limit = %d, want 50", store.listedLimit)
	}
}
