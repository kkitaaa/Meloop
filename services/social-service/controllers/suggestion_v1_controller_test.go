package controllers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/routes"
	"github.com/meloop/social-service/services"
	"github.com/stretchr/testify/require"
)

type mockSuggestionV1Service struct {
	getSuggestionsFunc func(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error)
	calls              int
	lastUserID         string
	lastLimit          int
}

func (m *mockSuggestionV1Service) GetSuggestions(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error) {
	m.calls++
	m.lastUserID = userID
	m.lastLimit = limit
	if m.getSuggestionsFunc != nil {
		return m.getSuggestionsFunc(ctx, userID, limit)
	}
	return &models.SuggestionV1Response{
		Suggestions: []models.SuggestionV1{},
		Meta:        models.SuggestionV1Meta{Source: models.SuggestionV1SourceML, GeneratedAt: "2026-11-28T00:00:00Z"},
	}, nil
}

func setupSuggestionV1Router(service services.SuggestionV1Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	legacyController := controllers.NewFriendshipController(&mockFriendshipService{})
	routes.SetupRoutes(router, legacyController, testSessionValidator{}, controllers.NewSuggestionV1Controller(service))
	return router
}

func decodeJSONObject(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &object))
	return object
}

func requireExactKeys(t *testing.T, object map[string]json.RawMessage, expected ...string) {
	t.Helper()
	require.Len(t, object, len(expected))
	for _, key := range expected {
		require.Contains(t, object, key)
	}
}

func TestSuggestionV1RouteUsesValidatedSessionAndExactContract(t *testing.T) {
	emptyReason := models.SuggestionV1EmptyNotEnoughCandidates
	mockService := &mockSuggestionV1Service{
		getSuggestionsFunc: func(_ context.Context, _ string, _ int) (*models.SuggestionV1Response, error) {
			return &models.SuggestionV1Response{
				Suggestions: []models.SuggestionV1{{
					User: models.SuggestionV1User{
						ID:        "candidate-1",
						Username:  "candidate",
						AvatarURL: "https://cdn.test/avatar.png",
					},
					Compatibility: 42,
					Reason: models.SuggestionV1Reason{
						Type:  models.SuggestionV1ReasonSharedArtists,
						Text:  "Ambos escuchan a Radiohead",
						Items: []string{"Radiohead"},
					},
				}},
				Meta: models.SuggestionV1Meta{
					Source:      models.SuggestionV1SourceML,
					GeneratedAt: "2026-11-28T00:00:00Z",
					EmptyReason: &emptyReason,
				},
			}, nil
		},
	}
	router := setupSuggestionV1Router(mockService)

	request := httptest.NewRequest(http.MethodGet, "/v1/social/suggestions?limit=10", nil)
	setTestSession(request, "authenticated-user")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, 1, mockService.calls)
	require.Equal(t, "authenticated-user", mockService.lastUserID)
	require.Equal(t, 10, mockService.lastLimit)

	body := decodeJSONObject(t, response.Body.Bytes())
	requireExactKeys(t, body, "suggestions", "meta")
	var suggestions []json.RawMessage
	require.NoError(t, json.Unmarshal(body["suggestions"], &suggestions))
	require.Len(t, suggestions, 1)
	requireExactKeys(t, decodeJSONObject(t, suggestions[0]), "user", "compatibility", "reason")

	user := decodeJSONObject(t, mustRawField(t, suggestions[0], "user"))
	requireExactKeys(t, user, "id", "username", "avatar_url")
	reason := decodeJSONObject(t, mustRawField(t, suggestions[0], "reason"))
	requireExactKeys(t, reason, "type", "text", "items")
	requireExactKeys(t, decodeJSONObject(t, body["meta"]), "source", "generated_at", "empty_reason")
}

func mustRawField(t *testing.T, raw json.RawMessage, key string) json.RawMessage {
	t.Helper()
	object := decodeJSONObject(t, raw)
	value, ok := object[key]
	require.True(t, ok, "campo %s ausente", key)
	return value
}

func TestSuggestionV1RouteLimitValidation(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantLimit  int
		wantCalls  int
	}{
		{name: "default", query: "", wantStatus: http.StatusOK, wantLimit: controllers.DefaultSuggestionV1Limit, wantCalls: 1},
		{name: "valido", query: "?limit=25", wantStatus: http.StatusOK, wantLimit: 25, wantCalls: 1},
		{name: "maximo", query: "?limit=50", wantStatus: http.StatusOK, wantLimit: 50, wantCalls: 1},
		{name: "vacio", query: "?limit=", wantStatus: http.StatusBadRequest, wantCalls: 0},
		{name: "no numerico", query: "?limit=abc", wantStatus: http.StatusBadRequest, wantCalls: 0},
		{name: "cero", query: "?limit=0", wantStatus: http.StatusBadRequest, wantCalls: 0},
		{name: "negativo", query: "?limit=-1", wantStatus: http.StatusBadRequest, wantCalls: 0},
		{name: "excede maximo", query: "?limit=51", wantStatus: http.StatusBadRequest, wantCalls: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockService := &mockSuggestionV1Service{}
			router := setupSuggestionV1Router(mockService)

			request := httptest.NewRequest(http.MethodGet, "/v1/social/suggestions"+test.query, nil)
			setTestSession(request, "authenticated-user")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			require.Equal(t, test.wantStatus, response.Code)
			require.Equal(t, test.wantCalls, mockService.calls)
			if test.wantCalls > 0 {
				require.Equal(t, test.wantLimit, mockService.lastLimit)
			}
		})
	}
}

func TestSuggestionV1RouteRejectsUnauthenticatedRequest(t *testing.T) {
	mockService := &mockSuggestionV1Service{}
	router := setupSuggestionV1Router(mockService)

	request := httptest.NewRequest(http.MethodGet, "/v1/social/suggestions?limit=10", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusUnauthorized, response.Code)
	require.Equal(t, 0, mockService.calls)
}

func TestSuggestionV1RouteDoesNotTreatCommunicationErrorAsEmptyState(t *testing.T) {
	mockService := &mockSuggestionV1Service{
		getSuggestionsFunc: func(context.Context, string, int) (*models.SuggestionV1Response, error) {
			return nil, errors.New("recommendation-service unavailable")
		},
	}
	router := setupSuggestionV1Router(mockService)

	request := httptest.NewRequest(http.MethodGet, "/v1/social/suggestions", nil)
	setTestSession(request, "authenticated-user")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.Equal(t, 1, mockService.calls)
	require.NotContains(t, response.Body.String(), models.SuggestionV1EmptyNotEnoughCandidates)
	require.NotContains(t, response.Body.String(), models.SuggestionV1EmptyNoMusicPreferences)
}

func TestLegacySuggestionRoutesKeepSuccessResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	legacyService := &mockFriendshipService{
		getFriendSuggestionsFunc: func(context.Context, string) ([]models.FriendSuggestion, error) {
			return []models.FriendSuggestion{}, nil
		},
	}
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewFriendshipController(legacyService), testSessionValidator{})

	for _, path := range []string{"/friends/suggestions", "/friends/recommendations", "/suggestions"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		setTestSession(request, "authenticated-user")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)

		require.Equal(t, http.StatusOK, response.Code, path)
		object := decodeJSONObject(t, response.Body.Bytes())
		require.Contains(t, object, "success")
		require.Contains(t, object, "data")
	}
}
