package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
)

var ErrInvalidCursor = errors.New("invalid report cursor")

type ReportRepository interface {
	List(context.Context, string, string, repositories.ReportFilter) ([]models.ReportListItem, error)
	Detail(context.Context, string, string, string) (models.ReportDetail, error)
	UpdateStatus(context.Context, string, string, string, string, string) (models.ReportStatusResult, error)
}

type ReportService struct {
	repository ReportRepository
}

type ListReportsInput struct {
	UserID     string
	Role       string
	Status     string
	TargetType string
	Reason     string
	Limit      int
	Cursor     string
}

type UpdateReportStatusInput struct {
	ReportID   string
	UserID     string
	Status     string
	Note       string
	Resolution string
}

type reportCursor struct {
	DueAt time.Time `json:"due_at"`
	ID    string    `json:"id"`
}

func NewReportService(repository ReportRepository) *ReportService {
	return &ReportService{repository: repository}
}

func (s *ReportService) List(ctx context.Context, input ListReportsInput) (models.ReportList, error) {
	if input.Limit < 1 || input.Limit > 100 {
		return models.ReportList{}, errors.New("limit must be between 1 and 100")
	}
	filter := repositories.ReportFilter{
		Status: strings.TrimSpace(input.Status), TargetType: strings.TrimSpace(input.TargetType),
		Reason: strings.TrimSpace(input.Reason), Limit: input.Limit + 1,
	}
	if input.Cursor != "" {
		cursor, err := decodeCursor(input.Cursor)
		if err != nil {
			return models.ReportList{}, err
		}
		filter.CursorDue = &cursor.DueAt
		filter.CursorID = cursor.ID
	}
	items, err := s.repository.List(ctx, input.UserID, input.Role, filter)
	if err != nil {
		return models.ReportList{}, err
	}
	result := models.ReportList{Reports: items, Limit: input.Limit}
	if len(items) > input.Limit {
		result.Reports = items[:input.Limit]
		last := result.Reports[len(result.Reports)-1]
		result.NextCursor, err = encodeCursor(last.DueAt, last.ID)
		if err != nil {
			return models.ReportList{}, err
		}
	}
	return result, nil
}

func (s *ReportService) Detail(ctx context.Context, reportID, userID, role string) (models.ReportDetail, error) {
	return s.repository.Detail(ctx, strings.TrimSpace(reportID), userID, role)
}

func (s *ReportService) UpdateStatus(ctx context.Context, input UpdateReportStatusInput) (models.ReportStatusResult, error) {
	return s.repository.UpdateStatus(
		ctx, strings.TrimSpace(input.ReportID), strings.TrimSpace(input.UserID),
		strings.TrimSpace(input.Status), strings.TrimSpace(input.Note), strings.TrimSpace(input.Resolution),
	)
}

func encodeCursor(dueAt time.Time, id string) (string, error) {
	data, err := json.Marshal(reportCursor{DueAt: dueAt.UTC(), ID: id})
	if err != nil {
		return "", fmt.Errorf("encode report cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeCursor(value string) (reportCursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return reportCursor{}, ErrInvalidCursor
	}
	var cursor reportCursor
	if err := json.Unmarshal(data, &cursor); err != nil || cursor.ID == "" {
		return reportCursor{}, ErrInvalidCursor
	}
	if cursor.DueAt.IsZero() {
		return reportCursor{}, ErrInvalidCursor
	}
	return cursor, nil
}
