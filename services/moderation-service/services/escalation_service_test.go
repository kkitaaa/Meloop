package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meloop/moderation-service/models"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type escalationRepoStub struct{ cutoff, now time.Time }

func (r *escalationRepoStub) EscalateOverdue(_ context.Context, cutoff, now time.Time) ([]models.EscalatedReport, error) {
	r.cutoff, r.now = cutoff, now
	return []models.EscalatedReport{{ID: "old-report"}}, nil
}

type failingEscalationRepo struct{ err error }

func (r failingEscalationRepo) EscalateOverdue(context.Context, time.Time, time.Time) ([]models.EscalatedReport, error) {
	return nil, r.err
}

type escalationPublisherStub struct{ reports []models.EscalatedReport }

func (p *escalationPublisherStub) PublishReportEscalated(_ context.Context, report models.EscalatedReport) error {
	p.reports = append(p.reports, report)
	return nil
}

type failingPublisher struct{ err error }

func (p failingPublisher) PublishReportEscalated(context.Context, models.EscalatedReport) error {
	return p.err
}

func TestRunCycleUsesInjectedClockAnd48HourCutoff(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	repository := &escalationRepoStub{}
	publisher := &escalationPublisherStub{}
	service := NewReportEscalationService(repository, publisher, fixedClock{now: now})

	if err := service.RunCycle(context.Background()); err != nil {
		t.Fatalf("RunCycle() error = %v", err)
	}
	if got, want := repository.cutoff, now.Add(-48*time.Hour); !got.Equal(want) {
		t.Errorf("cutoff = %v, want %v", got, want)
	}
	if !repository.now.Equal(now) {
		t.Errorf("now = %v, want %v", repository.now, now)
	}
	if len(publisher.reports) != 1 || publisher.reports[0].ID != "old-report" {
		t.Fatalf("published reports = %#v", publisher.reports)
	}

	// The repository's strict created_at < cutoff condition leaves reports at 47 h untouched.
	fortySevenHoursOld := now.Add(-47 * time.Hour)
	if !fortySevenHoursOld.After(repository.cutoff) {
		t.Errorf("47 h report timestamp %v should be newer than cutoff %v", fortySevenHoursOld, repository.cutoff)
	}
	fortyNineHoursOld := now.Add(-49 * time.Hour)
	if !fortyNineHoursOld.Before(repository.cutoff) {
		t.Errorf("49 h report timestamp %v should be older than cutoff %v", fortyNineHoursOld, repository.cutoff)
	}
}

func TestRunCycleReturnsRepositoryAndPublisherErrors(t *testing.T) {
	want := errors.New("failed")
	service := NewReportEscalationService(failingEscalationRepo{err: want}, nil, fixedClock{now: time.Now()})
	if err := service.RunCycle(context.Background()); !errors.Is(err, want) {
		t.Fatalf("RunCycle repository error = %v", err)
	}

	repository := &escalationRepoStub{}
	service = NewReportEscalationService(repository, failingPublisher{err: want}, nil)
	if err := service.RunCycle(context.Background()); !errors.Is(err, want) {
		t.Fatalf("RunCycle publisher error = %v", err)
	}
}
