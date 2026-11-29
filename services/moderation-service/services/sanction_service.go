package services

import (
	"context"
	"strings"
	"time"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
)

type SanctionService struct {
	repository *repositories.SanctionRepository
	duration   time.Duration
}

func NewSanctionService(repository *repositories.SanctionRepository, duration time.Duration) *SanctionService {
	return &SanctionService{repository: repository, duration: duration}
}
func (s *SanctionService) History(ctx context.Context, userID string) ([]models.UserSanction, error) {
	return s.repository.History(ctx, strings.TrimSpace(userID))
}
func (s *SanctionService) Suggested(ctx context.Context, userID string) (string, error) {
	return s.repository.Suggested(ctx, strings.TrimSpace(userID))
}
func (s *SanctionService) Apply(ctx context.Context, userID, actorID, level, reason string, reportID *string) (models.UserSanction, error) {
	return s.repository.Apply(ctx, strings.TrimSpace(userID), strings.TrimSpace(actorID), strings.ToLower(strings.TrimSpace(level)), strings.TrimSpace(reason), reportID, s.duration)
}
func (s *SanctionService) ClearExpiredRestrictions(ctx context.Context) error {
	return s.repository.ClearExpiredRestrictions(ctx)
}
