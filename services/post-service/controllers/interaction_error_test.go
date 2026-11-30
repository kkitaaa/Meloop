package controllers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

func TestMissingPostInteractionReturnsNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	writeInteractionError(context, errors.Join(errors.New("lookup failed"), repositories.ErrPostNotFound))

	var response struct {
		Success bool `json:"success"`
		Error   struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode interaction error response: %v", err)
	}
	if recorder.Code != http.StatusNotFound || response.Success || response.Error.Code != "NOT_FOUND" {
		t.Fatalf("response status=%d body=%s, want 404 with NOT_FOUND", recorder.Code, recorder.Body.String())
	}
}

func TestSaveAndUnsaveMapRepositoryErrorsToHTTPStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name       string
		method     string
		authorErr  error
		saveErr    error
		unsaveErr  error
		wantStatus int
		wantCode   string
	}{
		{name: "save succeeds", method: http.MethodPost, wantStatus: http.StatusOK},
		{name: "save missing post", method: http.MethodPost, authorErr: sql.ErrNoRows, wantStatus: http.StatusNotFound, wantCode: "NOT_FOUND"},
		{name: "save database failure", method: http.MethodPost, saveErr: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError},
		{name: "unsave succeeds", method: http.MethodDelete, wantStatus: http.StatusOK},
		{name: "unsave missing post", method: http.MethodDelete, authorErr: sql.ErrNoRows, wantStatus: http.StatusNotFound, wantCode: "NOT_FOUND"},
		{name: "unsave database failure", method: http.MethodDelete, unsaveErr: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &controllerPostRepositoryFake{
				authorErr: test.authorErr,
				saveErr:   test.saveErr,
				unsaveErr: test.unsaveErr,
			}
			service := services.NewPostService(repo)
			service.SetBlockedUsersProvider(testBlockedUsers{})
			controller := NewInteractionController(service)
			router := gin.New()
			router.Handle(test.method, "/posts/:id/save", func(c *gin.Context) {
				c.Set("userID", "reader-1")
				if test.method == http.MethodPost {
					controller.SavePost(c)
				} else {
					controller.UnsavePost(c)
				}
			})

			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(test.method, "/posts/post-1/save", nil))
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
			if test.wantCode != "" {
				var response struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatalf("decode error response: %v", err)
				}
				if response.Error.Code != test.wantCode {
					t.Fatalf("error code = %q, want %q; body=%s", response.Error.Code, test.wantCode, recorder.Body.String())
				}
			}
		})
	}
}
