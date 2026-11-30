package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type postShareRepositoryFake struct {
	senderID    string
	recipientID string
	postID      string
	err         error
	existsErr   error
	postExists  bool
	existsCalls int
	calls       int
}

func (repository *postShareRepositoryFake) PostExists(_ context.Context, postID string) (bool, error) {
	repository.postID = postID
	repository.existsCalls++
	return repository.postExists, repository.existsErr
}

func (repository *postShareRepositoryFake) CreatePostShare(_ context.Context, senderID, recipientID, postID string) (string, error) {
	repository.senderID, repository.recipientID, repository.postID = senderID, recipientID, postID
	repository.calls++
	if repository.err != nil {
		return "", repository.err
	}
	return "message-1", nil
}

func TestPostSharePersistsReferenceAndReturnsMessageID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &postShareRepositoryFake{postExists: true}
	router := gin.New()
	router.POST("/internal/messages/share", NewPostShareController(repository).Create)
	request := httptest.NewRequest(http.MethodPost, "/internal/messages/share", strings.NewReader(
		`{"sender_id":"10000000-0000-4000-8000-000000000001","recipient_id":"10000000-0000-4000-8000-000000000002","post_id":"10000000-0000-4000-8000-000000000003"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	if repository.senderID != "10000000-0000-4000-8000-000000000001" ||
		repository.recipientID != "10000000-0000-4000-8000-000000000002" ||
		repository.postID != "10000000-0000-4000-8000-000000000003" {
		t.Fatalf("stored share (%q, %q, %q)", repository.senderID, repository.recipientID, repository.postID)
	}
	if repository.existsCalls != 1 {
		t.Fatalf("post existence checks = %d, want 1", repository.existsCalls)
	}
	if !strings.Contains(response.Body.String(), `"message_id":"message-1"`) {
		t.Fatalf("response must contain the persisted message ID: %s", response.Body.String())
	}
}

func TestPostShareValidatesRequestBeforePersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &postShareRepositoryFake{}
	router := gin.New()
	router.POST("/internal/messages/share", NewPostShareController(repository).Create)
	request := httptest.NewRequest(http.MethodPost, "/internal/messages/share", strings.NewReader(
		`{"sender_id":"10000000-0000-4000-8000-000000000001","recipient_id":"10000000-0000-4000-8000-000000000001","post_id":"10000000-0000-4000-8000-000000000003"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if repository.calls != 0 || repository.existsCalls != 0 {
		t.Fatal("invalid request must not be persisted")
	}
}

func TestPostShareRejectsInvalidIdentifiersAndUnknownPost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name       string
		body       string
		repository *postShareRepositoryFake
		wantStatus int
	}{
		{
			name:       "invalid UUID",
			body:       `{"sender_id":"sender","recipient_id":"10000000-0000-4000-8000-000000000002","post_id":"10000000-0000-4000-8000-000000000003"}`,
			repository: &postShareRepositoryFake{postExists: true},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "post does not exist",
			body:       `{"sender_id":"10000000-0000-4000-8000-000000000001","recipient_id":"10000000-0000-4000-8000-000000000002","post_id":"10000000-0000-4000-8000-000000000003"}`,
			repository: &postShareRepositoryFake{},
			wantStatus: http.StatusNotFound,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/internal/messages/share", NewPostShareController(test.repository).Create)
			request := httptest.NewRequest(http.MethodPost, "/internal/messages/share", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if test.repository.calls != 0 {
				t.Fatal("invalid or unknown post must not be persisted")
			}
		})
	}
}

func TestPostShareSurfacesPersistenceFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &postShareRepositoryFake{err: errors.New("database unavailable")}
	router := gin.New()
	router.POST("/internal/messages/share", NewPostShareController(repository).Create)
	request := httptest.NewRequest(http.MethodPost, "/internal/messages/share", strings.NewReader(
		`{"sender_id":"10000000-0000-4000-8000-000000000001","recipient_id":"10000000-0000-4000-8000-000000000002","post_id":"10000000-0000-4000-8000-000000000003"}`,
	))
	repository.postExists = true
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
}

func TestInternalServiceRequiredRejectsMissingAndInvalidCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/internal", InternalServiceRequired("service-secret"), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	for _, authorization := range []string{"", "Bearer wrong", "Basic service-secret"} {
		request := httptest.NewRequest(http.MethodPost, "/internal", nil)
		request.Header.Set("Authorization", authorization)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("authorization %q: status = %d, want %d", authorization, response.Code, http.StatusUnauthorized)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/internal", nil)
	request.Header.Set("Authorization", "Bearer service-secret")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("valid service token status = %d, want %d", response.Code, http.StatusNoContent)
	}
}
