package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/meloop/services/common/authz"
)

type feedControllerRepositoryStub struct {
	userID string
}

func (repo *feedControllerRepositoryStub) ListCandidates(_ context.Context, userID string, _ []string) ([]repositories.FeedCandidate, error) {
	repo.userID = userID
	return []repositories.FeedCandidate{}, nil
}

func (*feedControllerRepositoryStub) GetPostsByIDs(context.Context, string, []string) ([]repositories.Post, error) {
	return []repositories.Post{}, nil
}

func (*feedControllerRepositoryStub) ExcludeBlockedAuthors(_ context.Context, _ string, authorIDs []string) ([]string, error) {
	return authorIDs, nil
}

type feedControllerSnapshotStoreFailure struct{}

func (feedControllerSnapshotStoreFailure) Get(context.Context, string) (models.FeedSnapshot, error) {
	return models.FeedSnapshot{}, errors.New("Redis unavailable")
}

func (feedControllerSnapshotStoreFailure) Set(context.Context, string, models.FeedSnapshot, time.Duration) error {
	return errors.New("Redis unavailable")
}

func TestFeedControllerUsesAuthenticatedContextIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &feedControllerRepositoryStub{}
	service := services.NewFeedService(repo, nil, nil, nil)
	controller := NewFeedController(service, time.Second)
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Set(authz.ContextUserIDKey, "authenticated-user")
		ctx.Next()
	})
	router.GET("/v1/feed", controller.GetMainFeed)
	request := httptest.NewRequest(http.MethodGet, "/v1/feed", nil)
	request.Header.Set("X-User-ID", "spoofed-user")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if repo.userID != "authenticated-user" {
		t.Fatalf("feed user ID = %q, want authenticated context identity", repo.userID)
	}
}

func TestFeedControllerReturnsServiceUnavailableWhenSharedSnapshotStoreFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := services.NewFeedService(
		&feedControllerRepositoryStub{},
		feedControllerSnapshotStoreFailure{},
		nil,
		nil,
	)
	controller := NewFeedController(service, time.Second)
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Set(authz.ContextUserIDKey, "authenticated-user")
		ctx.Next()
	})
	router.GET("/v1/feed", controller.GetMainFeed)
	request := httptest.NewRequest(http.MethodGet, "/v1/feed", nil)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}

func TestFeedControllerRejectsMissingAuthenticatedContextIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := NewFeedController(nil, time.Second)
	router := gin.New()
	router.GET("/v1/feed", controller.GetMainFeed)
	request := httptest.NewRequest(http.MethodGet, "/v1/feed", nil)
	request.Header.Set("Authorization", "Bearer valid-session")
	request.Header.Set("X-User-ID", "user-42")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}
