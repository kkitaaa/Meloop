package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	preferenceExchange = "meloop.events"
	preferenceEvent    = "music.preferences.changed"
	preferenceQueue    = "music.preferences.cache-invalidation"
)

type preferenceEventBody struct {
	Event  string `json:"event"`
	UserID string `json:"user_id"`
}

func declarePreferenceTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(preferenceExchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange: %w", err)
	}
	if _, err := ch.QueueDeclare(preferenceQueue, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare preference queue: %w", err)
	}
	if err := ch.QueueBind(preferenceQueue, preferenceEvent, preferenceExchange, false, nil); err != nil {
		return fmt.Errorf("bind preference queue: %w", err)
	}
	return nil
}

func RunPreferenceEvents(ctx context.Context, pool *pgxpool.Pool, cache *RedisSearchCache, rabbitURL string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		retryPreferenceWorker(ctx, "preference_outbox", func() error {
			return publishPreferenceOutbox(ctx, pool, rabbitURL)
		})
	}()
	retryPreferenceWorker(ctx, "preference_consumer", func() error {
		return consumePreferenceEvents(ctx, cache, rabbitURL)
	})
	<-done
}

func retryPreferenceWorker(ctx context.Context, name string, run func() error) {
	for ctx.Err() == nil {
		if err := run(); err != nil && ctx.Err() == nil {
			searchLogger.Error(name+"_failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func publishPreferenceOutbox(ctx context.Context, pool *pgxpool.Pool, rabbitURL string) error {
	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return errors.New("connect RabbitMQ failed; check connectivity, credentials and URL")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	defer ch.Close()
	if err := declarePreferenceTopology(ch); err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}
	confirms := ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := ch.NotifyReturn(make(chan amqp.Return, 1))
	for ctx.Err() == nil {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin outbox transaction: %w", err)
		}
		var id int64
		var userID string
		err = tx.QueryRow(ctx, `SELECT id, user_id FROM music_preference_outbox ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&id, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
				continue
			}
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("read preference outbox: %w", err)
		}
		body, err := json.Marshal(preferenceEventBody{Event: preferenceEvent, UserID: userID})
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("encode preference event: %w", err)
		}
		publishCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = ch.PublishWithContext(publishCtx, preferenceExchange, preferenceEvent, true, false, amqp.Publishing{
			DeliveryMode: amqp.Persistent, ContentType: "application/json", MessageId: fmt.Sprint(id), Body: body,
		})
		if err == nil {
			select {
			case confirmation, ok := <-confirms:
				if !ok || !confirmation.Ack {
					err = errors.New("preference event was not confirmed")
				}
				select {
				case <-returns:
					err = errors.New("preference event was unroutable")
				default:
				}
			case <-publishCtx.Done():
				err = publishCtx.Err()
			}
		}
		cancel()
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("publish preference event: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM music_preference_outbox WHERE id=$1`, id); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("remove published preference event: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit preference event: %w", err)
		}
	}
	return ctx.Err()
}

func consumePreferenceEvents(ctx context.Context, cache *RedisSearchCache, rabbitURL string) error {
	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return errors.New("connect RabbitMQ failed; check connectivity, credentials and URL")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open RabbitMQ channel: %w", err)
	}
	defer ch.Close()
	if err := declarePreferenceTopology(ch); err != nil {
		return err
	}
	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("configure prefetch: %w", err)
	}
	deliveries, err := ch.Consume(preferenceQueue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume preference events: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("preference event consumer closed")
			}
			if err := processPreferenceDelivery(ctx, delivery, cache.InvalidatePreferences); err != nil {
				return err
			}
		}
	}
}

func processPreferenceDelivery(ctx context.Context, delivery amqp.Delivery, invalidate func(context.Context, string) error) error {
	var event preferenceEventBody
	if err := json.Unmarshal(delivery.Body, &event); err != nil || event.Event != preferenceEvent || event.UserID == "" || !utf8.ValidString(event.UserID) || utf8.RuneCountInString(event.UserID) > 64 {
		searchLogger.Error("preference_event_invalid")
		if err := delivery.Reject(false); err != nil {
			return fmt.Errorf("reject preference event: %w", err)
		}
		return nil
	}
	if err := invalidate(ctx, event.UserID); err != nil {
		if nackErr := delivery.Nack(false, true); nackErr != nil {
			return fmt.Errorf("requeue preference event: %w", nackErr)
		}
		return fmt.Errorf("invalidate preference cache: %w", err)
	}
	if err := delivery.Ack(false); err != nil {
		return fmt.Errorf("ack preference event: %w", err)
	}
	return nil
}
