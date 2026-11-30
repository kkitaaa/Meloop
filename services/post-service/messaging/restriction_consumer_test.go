package messaging

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type spyInvalidator struct {
	mu    sync.Mutex
	calls []string
}

func (s *spyInvalidator) InvalidateUserRestriction(_ context.Context, userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, userID)
}

func (s *spyInvalidator) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func TestExtractUserIDFromPayload(t *testing.T) {
	if got := extractUserIDFromPayload([]byte(`{"event":"user.restricted","userId":"u-101"}`)); got != "u-101" {
		t.Fatalf("esperado u-101, obtenido %q", got)
	}
	if got := extractUserIDFromPayload([]byte(`{"event":"user.restriction.lifted","user_id":"u-202"}`)); got != "u-202" {
		t.Fatalf("esperado u-202, obtenido %q", got)
	}
}

func TestRunRestrictionEventsConsumer_InvalidatesOnBrokerEvents(t *testing.T) {
	conn, err := amqp.Dial(rabbitURL())
	if err != nil {
		t.Skipf("RabbitMQ no disponible localmente (%v)", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		t.Fatalf("error abriendo canal: %v", err)
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(exchange, exchangeType, true, false, false, false, nil); err != nil {
		t.Fatalf("error declarando exchange: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spy := &spyInvalidator{}
	go RunRestrictionEventsConsumer(ctx, spy)
	time.Sleep(250 * time.Millisecond)

	for _, rk := range []string{"user.restricted", "user.restriction.lifted"} {
		body, _ := json.Marshal(map[string]string{
			"event":  rk,
			"userId": "user-rmq-rn13",
		})
		if err := ch.Publish(exchange, rk, false, false, amqp.Publishing{
			ContentType: "application/json",
			Body:        body,
		}); err != nil {
			t.Fatalf("error publicando %s: %v", rk, err)
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if spy.count() >= 2 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("se esperaban 2 invalidaciones desde RabbitMQ, recibidas %d", spy.count())
}
