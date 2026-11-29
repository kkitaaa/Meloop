package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/meloop/gamification-service/models"
	"github.com/meloop/gamification-service/repositories"
	"github.com/meloop/services/common/logging"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	defaultRabbitURL         = "amqp://guest:guest@localhost:5672/"
	exchange                 = "meloop.events"
	exchangeType             = "topic"
	queueName                = "gamification.events"
	RoutingKeyLevelUp        = "level.up"
	RoutingKeyRewardUnlocked = "reward.unlocked"
	deadLetterExchange       = "meloop.gamification.dead"
	deadLetterQueue          = "gamification.events.dead"
	deadLetterRoutingKey     = "gamification.dead"
)

var consumerRoutingKeys = []string{
	"like.created",
	"post.liked",
	"comment.liked",
	"comment.created",
}

// ExperienceProcessor es la interfaz utilizada por el consumidor para procesar XP
type ExperienceProcessor interface {
	ProcessExperience(ctx context.Context, userID string, amount int) (*models.ExperienceResult, error)

	ProcessExperienceEvent(
		ctx context.Context,
		eventID string,
		userID string,
		amount int,
	) (*models.ExperienceResult, bool, error)
}

// Publisher maneja la publicación de eventos RabbitMQ
type Publisher struct {
	url string
}

func NewPublisher(url string) *Publisher {
	if strings.TrimSpace(url) == "" {
		url = defaultRabbitURL
	}
	return &Publisher{url: url}
}

func (p *Publisher) PublishLevelUp(ctx context.Context, event models.LevelUpEvent) error {
	if event.Event == "" {
		event.Event = RoutingKeyLevelUp
	}
	if event.Level == 0 && event.Nivel > 0 {
		event.Level = event.Nivel
	}
	if event.Nivel == 0 && event.Level > 0 {
		event.Nivel = event.Level
	}
	if err := p.publish(ctx, RoutingKeyLevelUp, event); err != nil {
		return err
	}
	// Publicar también a user.level_up para compatibilidad con servicios existentes
	_ = p.publish(ctx, "user.level_up", event)
	return nil
}

func (p *Publisher) PublishRewardUnlocked(ctx context.Context, event models.RewardUnlockedEvent) error {
	if event.Event == "" {
		event.Event = RoutingKeyRewardUnlocked
	}
	if event.Level == 0 && event.Nivel > 0 {
		event.Level = event.Nivel
	}
	if event.Nivel == 0 && event.Level > 0 {
		event.Nivel = event.Level
	}
	return p.publish(ctx, RoutingKeyRewardUnlocked, event)
}

func (p *Publisher) publish(ctx context.Context, routingKey string, payload any) error {
	conn, err := amqp.Dial(p.url)
	if err != nil {
		return fmt.Errorf("error conectando a RabbitMQ: %w", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("error creando canal: %w", err)
	}
	defer ch.Close()

	err = ch.ExchangeDeclare(
		exchange,
		exchangeType,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("error declarando exchange: %w", err)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("error serializando evento: %w", err)
	}

	err = ch.PublishWithContext(
		ctx,
		exchange,
		routingKey,
		false,
		false,
		amqp.Publishing{
			ContentType: "application/json",
			Body:        body,
		},
	)
	if err != nil {
		return fmt.Errorf("error publicando evento: %w", err)
	}

	logging.New("gamification-service").Info("event_published", "event", routingKey, "payload_bytes", len(body))
	return nil
}

// StartConsumer inicia el consumo de eventos para el gamification-service
func StartConsumer(ctx context.Context, rabbitURL string, processor ExperienceProcessor) error {
	logger := logging.New("gamification-service")
	if strings.TrimSpace(rabbitURL) == "" {
		rabbitURL = defaultRabbitURL
	}

	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		return fmt.Errorf("error conectando a RabbitMQ: %w", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("error creando canal: %w", err)
	}
	defer ch.Close()

	err = ch.ExchangeDeclare(
		exchange,
		exchangeType,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("error declarando exchange: %w", err)
	}

	if err := ch.ExchangeDeclare(
		deadLetterExchange,
		"direct",
		true,
		false,
		false,
		false,
		nil,
	); err != nil {
		return fmt.Errorf("error declarando dead-letter exchange: %w", err)
	}

	deadQueue, err := ch.QueueDeclare(
		deadLetterQueue,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("error declarando dead-letter queue: %w", err)
	}

	if err := ch.QueueBind(
		deadQueue.Name,
		deadLetterRoutingKey,
		deadLetterExchange,
		false,
		nil,
	); err != nil {
		return fmt.Errorf("error vinculando dead-letter queue: %w", err)
	}

	queue, err := ch.QueueDeclare(
		queueName,
		true,
		false,
		false,
		false,
		amqp.Table{
			"x-dead-letter-exchange":    deadLetterExchange,
			"x-dead-letter-routing-key": deadLetterRoutingKey,
		},
	)
	if err != nil {
		return fmt.Errorf("error declarando cola: %w", err)
	}

	if err != nil {
		return fmt.Errorf("error declarando cola: %w", err)
	}

	for _, rk := range consumerRoutingKeys {
		if err := ch.QueueBind(queue.Name, rk, exchange, false, nil); err != nil {
			return fmt.Errorf("error vinculando cola para %s: %w", rk, err)
		}
	}

	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("error configurando prefetch del consumidor: %w", err)
	}

	messages, err := ch.Consume(
		queue.Name,
		"",
		false,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return fmt.Errorf("error creando consumidor: %w", err)
	}

	logger.Info("event_consumer_started", "queue", queueName, "bindings", len(consumerRoutingKeys))

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-messages:
			if !ok {
				return fmt.Errorf("canal de mensajes cerrado")
			}
			logger.Info("event_consumed", "event", msg.RoutingKey, "payload_bytes", len(msg.Body))

			if processor == nil {
				return fmt.Errorf("experience processor is not initialized")
			}

			var payload struct {
				EventID         string `json:"event_id"`
				LikerID         string `json:"liker_id"`
				UserID          string `json:"userId"`
				IDUser          string `json:"user_id"`
				CommentAuthorID string `json:"comment_author_id"`
				AuthorID        string `json:"author_id"`
			}

			if err := json.Unmarshal(msg.Body, &payload); err != nil {
				logger.Error(
					"invalid_experience_event",
					"event", msg.RoutingKey,
					"error", err,
				)

				if err := msg.Reject(false); err != nil {
					return fmt.Errorf("reject invalid experience event: %w", err)
				}

				continue
			}

			eventID := strings.TrimSpace(msg.MessageId)
			if eventID == "" {
				eventID = strings.TrimSpace(payload.EventID)
			}

			var targetUser string

			switch msg.RoutingKey {
			case "like.created":
				// Nuevo contrato común de likes.
				targetUser = payload.LikerID

			case "post.liked", "comment.liked":
				// Compatibilidad con productores antiguos.
				targetUser = payload.UserID
				if targetUser == "" {
					targetUser = payload.IDUser
				}

			case "comment.created":
				// La experiencia se otorga a quien creó el comentario.
				targetUser = payload.CommentAuthorID
				if targetUser == "" {
					targetUser = payload.AuthorID
				}
				if targetUser == "" {
					targetUser = payload.UserID
				}
			}

			targetUser = strings.TrimSpace(targetUser)

			if eventID == "" || targetUser == "" {
				logger.Error(
					"incomplete_experience_event",
					"event", msg.RoutingKey,
					"event_id", eventID,
					"user_id", targetUser,
				)

				if err := msg.Reject(false); err != nil {
					return fmt.Errorf("reject incomplete experience event: %w", err)
				}

				continue
			}

			xpToAdd := 10

			_, processed, err := processor.ProcessExperienceEvent(
				ctx,
				eventID,
				targetUser,
				xpToAdd,
			)

			if err != nil {
				logger.Error(
					"experience_processing_failed",
					"event", msg.RoutingKey,
					"event_id", eventID,
					"user_id", targetUser,
					"error", err,
				)

				// Un usuario inexistente no se resolverá mediante un reintento.
				if errors.Is(err, repositories.ErrUserNotFound) {
					if rejectErr := msg.Reject(false); rejectErr != nil {
						return fmt.Errorf("reject experience event for unknown user: %w", rejectErr)
					}
					continue
				}

				// Esperar antes de reencolar para no generar un ciclo infinito
				// de consultas consecutivas ante una caída de PostgreSQL.
				timer := time.NewTimer(2 * time.Second)

				select {
				case <-ctx.Done():
					if !timer.Stop() {
						<-timer.C
					}
					return ctx.Err()

				case <-timer.C:
				}

				if nackErr := msg.Nack(false, true); nackErr != nil {
					return fmt.Errorf("requeue failed experience event: %w", nackErr)
				}

				continue
			}

			if !processed {
				logger.Info(
					"duplicate_experience_event_ignored",
					"event_id", eventID,
					"user_id", targetUser,
				)
			}

			if err := msg.Ack(false); err != nil {
				return fmt.Errorf("acknowledge experience event: %w", err)
			}

			logger.Info(
				"experience_event_processed",
				"event", msg.RoutingKey,
				"event_id", eventID,
				"user_id", targetUser,
				"xp", xpToAdd,
				"duplicate", !processed,
			)
		}
	}
}
