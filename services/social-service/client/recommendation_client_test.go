package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFriendRecommendationClientParsesMLResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/recommendations/friends/user-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("limit") != "10" {
			t.Errorf("limit = %s", r.URL.Query().Get("limit"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Recommendations-Source", "ml")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"user_id":"user-1","recommendations":[{"item_id":"u2","score":0.73,"reason":"Ambos escuchan a Radiohead"}],"model":"profile_compatibility","calculated_at":"2026-11-28T10:00:00Z","from_backup":false}`))
	}))
	defer server.Close()

	result, err := NewFriendRecommendationClient(server.URL).GetFriendRecommendations(context.Background(), "user-1", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Source != FriendRecommendationSourceML {
		t.Fatalf("source = %s", result.Source)
	}
	if len(result.Recommendations) != 1 || result.Recommendations[0].UserID != "u2" {
		t.Fatalf("recommendations = %+v", result.Recommendations)
	}
	if !result.GeneratedAt.Equal(time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("generated_at = %s", result.GeneratedAt)
	}
}

func TestFriendRecommendationClientMapsFallbackResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Recommendations-Source", "backup")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"user_id":"user-1","recommendations":[{"item_id":"u3","score":0.2,"reason":"respaldo"}],"model":"profile_compatibility","calculated_at":"2026-11-27T09:00:00Z","from_backup":true}`))
	}))
	defer server.Close()

	result, err := NewFriendRecommendationClient(server.URL).GetFriendRecommendations(context.Background(), "user-1", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Source != FriendRecommendationSourceFallback {
		t.Fatalf("source = %s", result.Source)
	}
}

func TestFriendRecommendationClientRejectsInvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"user_id":"otro","recommendations":[]}`))
	}))
	defer server.Close()

	_, err := NewFriendRecommendationClient(server.URL).GetFriendRecommendations(context.Background(), "user-1", 10)
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestFriendRecommendationClientRejectsUnknownSource(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Recommendations-Source", "desconocido")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"user_id":"user-1","recommendations":[]}`))
	}))
	defer server.Close()

	_, err := NewFriendRecommendationClient(server.URL).GetFriendRecommendations(context.Background(), "user-1", 10)
	if !errors.Is(err, ErrInvalidRecommendationResponse) {
		t.Fatalf("expected invalid response error, got %v", err)
	}
}

func TestFriendRecommendationClientRejectsLimitAboveContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("server should not be called for an invalid limit")
	}))
	defer server.Close()

	_, err := NewFriendRecommendationClient(server.URL).GetFriendRecommendations(context.Background(), "user-1", 51)
	if !errors.Is(err, ErrInvalidRecommendationLimit) {
		t.Fatalf("expected invalid limit error, got %v", err)
	}
}

func TestFriendRecommendationClientUsesExplicitTimeout(t *testing.T) {
	concrete, ok := NewFriendRecommendationClient("http://recommendation-service:8087").(*httpFriendRecommendationClient)
	if !ok {
		t.Fatal("unexpected client implementation")
	}
	if concrete.httpClient.Timeout != 12*time.Second {
		t.Fatalf("timeout = %s, want 12s", concrete.httpClient.Timeout)
	}
}
