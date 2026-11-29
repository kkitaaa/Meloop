package services

import (
	"context"
	"errors"
	"strings"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
)

var ErrInvalidReport = errors.New("invalid report")

type ReportCreationRepository interface {
	Create(context.Context, string, string, string, string, string) (models.ReportStatusResult, error)
}

type ReportCreationService struct{ repository ReportCreationRepository }

func NewReportCreationService(repository ReportCreationRepository) *ReportCreationService {
	return &ReportCreationService{repository: repository}
}

func (s *ReportCreationService) Create(ctx context.Context, reporterID, targetType, targetID, reason, detail string) (models.ReportStatusResult, error) {
	reporterID = strings.TrimSpace(reporterID)
	targetType = strings.ToLower(strings.TrimSpace(targetType))
	targetID, reason, detail = strings.TrimSpace(targetID), strings.TrimSpace(reason), strings.TrimSpace(detail)
	if reporterID == "" || targetID == "" || reason == "" || (targetType != "post" && targetType != "comment") {
		return models.ReportStatusResult{}, ErrInvalidReport
	}
	result, err := s.repository.Create(ctx, reporterID, targetType, targetID, reason, detail)
	if errors.Is(err, repositories.ErrDuplicateReport) {
		return models.ReportStatusResult{}, err
	}
	return result, err
}
