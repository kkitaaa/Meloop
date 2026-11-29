package controllers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

func TestUnsavePostMapsMissingRecordsAndRepositoryFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{name: "publication missing", err: repositories.ErrPostNotFound, wantStatus: http.StatusNotFound, wantBody: "Publicación no encontrada"},
		{name: "save missing", err: repositories.ErrSavedPostNotFound, wantStatus: http.StatusNotFound, wantBody: "La publicación no está guardada"},
		{name: "repository failure", err: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError, wantBody: "no se pudo quitar la publicación"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &controllerPostRepositoryFake{unsaveErr: test.err}
			controller := NewInteractionController(services.NewPostService(repository))
			router := gin.New()
			router.DELETE("/v1/me/saved/:id", func(c *gin.Context) {
				c.Set("userID", "reader-1")
				controller.UnsavePost(c)
			})
			response := httptest.NewRecorder()

			router.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/v1/me/saved/post-1", nil))

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("response %q does not contain %q", response.Body.String(), test.wantBody)
			}
		})
	}
}
