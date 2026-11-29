package services

import (
	"context"
	"testing"
	"time"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
)

type fakeReportRepository struct {
	filter repositories.ReportFilter
	userID string
	role   string
	items  []models.ReportListItem
}

func (r *fakeReportRepository) List(_ context.Context, userID, role string, filter repositories.ReportFilter) ([]models.ReportListItem, error) {
	r.userID, r.role, r.filter = userID, role, filter
	return r.items, nil
}

func (r *fakeReportRepository) Detail(context.Context, string, string, string) (models.ReportDetail, error) {
	return models.ReportDetail{}, nil
}

func (r *fakeReportRepository) UpdateStatus(_ context.Context, reportID, _, status, _, _ string) (models.ReportStatusResult, error) {
	return models.ReportStatusResult{ID: reportID, Status: status}, nil
}

func TestListUsesUrgencyFiltersAndCursor(t *testing.T) {
	dueAt := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cursor, err := encodeCursor(dueAt, "report-1")
	if err != nil {
		t.Fatal(err)
	}
	repository := &fakeReportRepository{items: []models.ReportListItem{
		{ID: "report-2", DueAt: dueAt.Add(time.Hour)},
		{ID: "report-3", DueAt: dueAt.Add(2 * time.Hour)},
	}}
	service := NewReportService(repository)
	result, err := service.List(context.Background(), ListReportsInput{
		UserID: "moderator", Role: "moderador", Status: "pendiente",
		TargetType: "post", Reason: "spam", Limit: 1, Cursor: cursor,
	})
	if err != nil {
		t.Fatal(err)
	}
	if repository.userID != "moderator" || repository.role != "moderador" {
		t.Fatalf("repository scope = (%q, %q)", repository.userID, repository.role)
	}
	if repository.filter.Status != "pendiente" || repository.filter.TargetType != "post" ||
		repository.filter.Reason != "spam" || repository.filter.Limit != 2 {
		t.Fatalf("repository filter = %+v", repository.filter)
	}
	if repository.filter.CursorDue == nil || !repository.filter.CursorDue.Equal(dueAt) || repository.filter.CursorID != "report-1" {
		t.Fatalf("repository cursor = %+v / %q", repository.filter.CursorDue, repository.filter.CursorID)
	}
	if len(result.Reports) != 1 || result.Reports[0].ID != "report-2" || result.NextCursor == "" {
		t.Fatalf("paginated result = %+v", result)
	}
}

func TestListRejectsInvalidLimitAndCursor(t *testing.T) {
	service := NewReportService(&fakeReportRepository{})
	for _, input := range []ListReportsInput{
		{Limit: 101},
		{Limit: 20, Cursor: "not-a-cursor"},
	} {
		if _, err := service.List(context.Background(), input); err == nil {
			t.Fatalf("List(%+v) succeeded, expected validation error", input)
		}
	}
}
