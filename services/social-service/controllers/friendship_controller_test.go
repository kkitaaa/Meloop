package controllers_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/client"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/routes"
	"github.com/meloop/social-service/services"
)

type testSessionValidator struct{}

func (testSessionValidator) ValidateToken(_ context.Context, token string) (string, error) {
	if token == "invalid" {
		return "", client.ErrInvalidSession
	}
	const prefix = "test-session:"
	if strings.HasPrefix(token, prefix) {
		val := strings.TrimPrefix(token, prefix)
		if val == "" {
			return "", client.ErrInvalidSession
		}
		return val, nil
	}
	return token, nil
}

func setAuthenticatedUser(request *http.Request, userID string) {
	request.Header.Set("Authorization", "Bearer "+userID)
}

func setTestSession(request *http.Request, userID string) {
	request.Header.Set("Authorization", "Bearer test-session:"+userID)
}

type mockFriendshipService struct {
	sendRequestFunc            func(ctx context.Context, senderID, receiverID string) (*models.FriendRequest, error)
	receivedRequestsFunc       func(ctx context.Context, userID string) ([]models.FriendRequest, error)
	sentRequestsFunc           func(ctx context.Context, userID string) ([]models.FriendRequest, error)
	acceptRequestFunc          func(ctx context.Context, requestID string, receiverID string) (*models.FriendRequest, error)
	rejectRequestFunc          func(ctx context.Context, requestID string, receiverID string) (*models.FriendRequest, error)
	cancelRequestFunc          func(ctx context.Context, requestID string, senderID string) (*models.FriendRequest, error)
	listFriendsFunc            func(ctx context.Context, userID string, limit int, query string, cursor *models.FriendCursor) (models.FriendPage, error)
	removeFriendFunc           func(ctx context.Context, userID, targetID string) error
	getFriendProfileFunc       func(ctx context.Context, userID, friendID string) (*models.FriendProfile, error)
	validateFriendshipFunc     func(ctx context.Context, userID, friendID string) error
	getMutualFriendsFunc       func(ctx context.Context, userID, targetID string, limit int, cursor string) (*models.MutualFriendsResponse, error)
	blockUserFunc              func(ctx context.Context, blockerID, blockedID string) error
	unblockUserFunc            func(ctx context.Context, blockerID, blockedID string) error
	getFriendsCountFunc        func(ctx context.Context, userID string) (int, error)
	validateInteractionFunc    func(ctx context.Context, user1ID, user2ID string) error
	getFriendSuggestionsFunc   func(ctx context.Context, userID string) ([]models.FriendSuggestion, error)
	excludeBlockedFunc         func(ctx context.Context, userID string, candidateIDs []string) ([]string, error)
	getBlockedCandidateIDsFunc func(ctx context.Context, userID string, candidateIDs []string) ([]string, error)
	listBlockedFunc            func(ctx context.Context, owner string, limit int, cursor *models.BlockCursor) (models.BlockPage, error)
}

func (m *mockFriendshipService) ListBlocked(ctx context.Context, owner string, limit int, cursor *models.BlockCursor) (models.BlockPage, error) {
	if m.listBlockedFunc != nil {
		return m.listBlockedFunc(ctx, owner, limit, cursor)
	}
	return models.BlockPage{}, nil
}

type fakeAvatarResolver struct {
	urls map[string]string
	err  error
	keys []string
}

func (r *fakeAvatarResolver) ResolveProfileImageURLs(_ context.Context, objectKeys []string) (map[string]string, error) {
	r.keys = append([]string(nil), objectKeys...)
	return r.urls, r.err
}

func (m *mockFriendshipService) GetFriendSuggestions(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
	if m.getFriendSuggestionsFunc != nil {
		return m.getFriendSuggestionsFunc(ctx, userID)
	}
	return []models.FriendSuggestion{
		{
			IDUsuario:     "user-sugg-1",
			Username:      "suggested_user",
			MatchScore:    75,
			MutualFriends: 2,
			Motivo:        "Ambos escuchan a The Strokes",
		},
	}, nil
}

func (m *mockFriendshipService) GetMutualFriends(ctx context.Context, userID, targetID string, limit int, cursor string) (*models.MutualFriendsResponse, error) {
	if m.getMutualFriendsFunc != nil {
		return m.getMutualFriendsFunc(ctx, userID, targetID, limit, cursor)
	}
	return &models.MutualFriendsResponse{Friends: []models.MutualFriend{}}, nil
}

func (m *mockFriendshipService) ExcludeBlocked(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
	if m.excludeBlockedFunc != nil {
		return m.excludeBlockedFunc(ctx, userID, candidateIDs)
	}
	return candidateIDs, nil
}

func (m *mockFriendshipService) GetBlockedCandidateIDs(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
	if m.getBlockedCandidateIDsFunc != nil {
		return m.getBlockedCandidateIDsFunc(ctx, userID, candidateIDs)
	}
	return []string{}, nil
}

func (m *mockFriendshipService) SendRequest(ctx context.Context, senderID, receiverID string) (*models.FriendRequest, error) {
	if m.sendRequestFunc != nil {
		return m.sendRequestFunc(ctx, senderID, receiverID)
	}
	return &models.FriendRequest{ID: "1", SenderID: senderID, ReceiverID: receiverID, Status: models.FriendshipPending}, nil
}

func (m *mockFriendshipService) ReceivedRequests(ctx context.Context, userID string) ([]models.FriendRequest, error) {
	if m.receivedRequestsFunc != nil {
		return m.receivedRequestsFunc(ctx, userID)
	}
	return []models.FriendRequest{}, nil
}

func (m *mockFriendshipService) SentRequests(ctx context.Context, userID string) ([]models.FriendRequest, error) {
	if m.sentRequestsFunc != nil {
		return m.sentRequestsFunc(ctx, userID)
	}
	return []models.FriendRequest{}, nil
}

func (m *mockFriendshipService) AcceptRequest(ctx context.Context, requestID string, receiverID string) (*models.FriendRequest, error) {
	if m.acceptRequestFunc != nil {
		return m.acceptRequestFunc(ctx, requestID, receiverID)
	}
	return &models.FriendRequest{ID: models.FriendshipID(requestID), SenderID: "sender", ReceiverID: receiverID, Status: models.FriendshipAccepted}, nil
}

func (m *mockFriendshipService) RejectRequest(ctx context.Context, requestID string, receiverID string) (*models.FriendRequest, error) {
	if m.rejectRequestFunc != nil {
		return m.rejectRequestFunc(ctx, requestID, receiverID)
	}
	return &models.FriendRequest{ID: models.FriendshipID(requestID), SenderID: "sender", ReceiverID: receiverID, Status: models.FriendshipRejected}, nil
}

func (m *mockFriendshipService) CancelRequest(ctx context.Context, requestID string, senderID string) (*models.FriendRequest, error) {
	if m.cancelRequestFunc != nil {
		return m.cancelRequestFunc(ctx, requestID, senderID)
	}
	return &models.FriendRequest{ID: models.FriendshipID(requestID), SenderID: senderID, ReceiverID: "receiver", Status: models.FriendshipCanceled}, nil
}

func (m *mockFriendshipService) ListFriends(ctx context.Context, userID string, limit int, query string, cursor *models.FriendCursor) (models.FriendPage, error) {
	if m.listFriendsFunc != nil {
		return m.listFriendsFunc(ctx, userID, limit, query, cursor)
	}
	return models.FriendPage{Friends: []models.Friend{
		{IDAmistad: "1", IDUsuario: "friend-1", Username: "user1", Estado: models.FriendshipAccepted},
	}}, nil
}

func (m *mockFriendshipService) RemoveFriend(ctx context.Context, userID, targetID string) error {
	if m.removeFriendFunc != nil {
		return m.removeFriendFunc(ctx, userID, targetID)
	}
	return nil
}

func (m *mockFriendshipService) GetFriendProfile(ctx context.Context, userID, friendID string) (*models.FriendProfile, error) {
	if m.getFriendProfileFunc != nil {
		return m.getFriendProfileFunc(ctx, userID, friendID)
	}
	nivel := 3
	return &models.FriendProfile{
		IDUsuario:   friendID,
		Username:    "friend_user",
		Correo:      "friend@example.com",
		IDNivel:     &nivel,
		Experiencia: 1500,
		IDAmistad:   "1",
	}, nil
}

func (m *mockFriendshipService) ValidateFriendship(ctx context.Context, userID, friendID string) error {
	if m.validateFriendshipFunc != nil {
		return m.validateFriendshipFunc(ctx, userID, friendID)
	}
	return nil
}

func (m *mockFriendshipService) BlockUser(ctx context.Context, blockerID, blockedID string) error {
	if m.blockUserFunc != nil {
		return m.blockUserFunc(ctx, blockerID, blockedID)
	}
	return nil
}

func (m *mockFriendshipService) UnblockUser(ctx context.Context, blockerID, blockedID string) error {
	if m.unblockUserFunc != nil {
		return m.unblockUserFunc(ctx, blockerID, blockedID)
	}
	return nil
}

func (m *mockFriendshipService) GetFriendsCount(ctx context.Context, userID string) (int, error) {
	if m.getFriendsCountFunc != nil {
		return m.getFriendsCountFunc(ctx, userID)
	}
	return 0, nil
}

func (m *mockFriendshipService) ValidateInteraction(ctx context.Context, user1ID, user2ID string) error {
	if m.validateInteractionFunc != nil {
		return m.validateInteractionFunc(ctx, user1ID, user2ID)
	}
	return nil
}

func TestInternalFriendsCount_RequiresServiceToken(t *testing.T) {
	router := gin.New()
	ctrl := controllers.NewFriendshipController(&mockFriendshipService{
		getFriendsCountFunc: func(_ context.Context, userID string) (int, error) {
			if userID != "usr-private" {
				t.Fatalf("user ID = %q, want usr-private", userID)
			}
			return 5, nil
		},
	})
	routes.SetupInternalRoutes(router, ctrl, "shared-secret")

	for _, test := range []struct {
		name       string
		token      string
		wantStatus int
	}{
		{name: "missing token", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", token: "wrong", wantStatus: http.StatusUnauthorized},
		{name: "valid token", token: "shared-secret", wantStatus: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/internal/users/usr-private/friends/count", nil)
			if test.token != "" {
				request.Header.Set("Authorization", "Bearer "+test.token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
			if test.wantStatus == http.StatusOK && !strings.Contains(recorder.Body.String(), `"count":5`) {
				t.Fatalf("response does not contain expected count: %s", recorder.Body.String())
			}
		})
	}
}

func TestUnblockUser_HTTP_UsesAuthenticatedUser(t *testing.T) {
	var blockerID, blockedID string
	router := setupTestRouter(&mockFriendshipService{
		unblockUserFunc: func(_ context.Context, blocker, blocked string) error {
			blockerID, blockedID = blocker, blocked
			return nil
		},
	})
	request := httptest.NewRequest(http.MethodDelete, "/friends/blocks/usr-target", nil)
	setAuthenticatedUser(request, "usr-blocker")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if blockerID != "usr-blocker" || blockedID != "usr-target" {
		t.Fatalf("unblock called with (%q, %q)", blockerID, blockedID)
	}
}

func setupTestRouter(svc services.FriendshipService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	ctrl := controllers.NewFriendshipController(svc)
	routes.SetupRoutes(router, ctrl, testSessionValidator{})
	return router
}

func TestListBlockedResolvesAvatarsInBatch(t *testing.T) {
	keyA := "profiles/user-a/foto.png"
	keyB := "profiles/user-b/foto.png"
	resolvedURL := "https://media.test/firmada?signature=test"
	service := &mockFriendshipService{
		listBlockedFunc: func(_ context.Context, _ string, _ int, _ *models.BlockCursor) (models.BlockPage, error) {
			return models.BlockPage{Users: []models.BlockedUser{
				{ID: "user-a", Username: "a", AvatarURL: &keyA, BlockedAt: time.Now()},
				{ID: "user-b", Username: "b", AvatarURL: &keyB, BlockedAt: time.Now()},
			}}, nil
		},
	}
	resolver := &fakeAvatarResolver{urls: map[string]string{keyA: resolvedURL}}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewFriendshipController(service, resolver), testSessionValidator{})

	request := httptest.NewRequest(http.MethodGet, "/v1/social/me/blocked", nil)
	setTestSession(request, "owner")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if len(resolver.keys) != 2 || resolver.keys[0] != keyA || resolver.keys[1] != keyB {
		t.Fatalf("resolver recibió %#v, se esperaban ambas claves en un solo lote", resolver.keys)
	}
	var payload struct {
		Data []models.BlockedUser `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("respuesta inválida: %v", err)
	}
	if len(payload.Data) != 2 {
		t.Fatalf("se esperaban 2 usuarios, se obtuvo %d", len(payload.Data))
	}
	if payload.Data[0].AvatarURL == nil || *payload.Data[0].AvatarURL != resolvedURL {
		t.Fatalf("avatar resuelto inesperado: %#v", payload.Data[0].AvatarURL)
	}
	if payload.Data[1].AvatarURL != nil {
		t.Fatalf("sin URL debía devolverse null, se obtuvo %q", *payload.Data[1].AvatarURL)
	}
	if strings.Contains(recorder.Body.String(), keyA) || strings.Contains(recorder.Body.String(), keyB) {
		t.Fatalf("la clave interna no debe exponerse: %s", recorder.Body.String())
	}
}

func TestListBlockedDoesNotLeakKeysWhenResolverFails(t *testing.T) {
	key := "profiles/user-a/foto.png"
	service := &mockFriendshipService{
		listBlockedFunc: func(_ context.Context, _ string, _ int, _ *models.BlockCursor) (models.BlockPage, error) {
			return models.BlockPage{Users: []models.BlockedUser{
				{ID: "user-a", Username: "a", AvatarURL: &key, BlockedAt: time.Now()},
			}}, nil
		},
	}
	resolver := &fakeAvatarResolver{err: errors.New("media-service caído")}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewFriendshipController(service, resolver), testSessionValidator{})

	request := httptest.NewRequest(http.MethodGet, "/v1/social/me/blocked", nil)
	setTestSession(request, "owner")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), key) || !strings.Contains(recorder.Body.String(), `"avatar_url":null`) {
		t.Fatalf("ante fallo debía devolverse null sin exponer la clave: %s", recorder.Body.String())
	}
}

func TestMutualFriendsControllerUsesContextAndDefaultLimit(t *testing.T) {
	var gotUserID, gotTargetID, gotCursor string
	var gotLimit int
	service := &mockFriendshipService{
		getMutualFriendsFunc: func(_ context.Context, userID, targetID string, limit int, cursor string) (*models.MutualFriendsResponse, error) {
			gotUserID, gotTargetID, gotLimit, gotCursor = userID, targetID, limit, cursor
			return &models.MutualFriendsResponse{Friends: []models.MutualFriend{}}, nil
		},
	}
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewFriendshipController(service), testSessionValidator{})

	request := httptest.NewRequest(http.MethodGet, "/v1/social/users/target-user/mutual-friends?cursor=cursor-id", nil)
	setTestSession(request, "context-user")
	request.Header.Set("X-User-ID", "untrusted-header-user")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	if gotUserID != "context-user" || gotTargetID != "target-user" || gotLimit != 20 || gotCursor != "cursor-id" {
		t.Fatalf("service args = (%q, %q, %d, %q), want context user, path target, default limit 20 and cursor",
			gotUserID, gotTargetID, gotLimit, gotCursor)
	}
}

func TestMutualFriendsControllerRejectsLimitsOutsideRange(t *testing.T) {
	for _, limit := range []string{"0", "-1", "101"} {
		t.Run(limit, func(t *testing.T) {
			service := &mockFriendshipService{
				getMutualFriendsFunc: func(context.Context, string, string, int, string) (*models.MutualFriendsResponse, error) {
					t.Fatal("service should not be called for an invalid limit")
					return nil, nil
				},
			}
			request := httptest.NewRequest(http.MethodGet, "/v1/social/users/target/mutual-friends?limit="+limit, nil)
			setTestSession(request, "viewer")
			recorder := httptest.NewRecorder()
			setupTestRouter(service).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", recorder.Code)
			}
		})
	}
}

func TestMutualFriendsControllerSelfQueryCode(t *testing.T) {
	service := &mockFriendshipService{
		getMutualFriendsFunc: func(context.Context, string, string, int, string) (*models.MutualFriendsResponse, error) {
			return nil, services.ErrSelfMutualFriends
		},
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/social/users/self/mutual-friends", nil)
	setTestSession(request, "viewer")
	setupTestRouter(service).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	errorBody := response["error"].(map[string]interface{})
	if errorBody["code"] != "SELF_QUERY" {
		t.Fatalf("error code = %v, want SELF_QUERY", errorBody["code"])
	}
}

func TestMutualFriendsControllerRequiresIdentity(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/social/users/target/mutual-friends", nil)
	setupTestRouter(&mockFriendshipService{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
}

func TestFriendshipRequestActions_HTTP_AcceptTextAndLegacyIDs(t *testing.T) {
	const uuid = "d2719cd6-3a4f-4f4a-9c2a-0b52f4ca8b21"
	ids := []struct {
		name string
		path string
		want string
	}{
		{name: "UUID", path: uuid, want: uuid},
		{name: "legacy numeric ID", path: "123", want: "123"},
	}
	actions := []struct {
		name   string
		path   string
		handle func(*mockFriendshipService, func(context.Context, string, string) (*models.FriendRequest, error))
	}{
		{name: "accept", path: "accept", handle: func(m *mockFriendshipService, fn func(context.Context, string, string) (*models.FriendRequest, error)) {
			m.acceptRequestFunc = fn
		}},
		{name: "reject", path: "reject", handle: func(m *mockFriendshipService, fn func(context.Context, string, string) (*models.FriendRequest, error)) {
			m.rejectRequestFunc = fn
		}},
		{name: "cancel", path: "cancel", handle: func(m *mockFriendshipService, fn func(context.Context, string, string) (*models.FriendRequest, error)) {
			m.cancelRequestFunc = fn
		}},
	}

	for _, id := range ids {
		for _, action := range actions {
			t.Run(id.name+"/"+action.name, func(t *testing.T) {
				var receivedID string
				mockSvc := &mockFriendshipService{}
				handleAction := func(_ context.Context, requestID, userID string) (*models.FriendRequest, error) {
					receivedID = requestID
					return &models.FriendRequest{
						ID:         models.FriendshipID(requestID),
						SenderID:   "sender",
						ReceiverID: userID,
						Status:     models.FriendshipAccepted,
					}, nil
				}
				action.handle(mockSvc, handleAction)
				router := setupTestRouter(mockSvc)
				recorder := httptest.NewRecorder()
				request := httptest.NewRequest(http.MethodPost, "/friends/requests/"+id.path+"/"+action.path, nil)
				setAuthenticatedUser(request, "receiver")
				router.ServeHTTP(recorder, request)

				if recorder.Code != http.StatusOK {
					t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
				}
				if receivedID != id.want {
					t.Fatalf("service received ID %q, want %q", receivedID, id.want)
				}
			})
		}
	}
}

// =========================================================================
// Tests HTTP para RF-12
// =========================================================================

func TestListFriends_HTTP_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba cÃ³digo 200 OK, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("error deserializando json: %v", err)
	}
	if resp["success"] != true {
		t.Errorf("se esperaba success = true")
	}
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) != 1 {
		t.Fatalf("se esperaba 1 amigo en la lista")
	}
	if resp["next_cursor"] != "" {
		t.Fatalf("se esperaba next_cursor vacío, se obtuvo %v", resp["next_cursor"])
	}
}

func TestListFriends_HTTP_PaginationParameters(t *testing.T) {
	tests := []struct {
		name              string
		query             string
		wantStatus        int
		wantLimit         int
		wantSearch        string
		wantCursor        bool
		wantInvalidCursor bool
	}{
		{name: "default limit", wantStatus: http.StatusOK, wantLimit: 20},
		{name: "limit capped", query: "?limit=80&q=alice", wantStatus: http.StatusOK, wantLimit: 50, wantSearch: "alice"},
		{name: "zero limit", query: "?limit=0", wantStatus: http.StatusBadRequest},
		{name: "negative limit", query: "?limit=-1", wantStatus: http.StatusBadRequest},
		{name: "non numeric limit", query: "?limit=many", wantStatus: http.StatusBadRequest},
		{name: "invalid cursor encoding", query: "?cursor=not-base64", wantStatus: http.StatusBadRequest, wantInvalidCursor: true},
		{
			name: "invalid cursor values",
			query: "?cursor=" + url.QueryEscape(base64.StdEncoding.EncodeToString(
				[]byte(`{"fecha_amistad":"not-a-date","id_amistad":"friend-id"}`))),
			wantStatus: http.StatusBadRequest, wantInvalidCursor: true,
		},
	}

	validCursor := base64.StdEncoding.EncodeToString(
		[]byte(`{"fecha_amistad":"2026-01-02T03:04:05Z","id_amistad":"friend-id"}`),
	)
	tests = append(tests, struct {
		name              string
		query             string
		wantStatus        int
		wantLimit         int
		wantSearch        string
		wantCursor        bool
		wantInvalidCursor bool
	}{
		name: "cursor and search forwarded", query: "?limit=5&q=ana&cursor=" + url.QueryEscape(validCursor),
		wantStatus: http.StatusOK, wantLimit: 5, wantSearch: "ana", wantCursor: true,
	})

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var called bool
			mock := &mockFriendshipService{
				listFriendsFunc: func(_ context.Context, userID string, limit int, query string, cursor *models.FriendCursor) (models.FriendPage, error) {
					called = true
					if userID != "usr-123" || limit != test.wantLimit || query != test.wantSearch {
						t.Errorf("unexpected list arguments: user=%q limit=%d query=%q", userID, limit, query)
					}
					if (cursor != nil) != test.wantCursor {
						t.Errorf("cursor presence = %t, want %t", cursor != nil, test.wantCursor)
					}
					return models.FriendPage{Friends: []models.Friend{}}, nil
				},
			}
			router := setupTestRouter(mock)
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/friends"+test.query, nil)
			setAuthenticatedUser(request, "usr-123")
			router.ServeHTTP(recorder, request)

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
			if test.wantStatus == http.StatusOK && !called {
				t.Fatal("se esperaba invocar el servicio")
			}
			if test.wantInvalidCursor {
				var response map[string]any
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatalf("error deserializando json: %v", err)
				}
				apiError, ok := response["error"].(map[string]any)
				if !ok || apiError["code"] != "INVALID_CURSOR" {
					t.Fatalf("se esperaba error INVALID_CURSOR, se obtuvo %v", response["error"])
				}
			}
		})
	}
}

func TestListFriends_HTTP_NoAutenticado(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends", nil)

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba 401 Unauthorized, se obtuvo %d", w.Code)
	}
}

func TestRemoveFriend_HTTP_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodDelete, "/friends/1", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}
}

func TestRemoveFriend_HTTP_NoEncontrado(t *testing.T) {
	mockSvc := &mockFriendshipService{
		removeFriendFunc: func(ctx context.Context, userID, targetID string) error {
			return services.ErrFriendshipNotFound
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodDelete, "/friends/999", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("se esperaba 404 Not Found, se obtuvo %d", w.Code)
	}
}

func TestRemoveFriend_HTTP_NoAutorizado(t *testing.T) {
	mockSvc := &mockFriendshipService{
		removeFriendFunc: func(ctx context.Context, userID, targetID string) error {
			return services.ErrNotAuthorized
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodDelete, "/friends/12", nil)
	setAuthenticatedUser(req, "usr-intruder")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("se esperaba 403 Forbidden, se obtuvo %d", w.Code)
	}
}

func TestGetFriendProfile_HTTP_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/friend-1/profile", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	data := resp["data"].(map[string]interface{})
	if data["username"] != "friend_user" {
		t.Errorf("esperado username 'friend_user', obtenido %v", data["username"])
	}
}

func TestValidateFriendshipRequiresAcceptedFriendshipWithoutBlocks(t *testing.T) {
	var receivedUserID, receivedFriendID string
	service := &mockFriendshipService{
		validateFriendshipFunc: func(_ context.Context, userID, friendID string) error {
			receivedUserID, receivedFriendID = userID, friendID
			return nil
		},
	}
	router := setupTestRouter(service)
	request := httptest.NewRequest(http.MethodPost, "/friends/validate-friendship", strings.NewReader(`{"friend_id":"friend-1"}`))
	request.Header.Set("Content-Type", "application/json")
	setAuthenticatedUser(request, "sender-1")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if receivedUserID != "sender-1" || receivedFriendID != "friend-1" {
		t.Fatalf("validated (%q, %q), want (sender-1, friend-1)", receivedUserID, receivedFriendID)
	}
	if !strings.Contains(response.Body.String(), `"is_friend":true`) {
		t.Fatalf("response must confirm friendship: %s", response.Body.String())
	}
}

func TestValidateFriendshipRejectsBlockedOrNonFriend(t *testing.T) {
	for _, friendshipError := range []error{services.ErrBlocked, services.ErrNotFriends} {
		router := setupTestRouter(&mockFriendshipService{
			validateFriendshipFunc: func(context.Context, string, string) error {
				return friendshipError
			},
		})
		request := httptest.NewRequest(http.MethodPost, "/friends/validate-friendship", strings.NewReader(`{"friend_id":"friend-1"}`))
		request.Header.Set("Content-Type", "application/json")
		setAuthenticatedUser(request, "sender-1")
		response := httptest.NewRecorder()

		router.ServeHTTP(response, request)

		if response.Code != http.StatusForbidden {
			t.Errorf("error %v: status = %d, want %d", friendshipError, response.Code, http.StatusForbidden)
		}
	}
}

func TestGetFriendProfile_HTTP_Bloqueado(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendProfileFunc: func(ctx context.Context, userID, friendID string) (*models.FriendProfile, error) {
			return nil, services.ErrBlocked
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/friend-blocked/profile", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("se esperaba 404 Not Found, se obtuvo %d", w.Code)
	}
}

func TestGetFriendProfile_HTTP_NoAmigos(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendProfileFunc: func(ctx context.Context, userID, friendID string) (*models.FriendProfile, error) {
			return nil, services.ErrNotFriends
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/stranger/profile", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("se esperaba 403 Forbidden, se obtuvo %d", w.Code)
	}
}

// =========================================================================
// Tests HTTP para RF-13
// =========================================================================

func TestBlockUser_HTTP_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	body := `{"id_usuario": "usr-bad"}`
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/friends/blocks", bytes.NewBufferString(body))
	setAuthenticatedUser(req, "usr-123")
	req.Header.Set("Content-Type", "application/json")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}
}

func TestBlockUser_HTTP_Autobloqueo(t *testing.T) {
	mockSvc := &mockFriendshipService{
		blockUserFunc: func(ctx context.Context, blockerID, blockedID string) error {
			return services.ErrSelfBlock
		},
	}
	router := setupTestRouter(mockSvc)

	body := `{"id_usuario": "usr-123"}`
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/friends/blocks", bytes.NewBufferString(body))
	setAuthenticatedUser(req, "usr-123")
	req.Header.Set("Content-Type", "application/json")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("se esperaba 400 Bad Request, se obtuvo %d", w.Code)
	}
}

func TestBlockUser_HTTP_Idempotente(t *testing.T) {
	mockSvc := &mockFriendshipService{
		blockUserFunc: func(ctx context.Context, blockerID, blockedID string) error {
			return nil
		},
	}
	router := setupTestRouter(mockSvc)

	body := `{"id_usuario": "usr-bad"}`
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/friends/blocks", bytes.NewBufferString(body))
	setAuthenticatedUser(req, "usr-123")
	req.Header.Set("Content-Type", "application/json")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}
}

func TestValidateInteraction_HTTP_Permitido(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/validate-interaction?id_usuario=usr-ok", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	data := resp["data"].(map[string]interface{})
	if data["permitido"] != true {
		t.Errorf("se esperaba permitido = true, se obtuvo %v", data["permitido"])
	}
}

func TestValidateInteraction_HTTP_Bloqueado(t *testing.T) {
	mockSvc := &mockFriendshipService{
		validateInteractionFunc: func(ctx context.Context, user1ID, user2ID string) error {
			return services.ErrBlocked
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/validate-interaction?id_usuario=usr-blocked", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("se esperaba 403 Forbidden, se obtuvo %d", w.Code)
	}
}

// =========================================================================
// Tests HTTP para RF-14: Sugerencias de Amigos
// =========================================================================

func TestGetFriendSuggestions_HTTP_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("error deserializando json: %v", err)
	}
	if resp["success"] != true {
		t.Errorf("se esperaba success = true")
	}
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) != 1 {
		t.Fatalf("se esperaba 1 sugerencia, se obtuvo: %v", resp["data"])
	}
	sugg := data[0].(map[string]interface{})
	if sugg["id_usuario"] != "user-sugg-1" {
		t.Errorf("id_usuario inesperado: %v", sugg["id_usuario"])
	}
	if sugg["username"] != "suggested_user" {
		t.Errorf("username inesperado: %v", sugg["username"])
	}
	if sugg["porcentaje_compatibilidad"] != float64(75) {
		t.Errorf("porcentaje_compatibilidad inesperado: %v", sugg["porcentaje_compatibilidad"])
	}
	if sugg["motivo"] != "Ambos escuchan a The Strokes" {
		t.Errorf("motivo inesperado: %v", sugg["motivo"])
	}
}

func TestGetFriendSuggestions_HTTP_RutasAlternativas_Exitoso(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	// Probar /friends/recommendations
	w1 := httptest.NewRecorder()
	req1, _ := http.NewRequest(http.MethodGet, "/friends/recommendations", nil)
	setAuthenticatedUser(req1, "usr-123")
	router.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK en /friends/recommendations, se obtuvo %d", w1.Code)
	}

	// Probar /suggestions
	w2 := httptest.NewRecorder()
	req2, _ := http.NewRequest(http.MethodGet, "/suggestions", nil)
	setAuthenticatedUser(req2, "usr-123")
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK en /suggestions, se obtuvo %d", w2.Code)
	}
}

func TestGetFriendSuggestions_HTTP_NoAutenticado(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba 401 Unauthorized, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["success"] != false {
		t.Errorf("se esperaba success = false")
	}
	errBody := resp["error"].(map[string]interface{})
	if errBody["code"] != "UNAUTHORIZED" {
		t.Errorf("se esperaba cÃ³digo UNAUTHORIZED, se obtuvo %v", errBody["code"])
	}
}

func TestGetFriendSuggestions_HTTP_TokenInvalido(t *testing.T) {
	router := setupTestRouter(&mockFriendshipService{})
	req := httptest.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "invalid")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba 401 Unauthorized para token inválido, se obtuvo %d", w.Code)
	}
}

func TestGetFriendSuggestions_HTTP_IgnoraIdentidadProporcionadaPorCliente(t *testing.T) {
	var receivedUserID string
	svc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(_ context.Context, userID string) ([]models.FriendSuggestion, error) {
			receivedUserID = userID
			return []models.FriendSuggestion{}, nil
		},
	}
	router := setupTestRouter(svc)
	req := httptest.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "authenticated-user")
	req.Header.Set("X-User-ID", "spoofed-user")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
	}
	if receivedUserID != "authenticated-user" {
		t.Fatalf("se esperaba identidad validada, se obtuvo %q", receivedUserID)
	}
}

func TestGetFriendSuggestions_HTTP_UsuarioInvalido(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
			return nil, services.ErrInvalidUser
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba 401 Unauthorized para ErrInvalidUser, se obtuvo %d", w.Code)
	}
}

func TestGetFriendSuggestions_HTTP_SinPreferenciasMusicales(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
			return nil, services.ErrNoMusicalPreferences
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("se esperaba 400 Bad Request para ErrNoMusicalPreferences, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["success"] != false {
		t.Errorf("se esperaba success = false")
	}
	errBody := resp["error"].(map[string]interface{})
	if errBody["code"] != "VALIDATION_ERROR" {
		t.Errorf("se esperaba cÃ³digo VALIDATION_ERROR, se obtuvo %v", errBody["code"])
	}
}

func TestGetFriendSuggestions_HTTP_SinCandidatosDisponibles(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
			return nil, services.ErrInsufficientCandidates
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("se esperaba 404 Not Found para ErrInsufficientCandidates, se obtuvo %d", w.Code)
	}
}

func TestGetFriendSuggestions_HTTP_ListaVaciaRetorna200(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
			return []models.FriendSuggestion{}, nil
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK con lista vacÃ­a, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["success"] != true {
		t.Errorf("se esperaba success = true")
	}
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) != 0 {
		t.Fatalf("se esperaba lista vacÃ­a, se obtuvo %v", resp["data"])
	}
}

func TestGetFriendSuggestions_HTTP_ErrorInterno_NoFugaDetalles(t *testing.T) {
	mockSvc := &mockFriendshipService{
		getFriendSuggestionsFunc: func(ctx context.Context, userID string) ([]models.FriendSuggestion, error) {
			return nil, errors.New("FATAL: postgres connection pool dropped: secret credentials leaked")
		},
	}
	router := setupTestRouter(mockSvc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("se esperaba 500 Internal Server Error, se obtuvo %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["success"] != false {
		t.Errorf("se esperaba success = false")
	}
	errBody := resp["error"].(map[string]interface{})
	if errBody["code"] != "INTERNAL_ERROR" {
		t.Errorf("se esperaba cÃ³digo INTERNAL_ERROR, se obtuvo %v", errBody["code"])
	}
	if errBody["message"] != "Ha ocurrido un error interno" {
		t.Errorf("se esperaba mensaje genÃ©rico, se obtuvo %v", errBody["message"])
	}
}

func TestSuggestionController_Directo(t *testing.T) {
	svc := &mockFriendshipService{}
	ctrl := controllers.NewSuggestionController(svc)
	router := gin.New()
	routes.SetupSuggestionRoutes(router, ctrl, testSessionValidator{})

	// Prueba exitosa
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	setAuthenticatedUser(req, "usr-123")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba 200 OK en SuggestionController directo, se obtuvo %d", w.Code)
	}

	// Prueba no autenticado
	wNoAuth := httptest.NewRecorder()
	reqNoAuth, _ := http.NewRequest(http.MethodGet, "/friends/suggestions", nil)
	router.ServeHTTP(wNoAuth, reqNoAuth)

	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba 401 Unauthorized en SuggestionController directo, se obtuvo %d", wNoAuth.Code)
	}
}

func TestFriendshipController_ExcludeBlocked(t *testing.T) {
	mockSvc := &mockFriendshipService{
		excludeBlockedFunc: func(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
			// Simular que 'cand-blocked' se excluye
			res := make([]string, 0)
			for _, c := range candidateIDs {
				if c != "cand-blocked" {
					res = append(res, c)
				}
			}
			return res, nil
		},
		getBlockedCandidateIDsFunc: func(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
			res := make([]string, 0)
			for _, c := range candidateIDs {
				if c == "cand-blocked" {
					res = append(res, c)
				}
			}
			return res, nil
		},
	}

	router := setupTestRouter(mockSvc)

	// 1. Llamada a endpoint interno /internal/blocks/exclude
	routes.SetupInternalRoutes(router, controllers.NewFriendshipController(mockSvc), "shared-secret")
	t.Run("Internal endpoint success", func(t *testing.T) {
		body := `{"user_id": "usr-ref", "candidate_ids": ["cand-1", "cand-blocked", "cand-2"]}`
		req, _ := http.NewRequest(http.MethodPost, "/internal/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer shared-secret")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("se esperaba 200 OK, se obtuvo %d, body: %s", w.Code, w.Body.String())
		}

		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				CandidateIDs []string `json:"candidate_ids"`
				ExcludedIDs  []string `json:"excluded_ids"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("error parseando respuesta: %v", err)
		}

		if !resp.Success {
			t.Errorf("se esperaba success = true")
		}
		if len(resp.Data.CandidateIDs) != 2 || resp.Data.CandidateIDs[0] != "cand-1" || resp.Data.CandidateIDs[1] != "cand-2" {
			t.Errorf("candidatos conservados inesperados: %v", resp.Data.CandidateIDs)
		}
		if len(resp.Data.ExcludedIDs) != 1 || resp.Data.ExcludedIDs[0] != "cand-blocked" {
			t.Errorf("candidatos excluidos inesperados: %v", resp.Data.ExcludedIDs)
		}
	})

	t.Run("Public session cannot query bidirectional exclusions", func(t *testing.T) {
		body := `{"candidate_ids": ["cand-1", "cand-blocked"]}`
		req, _ := http.NewRequest(http.MethodPost, "/friends/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		setAuthenticatedUser(req, "usr-ref")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Fatalf("public exclusion endpoint: status = %d", w.Code)
		}
	})

	t.Run("Internal endpoint rejects user session", func(t *testing.T) {
		body := `{"user_id": "spoofed-user", "candidate_ids": ["cand-1"]}`
		req := httptest.NewRequest(http.MethodPost, "/internal/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		setAuthenticatedUser(req, "usr-ref")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("internal exclusion endpoint: status = %d", w.Code)
		}
	})

	// 3. Error cuando falta el ID de usuario de referencia
	t.Run("Missing user_id returns 400", func(t *testing.T) {
		body := `{"candidate_ids": ["cand-1"]}`
		req, _ := http.NewRequest(http.MethodPost, "/internal/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer shared-secret")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("se esperaba 400 Bad Request, se obtuvo %d", w.Code)
		}
	})

	// 4. Lista de candidatos vacÃ­a
	t.Run("Empty candidate list returns 200 with empty slices", func(t *testing.T) {
		body := `{"user_id": "usr-ref", "candidate_ids": []}`
		req, _ := http.NewRequest(http.MethodPost, "/internal/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer shared-secret")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("se esperaba 200 OK, se obtuvo %d", w.Code)
		}
	})

	// 5. Payload invÃ¡lido
	t.Run("Invalid JSON payload returns 400", func(t *testing.T) {
		body := `invalid-json`
		req, _ := http.NewRequest(http.MethodPost, "/internal/blocks/exclude", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer shared-secret")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("se esperaba 400 Bad Request, se obtuvo %d", w.Code)
		}
	})
}
