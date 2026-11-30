package services

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/post-service/models"
)

type memoryMediaCleanupStore struct {
	events      []models.OutboxEvent
	completed   []string
	rejected    []string
	failures    []string
	listErr     error
	completeErr error
	failureErr  error
}

func (s *memoryMediaCleanupStore) ListPendingMediaCleanup(context.Context, int) ([]models.OutboxEvent, error) {
	return s.events, s.listErr
}

func (s *memoryMediaCleanupStore) MarkMediaCleanupComplete(_ context.Context, eventID string) error {
	if s.completeErr != nil {
		return s.completeErr
	}
	s.completed = append(s.completed, eventID)
	return nil
}

func (s *memoryMediaCleanupStore) MarkMediaCleanupRejected(_ context.Context, eventID string, _ string) error {
	s.rejected = append(s.rejected, eventID)
	return nil
}

func (s *memoryMediaCleanupStore) RecordMediaCleanupFailure(_ context.Context, eventID string, _ string) error {
	if s.failureErr != nil {
		return s.failureErr
	}
	s.failures = append(s.failures, eventID)
	return nil
}

func TestDispatchMediaCleanupCompletesValidTask(t *testing.T) {
	store := &memoryMediaCleanupStore{events: []models.OutboxEvent{{EventID: "event-1", Payload: []byte(`{"owner_id":"user-1","media_url":""}`)}}}
	dispatchMediaCleanup(context.Background(), store, nil)
	if len(store.completed) != 1 || store.completed[0] != "event-1" {
		t.Fatalf("expected task to be marked complete, got %v", store.completed)
	}
	if len(store.failures) != 0 {
		t.Fatalf("expected no failed tasks, got %v", store.failures)
	}
}

func TestDispatchMediaCleanupRecordsInvalidTaskForRetry(t *testing.T) {
	store := &memoryMediaCleanupStore{events: []models.OutboxEvent{{EventID: "event-2", Payload: []byte("{")}}}
	dispatchMediaCleanup(context.Background(), store, nil)
	if len(store.failures) != 1 || store.failures[0] != "event-2" {
		t.Fatalf("expected task failure to be recorded, got %v", store.failures)
	}
	if len(store.completed) != 0 {
		t.Fatalf("invalid task must not be marked complete: %v", store.completed)
	}
}

func TestDispatchMediaCleanupLogsStoreErrorsWithoutPanic(t *testing.T) {
	store := &memoryMediaCleanupStore{listErr: errors.New("database unavailable")}
	dispatchMediaCleanup(context.Background(), store, nil)
	if len(store.completed) != 0 || len(store.failures) != 0 {
		t.Fatalf("store read error should leave task state unchanged")
	}
}
