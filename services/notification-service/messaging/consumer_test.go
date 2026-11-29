package messaging

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/notification-service/models"
	"github.com/meloop/notification-service/services"
	amqp "github.com/rabbitmq/amqp091-go"
)

type deliveryAcknowledger struct {
	acks     int
	rejects  int
	requeues int
}

func (a *deliveryAcknowledger) Ack(uint64, bool) error {
	a.acks++
	return nil
}

func (a *deliveryAcknowledger) Nack(_ uint64, _ bool, requeue bool) error {
	if requeue {
		a.requeues++
	}
	return nil
}

func (a *deliveryAcknowledger) Reject(uint64, bool) error {
	a.rejects++
	return nil
}

type consumerTestRepository struct{ createErr error }

func (consumerTestRepository) ResolvePostOwner(context.Context, string) (string, error) {
	return "", errors.New("unexpected post lookup")
}
func (consumerTestRepository) ResolveInteractionOwner(context.Context, string) (string, error) {
	return "", errors.New("unexpected comment lookup")
}
func (consumerTestRepository) ResolveReportOwner(context.Context, string) (string, error) {
	return "", errors.New("unexpected report lookup")
}
func (consumerTestRepository) ListAdminIDs(context.Context) ([]string, error) {
	return nil, errors.New("unexpected admin lookup")
}
func (r consumerTestRepository) Create(context.Context, models.Notification) error {
	return r.createErr
}

type forwardedMessage struct {
	exchange   string
	routingKey string
	headers    amqp.Table
}

type recordingForwarder struct {
	messages []forwardedMessage
	err      error
}

func (f *recordingForwarder) Forward(_ amqp.Delivery, exchange, routingKey string, headers amqp.Table) error {
	f.messages = append(f.messages, forwardedMessage{exchange: exchange, routingKey: routingKey, headers: headers})
	return f.err
}

type consumerTestLogger struct{}

func (consumerTestLogger) Error(string, ...any) {}

func newDelivery(headers amqp.Table) (amqp.Delivery, *deliveryAcknowledger) {
	acknowledger := &deliveryAcknowledger{}
	return amqp.Delivery{
		Acknowledger: acknowledger,
		RoutingKey:   "friend.requested",
		MessageId:    "request-event",
		Headers:      headers,
		Body:         []byte(`{"event":"friend.requested","sender_id":"sender","receiver_id":"receiver"}`),
	}, acknowledger
}

func TestHandleDeliveryAcknowledgesProcessedEvent(t *testing.T) {
	delivery, ack := newDelivery(nil)
	processor := services.NewProcessor(consumerTestRepository{})
	forwarder := &recordingForwarder{}

	err := handleDelivery(context.Background(), delivery, processor, consumerTestLogger{}, forwarder)
	if err != nil {
		t.Fatalf("handleDelivery() error = %v", err)
	}
	if ack.acks != 1 || ack.rejects != 0 || len(forwarder.messages) != 0 {
		t.Fatalf("ack=%d reject=%d forwards=%d, want ack=1 reject=0 forwards=0", ack.acks, ack.rejects, len(forwarder.messages))
	}
}

func TestHandleDeliveryRejectsInvalidEventToDeadLetterQueue(t *testing.T) {
	delivery, ack := newDelivery(nil)
	delivery.Body = []byte(`{`)
	processor := services.NewProcessor(consumerTestRepository{})
	forwarder := &recordingForwarder{}

	err := handleDelivery(context.Background(), delivery, processor, consumerTestLogger{}, forwarder)
	if err != nil {
		t.Fatalf("handleDelivery() error = %v", err)
	}
	if ack.rejects != 1 || ack.acks != 0 || len(forwarder.messages) != 0 {
		t.Fatalf("ack=%d reject=%d forwards=%d, want ack=0 reject=1 forwards=0", ack.acks, ack.rejects, len(forwarder.messages))
	}
}

func TestHandleDeliverySchedulesTransientRetry(t *testing.T) {
	delivery, ack := newDelivery(nil)
	processor := services.NewProcessor(consumerTestRepository{createErr: errors.New("database unavailable")})
	forwarder := &recordingForwarder{}

	err := handleDelivery(context.Background(), delivery, processor, consumerTestLogger{}, forwarder)
	if err != nil {
		t.Fatalf("handleDelivery() error = %v", err)
	}
	if ack.acks != 1 || len(forwarder.messages) != 1 {
		t.Fatalf("ack=%d forwards=%d, want ack=1 forwards=1", ack.acks, len(forwarder.messages))
	}
	forwarded := forwarder.messages[0]
	if forwarded.exchange != retryExchange || forwarded.routingKey != "friend.requested.1" || forwarded.headers[retryHeader] != int32(1) {
		t.Fatalf("unexpected retry route: %+v", forwarded)
	}
}

func TestHandleDeliveryDeadLettersAfterThreeRetries(t *testing.T) {
	delivery, ack := newDelivery(amqp.Table{retryHeader: int32(maxRetryAttempts)})
	processor := services.NewProcessor(consumerTestRepository{createErr: errors.New("database unavailable")})
	forwarder := &recordingForwarder{}

	err := handleDelivery(context.Background(), delivery, processor, consumerTestLogger{}, forwarder)
	if err != nil {
		t.Fatalf("handleDelivery() error = %v", err)
	}
	if ack.acks != 1 || len(forwarder.messages) != 1 {
		t.Fatalf("ack=%d forwards=%d, want ack=1 forwards=1", ack.acks, len(forwarder.messages))
	}
	if forwarded := forwarder.messages[0]; forwarded.exchange != deadLetterExchange || forwarded.routingKey != deadLetterKey {
		t.Fatalf("exhausted event route = %+v, want dead-letter exchange/key", forwarded)
	}
}

func TestHandleDeliveryLeavesOriginalUnackedWhenRetryPublishFails(t *testing.T) {
	delivery, ack := newDelivery(nil)
	processor := services.NewProcessor(consumerTestRepository{createErr: errors.New("database unavailable")})
	forwarder := &recordingForwarder{err: errors.New("rabbit publish failed")}

	err := handleDelivery(context.Background(), delivery, processor, consumerTestLogger{}, forwarder)
	if err == nil {
		t.Fatal("handleDelivery() error = nil, want publish failure")
	}
	if ack.acks != 0 || ack.rejects != 0 || ack.requeues != 0 {
		t.Fatalf("ack=%d reject=%d requeue=%d, want original left unacknowledged", ack.acks, ack.rejects, ack.requeues)
	}
}

func TestUnroutedForwardIsNotAcceptedDespitePublisherConfirm(t *testing.T) {
	err := validateRoutedConfirmation(amqp.Confirmation{Ack: true}, &amqp.Return{
		RoutingKey: "friend.requested.1",
		ReplyText:  "NO_ROUTE",
	})
	if err == nil {
		t.Fatal("validateRoutedConfirmation() error = nil, want unrouted publish error")
	}
}
