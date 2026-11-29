package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/user-service/services"
)

type stubSessionValidator struct {
	userID        string
	err           error
	authorization string
}

func (s *stubSessionValidator) ValidateSession(_ context.Context, authorization string) (string, error) {
	s.authorization = authorization
	return s.userID, s.err
}

func TestAuthRequiredWithSessionValidationIgnoresForwardedUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{userID: "verified-user"}
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(validator))
	router.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(ContextUserIDKey))
	})

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer valid-session")
	request.Header.Set("X-User-ID", "spoofed-user")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK || response.Body.String() != "verified-user" {
		t.Fatalf("response = %d %q, want 200 verified-user", response.Code, response.Body.String())
	}
	if validator.authorization != "Bearer valid-session" {
		t.Fatalf("validator received authorization %q", validator.authorization)
	}
}

func TestAuthRequiredWithSessionValidationRejectsInvalidSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{err: services.ErrInvalidSession}
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(validator))
	router.GET("/", func(c *gin.Context) {
		t.Fatal("protected handler ran for invalid session")
	})

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer expired-session")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestAuthRequiredWithSessionValidationReportsAuthServiceFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := &stubSessionValidator{err: errors.New("connection failed")}
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(validator))
	router.GET("/", func(c *gin.Context) {
		t.Fatal("protected handler ran while auth service was unavailable")
	})

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer valid-session")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", response.Code)
	}
}

type stubRoleProvider struct {
	role string
	err  error
}

func (s *stubRoleProvider) GetRoleByID(_ context.Context, _ string) (string, error) {
	return s.role, s.err
}

func TestAdminRequiredWithRoleProviderAllowsAdminWithoutRoleHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(&stubSessionValidator{userID: "admin-1"}))
	router.Use(AdminRequiredWithRoleProvider(&stubRoleProvider{role: "administrador"}))
	router.GET("/admin", func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(ContextUserRoleKey))
	})

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer valid-admin")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || rec.Body.String() != "administrador" {
		t.Fatalf("got %d %q, want 200 administrador", rec.Code, rec.Body.String())
	}
}

func TestAdminRequiredWithRoleProviderIgnoresSpoofedAdminHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(&stubSessionValidator{userID: "user-1"}))
	router.Use(AdminRequiredWithRoleProvider(&stubRoleProvider{role: "usuario"}))
	router.GET("/admin", func(c *gin.Context) {
		t.Fatal("handler must not execute for regular user")
	})

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer valid-user")
	req.Header.Set("X-User-Role", "admin")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", rec.Code)
	}
}

func TestAdminRequiredWithRoleProviderReturns503OnDBError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AuthRequiredWithSessionValidation(&stubSessionValidator{userID: "admin-1"}))
	router.Use(AdminRequiredWithRoleProvider(&stubRoleProvider{err: errors.New("db down")}))
	router.GET("/admin", func(c *gin.Context) {
		t.Fatal("handler must not execute when role lookup fails")
	})

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer valid-admin")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", rec.Code)
	}
}
