package tests

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/client"
	"github.com/meloop/moderation-service/controllers"
	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/routes"
	"github.com/meloop/moderation-service/services"
	"github.com/stretchr/testify/require"
)

// flowRepository is a deterministic in-memory stand-in for the database. It
// exercises the service/controller contract without requiring PostgreSQL.
type flowRepository struct {
	mu       sync.Mutex
	status   string
	assignee string
	owner    string
	sanction string
	actions  []models.ModerationAction
	history  []models.StatusChange
	reported map[string]bool
}

func init() { gin.SetMode(gin.TestMode) }

func newFlowRepository() *flowRepository {
	return &flowRepository{status: "pendiente", owner: "content-owner", reported: make(map[string]bool)}
}

func (r *flowRepository) Create(_ context.Context, _, targetType, targetID, _, _ string) (models.ReportStatusResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := targetType + ":" + targetID
	if r.reported[key] {
		return models.ReportStatusResult{}, repositories.ErrDuplicateReport
	}
	r.reported[key] = true
	return models.ReportStatusResult{ID: "report-created", Status: "pendiente"}, nil
}

func (r *flowRepository) List(context.Context, string, string, repositories.ReportFilter) ([]models.ReportListItem, error) {
	return []models.ReportListItem{{ID: "report-1", Status: r.status}}, nil
}

func (r *flowRepository) Detail(context.Context, string, string, string) (models.ReportDetail, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return models.ReportDetail{ID: "report-1", Status: r.status, StatusHistory: append([]models.StatusChange(nil), r.history...)}, nil
}

func (r *flowRepository) UpdateStatus(_ context.Context, reportID, actor, status, note, resolution string) (models.ReportStatusResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if status == "en_revision" {
		if actor == r.owner {
			return models.ReportStatusResult{}, repositories.ErrConflictOfInterest
		}
		if r.status != "pendiente" || r.assignee != "" {
			return models.ReportStatusResult{}, repositories.ErrAlreadyAssigned
		}
		r.status, r.assignee = status, actor
	} else if status == "resuelto" {
		if actor == r.owner {
			return models.ReportStatusResult{}, repositories.ErrConflictOfInterest
		}
		if r.assignee != actor {
			return models.ReportStatusResult{}, repositories.ErrNotAssignedModerator
		}
		if note == "" || (resolution != "accion_aplicada" && resolution != "descartado") {
			return models.ReportStatusResult{}, repositories.ErrResolutionRequired
		}
		r.status = status
	} else {
		return models.ReportStatusResult{}, repositories.ErrInvalidTransition
	}
	r.history = append(r.history, models.StatusChange{Status: status, Note: note})
	return models.ReportStatusResult{ID: reportID, Status: status}, nil
}

func (r *flowRepository) ActionTarget(_ context.Context, reportID, moderator, action string, days int) (string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.assignee != moderator || r.status != "en_revision" {
		return "", "", repositories.ErrNotAssignedModerator
	}
	if moderator == r.owner {
		return "", "", repositories.ErrConflictOfInterest
	}
	if action != "warn_user" && action != "restrict_user" {
		return "", "", repositories.ErrInvalidModerationAction
	}
	level := "warning"
	if action == "restrict_user" && days > 0 {
		level = "temp_restriction"
	}
	if r.sanction == "temp_restriction" && level == "warning" {
		return "", "", repositories.ErrSanctionTooLow
	}
	return "user", "reported-user", nil
}

func (r *flowRepository) RecordAction(_ context.Context, reportID, moderator, action, reason, note string, _ int, resolve bool, targetType, targetID string) (models.ModerationAction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item := models.ModerationAction{ID: "action-1", ReportID: reportID, ModeratorID: moderator, Action: action, TargetType: targetType, TargetID: targetID, Reason: reason}
	r.actions = append(r.actions, item)
	if action == "warn_user" {
		r.sanction = "warning"
	} else {
		r.sanction = "temp_restriction"
	}
	if resolve {
		r.status = "resuelto"
		r.history = append(r.history, models.StatusChange{Status: "resuelto", Note: note})
	}
	return item, nil
}

type effectStub struct {
	err    error
	called int
}

func (e *effectStub) Apply(context.Context, string, string, string, int, string) error {
	e.called++
	return e.err
}

type sessionStub struct{ user, role string }

func (s sessionStub) ValidateToken(context.Context, string) (client.ValidatedSession, error) {
	return client.ValidatedSession{UserID: s.user, Role: s.role}, nil
}

func flowRouter(repo *flowRepository, effects services.ActionEffects, user, role string) *gin.Engine {
	router := gin.New()
	service := services.NewReportActionService(repo, repo, effects)
	sanctions := services.NewSanctionService(repositories.NewSanctionRepository(nil), time.Hour)
	submission := controllers.NewReportSubmissionController(services.NewReportCreationService(repo))
	routes.SetupRoutes(router, controllers.NewReportController(service), sessionStub{user: user, role: role}, submission, controllers.NewSanctionController(sanctions, ""))
	return router
}

func request(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func TestModerationLifecycleRecordsActionResolutionHistoryAndSanction(t *testing.T) {
	repo, effects := newFlowRepository(), &effectStub{}
	router := flowRouter(repo, effects, "moderator-1", "moderador")
	require.Equal(t, http.StatusOK, request(router, http.MethodPatch, "/v1/moderation/reports/report-1/status", `{"status":"en_revision","note":"revisando"}`).Code)
	require.Equal(t, http.StatusCreated, request(router, http.MethodPost, "/v1/moderation/reports/report-1/actions", `{"action":"restrict_user","reason":"spam","note":"restricción aplicada","duration_days":3,"resolve":true}`).Code)
	detail := request(router, http.MethodGet, "/v1/moderation/reports/report-1", "")
	require.Equal(t, http.StatusOK, detail.Code)
	require.Contains(t, detail.Body.String(), `"status":"resuelto"`)
	require.Contains(t, detail.Body.String(), `"status":"en_revision"`)
	require.Contains(t, detail.Body.String(), `"status":"resuelto"`)
	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Len(t, repo.actions, 1)
	require.Equal(t, "temp_restriction", repo.sanction)
	require.Len(t, repo.history, 2)
}

func TestRN14OwnerCannotTakeOrResolveReport(t *testing.T) {
	repo := newFlowRepository()
	router := flowRouter(repo, &effectStub{}, repo.owner, "moderador")
	take := request(router, http.MethodPatch, "/v1/moderation/reports/report-1/status", `{"status":"en_revision"}`)
	require.Equal(t, http.StatusForbidden, take.Code)
	repo.status, repo.assignee = "en_revision", repo.owner
	resolve := request(router, http.MethodPatch, "/v1/moderation/reports/report-1/status", `{"status":"resuelto","note":"fin","resolution":"descartado"}`)
	require.Equal(t, http.StatusForbidden, resolve.Code)
}

func TestRN13LowerSanctionRejectedAndSuggestedLevelAccepted(t *testing.T) {
	repo := newFlowRepository()
	repo.status, repo.assignee, repo.sanction = "en_revision", "moderator-1", "temp_restriction"
	effects := &effectStub{}
	router := flowRouter(repo, effects, "moderator-1", "moderador")
	weak := request(router, http.MethodPost, "/v1/moderation/reports/report-1/actions", `{"action":"warn_user","reason":"reincidencia"}`)
	require.Equal(t, 422, weak.Code)
	require.Equal(t, 0, effects.called)
	accepted := request(router, http.MethodPost, "/v1/moderation/reports/report-1/actions", `{"action":"restrict_user","reason":"reincidencia","duration_days":2}`)
	require.Equal(t, http.StatusCreated, accepted.Code)
}

func TestRegularUserIsForbiddenOnEveryModerationEndpoint(t *testing.T) {
	router := flowRouter(newFlowRepository(), &effectStub{}, "ordinary-user", "usuario")
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/moderation/reports", ""},
		{http.MethodGet, "/v1/moderation/reports/report-1", ""},
		{http.MethodPatch, "/v1/moderation/reports/report-1/status", `{"status":"en_revision"}`},
		{http.MethodPost, "/v1/moderation/reports/report-1/actions", `{"action":"warn_user","reason":"spam"}`},
		{http.MethodGet, "/v1/moderation/users/user-1/sanctions", ""},
		{http.MethodGet, "/v1/moderation/users/user-1/suggested-sanction", ""},
		{http.MethodPost, "/v1/moderation/users/user-1/sanctions", `{"level":"warning","reason":"spam"}`},
	} {
		require.Equal(t, http.StatusForbidden, request(router, tc.method, tc.path, tc.body).Code, tc.method+" "+tc.path)
	}
}

func TestDuplicateReportReturnsConflict(t *testing.T) {
	router := flowRouter(newFlowRepository(), &effectStub{}, "user-1", "usuario")
	body := `{"target_type":"post","target_id":"post-1","reason":"spam","detail":"contenido no deseado"}`
	first := request(router, http.MethodPost, "/v1/reports", body)
	require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
	second := request(router, http.MethodPost, "/v1/reports", body)
	require.Equal(t, http.StatusConflict, second.Code, second.Body.String())
	require.Contains(t, second.Body.String(), "DUPLICATE_REPORT")
}

func TestConcurrentModeratorsOnlyOneCanTakeReport(t *testing.T) {
	repo := newFlowRepository()
	start := make(chan struct{})
	statuses := make(chan int, 2)
	for _, moderator := range []string{"moderator-1", "moderator-2"} {
		go func(id string) {
			<-start
			statuses <- request(flowRouter(repo, &effectStub{}, id, "moderador"), http.MethodPatch, "/v1/moderation/reports/report-1/status", `{"status":"en_revision"}`).Code
		}(moderator)
	}
	close(start)
	a, b := <-statuses, <-statuses
	require.Contains(t, []int{a, b}, http.StatusOK)
	require.Contains(t, []int{a, b}, http.StatusConflict)
}

func TestDestinationFailureDoesNotRecordAction(t *testing.T) {
	repo := newFlowRepository()
	repo.status, repo.assignee = "en_revision", "moderator-1"
	effects := &effectStub{err: errors.New("post-service unavailable")}
	router := flowRouter(repo, effects, "moderator-1", "moderador")
	response := request(router, http.MethodPost, "/v1/moderation/reports/report-1/actions", `{"action":"warn_user","reason":"spam"}`)
	require.Equal(t, http.StatusBadGateway, response.Code)
	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Empty(t, repo.actions)
}

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type escalationFake struct {
	reports []struct {
		id        string
		createdAt time.Time
	}
	escalated []string
	cutoff    time.Time
}

func (r *escalationFake) EscalateOverdue(_ context.Context, cutoff, _ time.Time) ([]models.EscalatedReport, error) {
	r.cutoff = cutoff
	result := make([]models.EscalatedReport, 0)
	for _, report := range r.reports {
		if report.createdAt.Before(cutoff) {
			r.escalated = append(r.escalated, report.id)
			result = append(result, models.EscalatedReport{ID: report.id})
		}
	}
	return result, nil
}

type publishFake struct{}

func (publishFake) PublishReportEscalated(context.Context, models.EscalatedReport) error { return nil }

func TestRN01Escalates49HourReportButNot47HourReport(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	repo := &escalationFake{reports: []struct {
		id        string
		createdAt time.Time
	}{
		{id: "49h", createdAt: now.Add(-49 * time.Hour)},
		{id: "47h", createdAt: now.Add(-47 * time.Hour)},
	}}
	service := services.NewReportEscalationService(repo, publishFake{}, fakeClock{now})
	require.NoError(t, service.RunCycle(context.Background()))
	require.Equal(t, now.Add(-48*time.Hour), repo.cutoff)
	require.Equal(t, []string{"49h"}, repo.escalated)
}
