package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
)

type actionRepositoryStub struct {
	targetType, targetID string
	targetErr, recordErr error
	recorded             bool
}

func (r *actionRepositoryStub) ActionTarget(context.Context, string, string, string, int) (string, string, error) {
	return r.targetType, r.targetID, r.targetErr
}
func (r *actionRepositoryStub) RecordAction(context.Context, string, string, string, string, string, int, bool, string, string) (models.ModerationAction, error) {
	r.recorded = true
	return models.ModerationAction{ID: "action-1"}, r.recordErr
}

type actionEffectsStub struct {
	err    error
	called int
}

func (e *actionEffectsStub) Apply(context.Context, string, string, string, int, string) error {
	e.called++
	return e.err
}

func TestApplyActionValidatesAndCoordinatesEffectsBeforeRecording(t *testing.T) {
	t.Run("valid action records after destination succeeds", func(t *testing.T) {
		repository, effects := &actionRepositoryStub{targetType: "post", targetID: "post-1"}, &actionEffectsStub{}
		service := NewReportActionService(&fakeReportRepository{}, repository, effects)
		result, err := service.ApplyAction(context.Background(), ApplyActionInput{ReportID: " report-1 ", ModeratorID: " moderator-1 ", Action: " hide_post ", Reason: " spam ", Resolve: true})
		if err != nil {
			t.Fatal(err)
		}
		if result.ID != "action-1" || effects.called != 1 || !repository.recorded {
			t.Fatalf("result=%+v effects=%d recorded=%t", result, effects.called, repository.recorded)
		}
	})
	t.Run("missing reason rejected", func(t *testing.T) {
		repository, effects := &actionRepositoryStub{}, &actionEffectsStub{}
		_, err := NewReportActionService(&fakeReportRepository{}, repository, effects).ApplyAction(context.Background(), ApplyActionInput{Action: "warn_user"})
		if !errors.Is(err, ErrInvalidAction) || effects.called != 0 || repository.recorded {
			t.Fatalf("err=%v effects=%d recorded=%t", err, effects.called, repository.recorded)
		}
	})
	t.Run("target validation error prevents effect", func(t *testing.T) {
		repository, effects := &actionRepositoryStub{targetErr: repositories.ErrSanctionTooLow}, &actionEffectsStub{}
		_, err := NewReportActionService(&fakeReportRepository{}, repository, effects).ApplyAction(context.Background(), ApplyActionInput{Action: "warn_user", Reason: "spam"})
		if !errors.Is(err, repositories.ErrSanctionTooLow) || effects.called != 0 || repository.recorded {
			t.Fatalf("err=%v effects=%d recorded=%t", err, effects.called, repository.recorded)
		}
	})
	t.Run("destination failure prevents recording", func(t *testing.T) {
		repository, effects := &actionRepositoryStub{}, &actionEffectsStub{err: errors.New("destination unavailable")}
		_, err := NewReportActionService(&fakeReportRepository{}, repository, effects).ApplyAction(context.Background(), ApplyActionInput{Action: "warn_user", Reason: "spam"})
		if !errors.Is(err, ErrActionEffectFailed) || effects.called != 1 || repository.recorded {
			t.Fatalf("err=%v effects=%d recorded=%t", err, effects.called, repository.recorded)
		}
	})
	t.Run("record error returned", func(t *testing.T) {
		want := errors.New("database unavailable")
		repository, effects := &actionRepositoryStub{recordErr: want}, &actionEffectsStub{}
		_, err := NewReportActionService(&fakeReportRepository{}, repository, effects).ApplyAction(context.Background(), ApplyActionInput{Action: "warn_user", Reason: "spam"})
		if !errors.Is(err, want) || !repository.recorded {
			t.Fatalf("err=%v recorded=%t", err, repository.recorded)
		}
	})
}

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

func TestDetailAndUpdateStatusDelegateNormalizedValues(t *testing.T) {
	repo := &fakeReportRepository{}
	service := NewReportService(repo)
	if _, err := service.Detail(context.Background(), " report-1 ", " user-1 ", "moderador"); err != nil {
		t.Fatal(err)
	}
	result, err := service.UpdateStatus(context.Background(), UpdateReportStatusInput{ReportID: " report-1 ", UserID: " user-1 ", Status: " en_revision ", Note: " reviewing ", Resolution: " accion_aplicada "})
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "report-1" || result.Status != "en_revision" {
		t.Fatalf("status result = %+v", result)
	}
}

func TestCursorRoundTripAndRejectsMalformedValues(t *testing.T) {
	due := time.Date(2026, 11, 29, 12, 30, 0, 0, time.FixedZone("local", -3*60*60))
	cursor, err := encodeCursor(due, "report-1")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeCursor(cursor)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.ID != "report-1" || !decoded.DueAt.Equal(due) || decoded.DueAt.Location() != time.UTC {
		t.Fatalf("decoded cursor = %+v", decoded)
	}
	for _, invalid := range []string{"!", "e30", "eyJpZCI6IiJ9"} {
		if _, err := decodeCursor(invalid); err == nil {
			t.Errorf("decodeCursor(%q) succeeded", invalid)
		}
	}
}
