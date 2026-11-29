package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/client"
	"github.com/meloop/moderation-service/controllers"
	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/routes"
	"github.com/meloop/moderation-service/services"
)

type testReportRepository struct {
	called bool
	role   string
	userID string
}

func (r *testReportRepository) List(_ context.Context, userID, role string, _ repositories.ReportFilter) ([]models.ReportListItem, error) {
	r.called, r.role, r.userID = true, role, userID
	return []models.ReportListItem{}, nil
}

func (r *testReportRepository) Detail(context.Context, string, string, string) (models.ReportDetail, error) {
	return models.ReportDetail{}, repositories.ErrReportNotFound
}

type testSessionValidator struct {
	session client.ValidatedSession
	err     error
}

func (v testSessionValidator) ValidateToken(context.Context, string) (client.ValidatedSession, error) {
	return v.session, v.err
}

func testRouter(repository *testReportRepository, validator controllers.SessionValidator) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	service := services.NewReportService(repository)
	routes.SetupRoutes(router, controllers.NewReportController(service), validator)
	return router
}

func TestListRequiresModeratorOrAdminAndUsesValidatedIdentity(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		role       string
		wantStatus int
		wantCalled bool
	}{
		{name: "moderator", role: "moderador", wantStatus: http.StatusOK, wantCalled: true},
		{name: "admin", role: "admin", wantStatus: http.StatusOK, wantCalled: true},
		{name: "regular user", role: "usuario", wantStatus: http.StatusForbidden},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repository := &testReportRepository{}
			router := testRouter(repository, testSessionValidator{
				session: client.ValidatedSession{UserID: "validated-user", Role: testCase.role},
			})
			request := httptest.NewRequest(http.MethodGet, "/v1/moderation/reports?status=pendiente", nil)
			request.Header.Set("Authorization", "Bearer valid-session")
			request.Header.Set("X-User-ID", "spoofed-user")
			request.Header.Set("X-User-Role", "admin")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, testCase.wantStatus, response.Body.String())
			}
			if repository.called != testCase.wantCalled {
				t.Fatalf("repository called = %t, want %t", repository.called, testCase.wantCalled)
			}
			if testCase.wantCalled && (repository.userID != "validated-user" || repository.role != testCase.role) {
				t.Fatalf("repository scope = (%q, %q)", repository.userID, repository.role)
			}
		})
	}
}

func TestListRejectsInvalidSortAndCursor(t *testing.T) {
	for _, path := range []string{
		"/v1/moderation/reports?sort=created_desc",
		"/v1/moderation/reports?cursor=invalid",
	} {
		repository := &testReportRepository{}
		router := testRouter(repository, testSessionValidator{
			session: client.ValidatedSession{UserID: "moderator", Role: "moderador"},
		})
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer valid-session")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d, want %d", path, response.Code, http.StatusBadRequest)
		}
		if repository.called {
			t.Errorf("%s reached the repository", path)
		}
	}
}
