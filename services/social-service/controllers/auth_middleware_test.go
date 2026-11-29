package controllers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/services"
)

type stubSessionValidator struct {
	userID string
	err    error
	got    string
}

func (s *stubSessionValidator) ValidateSession(_ context.Context, authorization string) (string, error) {
	s.got = authorization
	return s.userID, s.err
}

func TestAuthRequiredWithSessionValidationIgnoresClientXUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{err: services.ErrInvalidSession}

	router := gin.New()
	router.GET("/protected", controllers.AuthRequiredWithSessionValidation(validator), func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(controllers.ContextUserIDKey))
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("X-User-ID", "spoofed-user")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when only X-User-ID is supplied, got %d", rec.Code)
	}
}

func TestAuthRequiredWithSessionValidationUsesValidatedSessionUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{userID: "real-user-123"}

	router := gin.New()
	router.GET("/protected", controllers.AuthRequiredWithSessionValidation(validator), func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(controllers.ContextUserIDKey))
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer valid-jwt")
	req.Header.Set("X-User-ID", "spoofed-user")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Body.String() != "real-user-123" {
		t.Fatalf("expected validated user ID, got %q", rec.Body.String())
	}
	if validator.got != "Bearer valid-jwt" {
		t.Fatalf("unexpected authorization header passed to validator: %q", validator.got)
	}
}

func TestAuthRequiredWithSessionValidationReturns503WhenAuthUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{err: errors.New("connection refused")}

	router := gin.New()
	router.GET("/protected", controllers.AuthRequiredWithSessionValidation(validator), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer some-jwt")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when auth-service is unavailable, got %d", rec.Code)
	}
}
