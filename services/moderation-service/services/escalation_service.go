package services

import (
	"context"
	"time"

	"github.com/meloop/moderation-service/models"
)

const reportEscalationAge = 48 * time.Hour

type Clock interface{ Now() time.Time }
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type EscalationRepository interface {
	EscalateOverdue(context.Context, time.Time, time.Time) ([]models.EscalatedReport, error)
}
type EscalationPublisher interface {
	PublishReportEscalated(context.Context, models.EscalatedReport) error
}

type ReportEscalationService struct {
	repository EscalationRepository
	publisher  EscalationPublisher
	clock      Clock
}

func NewReportEscalationService(repository EscalationRepository, publisher EscalationPublisher, clock Clock) *ReportEscalationService {
	if clock == nil {
		clock = systemClock{}
	}
	return &ReportEscalationService{repository: repository, publisher: publisher, clock: clock}
}

func (s *ReportEscalationService) RunCycle(ctx context.Context) error {
	now := s.clock.Now()
	reports, err := s.repository.EscalateOverdue(ctx, now.Add(-reportEscalationAge), now)
	if err != nil {
		return err
	}
	for _, report := range reports {
		if err := s.publisher.PublishReportEscalated(ctx, report); err != nil {
			return err
		}
	}
	return nil
}

func (s *ReportEscalationService) Run(ctx context.Context, interval time.Duration, onError func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.RunCycle(ctx); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}
