package services

import (
	"context"
	"errors"
	"strings"

	"github.com/meloop/gamification-service/models"
	"github.com/meloop/gamification-service/repositories"
)

var (
	ErrInvalidUserID           = errors.New("invalid user id")
	ErrInvalidExperienceAmount = errors.New("experience amount must be greater than zero")
)

// EventPublisher define el contrato para la publicación de eventos en RabbitMQ
type EventPublisher interface {
	PublishLevelUp(ctx context.Context, event models.LevelUpEvent) error
	PublishRewardUnlocked(ctx context.Context, event models.RewardUnlockedEvent) error
}

// GamificationService define las operaciones del servicio de gamificación
type GamificationService interface {
	ProcessExperience(ctx context.Context, userID string, amount int) (*models.ExperienceResult, error)
	ProcessExperienceIdempotent(ctx context.Context, eventID, rewardType, userID string, amount int) (*models.ExperienceResult, error)
	ProcessExperienceEvent(ctx context.Context, eventID, userID string, amount int) (*models.ExperienceResult, bool, error)
	GetUserProgress(ctx context.Context, userID string) (*models.UserProgress, error)
	ListRewards(ctx context.Context) ([]models.Reward, error)
	CreateReward(ctx context.Context, reward *models.RewardCreateRequest) (*models.Reward, error)
	UpdateReward(ctx context.Context, id string, reward *models.RewardUpdateRequest) (*models.Reward, error)
	DeleteReward(ctx context.Context, id string) error
}

func (s *gamificationService) ProcessExperienceEvent(
	ctx context.Context,
	eventID string,
	userID string,
	amount int,
) (*models.ExperienceResult, bool, error) {
	eventID = strings.TrimSpace(eventID)
	userID = strings.TrimSpace(userID)

	if eventID == "" {
		return nil, false, errors.New("event ID is required")
	}

	if userID == "" {
		return nil, false, ErrInvalidUserID
	}

	if amount <= 0 {
		return nil, false, ErrInvalidExperienceAmount
	}

	result, processed, err := s.repo.AddExperienceIdempotent(ctx, eventID, "default", userID, amount)
	if err != nil {
		return nil, false, err
	}

	// El evento ya fue procesado anteriormente.
	if !processed {
		return nil, false, nil
	}

	return result, true, nil
}

type gamificationService struct {
	repo      repositories.GamificationRepository
	publisher EventPublisher
}

func NewGamificationService(repo repositories.GamificationRepository, publisher EventPublisher) GamificationService {
	return &gamificationService{
		repo:      repo,
		publisher: publisher,
	}
}

func (s *gamificationService) ProcessExperience(ctx context.Context, userID string, amount int) (*models.ExperienceResult, error) {
	return s.ProcessExperienceIdempotent(ctx, "", "", userID, amount)
}

func (s *gamificationService) ProcessExperienceIdempotent(ctx context.Context, eventID, rewardType, userID string, amount int) (*models.ExperienceResult, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidUserID
	}
	if amount <= 0 {
		return nil, ErrInvalidExperienceAmount
	}

	var (
		result           *models.ExperienceResult
		alreadyProcessed bool
		err              error
	)

	if strings.TrimSpace(eventID) != "" {
		result, alreadyProcessed, err = s.repo.AddExperienceIdempotent(ctx, eventID, rewardType, userID, amount)
	} else {
		result, err = s.repo.AddExperience(ctx, userID, amount)
	}
	if err != nil {
		// Ante cualquier error o rollback en la transacción, NO se publica ningún evento
		return nil, err
	}
	if alreadyProcessed {
		return result, nil
	}

	// Transacción confirmada exitosamente. Publicar los eventos correspondientes.
	if s.publisher != nil {
		// Evento level.up: solo si existió una subida de nivel real
		if result.LeveledUp {
			levelUpEvent := models.LevelUpEvent{
				Event:  "level.up",
				UserID: result.UserID,
				Nivel:  result.CurrentLevel,
				Level:  result.CurrentLevel,
			}
			if err := s.publisher.PublishLevelUp(ctx, levelUpEvent); err != nil {
				return result, err
			}
		}

		// Evento reward.unlocked: un evento por cada recompensa incorporada al inventario
		for _, reward := range result.UnlockedRewards {
			rewardEvent := models.RewardUnlockedEvent{
				Event:      "reward.unlocked",
				UserID:     result.UserID,
				RewardID:   reward.IDRecompensa,
				RewardType: reward.Tipo,
				Nivel:      reward.IDNivel,
				Level:      reward.IDNivel,
			}
			if err := s.publisher.PublishRewardUnlocked(ctx, rewardEvent); err != nil {
				return result, err
			}
		}
	}

	return result, nil
}

func (s *gamificationService) GetUserProgress(ctx context.Context, userID string) (*models.UserProgress, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidUserID
	}
	return s.repo.GetUserProgress(ctx, userID)
}

func (s *gamificationService) ListRewards(ctx context.Context) ([]models.Reward, error) {
	return s.repo.ListRewards(ctx)
}

func (s *gamificationService) CreateReward(ctx context.Context, reward *models.RewardCreateRequest) (*models.Reward, error) {
	if reward == nil {
		return nil, errors.New("reward payload is required")
	}
	if strings.TrimSpace(reward.Tipo) == "" {
		return nil, errors.New("reward type is required")
	}
	if reward.IDNivel <= 0 {
		return nil, errors.New("reward level is required")
	}
	return s.repo.CreateReward(ctx, reward)
}

func (s *gamificationService) UpdateReward(ctx context.Context, id string, reward *models.RewardUpdateRequest) (*models.Reward, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("reward id is required")
	}
	if reward == nil {
		return nil, errors.New("reward payload is required")
	}
	return s.repo.UpdateReward(ctx, id, reward)
}

func (s *gamificationService) DeleteReward(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("reward id is required")
	}
	return s.repo.DeleteReward(ctx, id)
}
