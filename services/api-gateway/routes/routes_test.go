package routes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/api-gateway/routes"
)

func newMockAuthServer(t *testing.T, validToken, userID, role string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/validate" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id":   userID,
				"role": role,
			},
		})
	}))
}

func TestVersionedSocialRouteValidatesSessionAndReplacesSpoofedHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authService := newMockAuthServer(t, "real-token", "verified-viewer", "usuario")
	defer authService.Close()
	t.Setenv("AUTH_SERVICE_URL", authService.URL)

	type forwardedRequest struct {
		path          string
		userID        string
		userRole      string
		authorization string
	}
	forwarded := make(chan forwardedRequest, 1)
	socialService := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		forwarded <- forwardedRequest{
			path:          request.URL.Path,
			userID:        request.Header.Get("X-User-ID"),
			userRole:      request.Header.Get("X-User-Role"),
			authorization: request.Header.Get("Authorization"),
		}
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer socialService.Close()
	t.Setenv("SOCIAL_SERVICE_URL", socialService.URL)

	router := gin.New()
	routes.SetupRoutes(router)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	request, err := http.NewRequest(
		http.MethodGet,
		gateway.URL+"/v1/social/users/target/mutual-friends?limit=3",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-User-ID", "spoofed-viewer")
	request.Header.Set("X-User-Role", "admin")
	request.Header.Set("Authorization", "Bearer real-token")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", response.StatusCode)
	}
	requestReceived := <-forwarded
	if requestReceived.path != "/users/target/mutual-friends" {
		t.Fatalf("unexpected proxied path: %q", requestReceived.path)
	}
	if requestReceived.userID != "verified-viewer" {
		t.Fatalf("expected verified X-User-ID, got %q", requestReceived.userID)
	}
	if requestReceived.userRole != "usuario" {
		t.Fatalf("expected verified X-User-Role, got %q", requestReceived.userRole)
	}
	if requestReceived.authorization != "Bearer real-token" {
		t.Fatalf("expected Authorization header to be forwarded, got %q", requestReceived.authorization)
	}
}

func TestVersionedSocialRejectsSpoofedXUserIDWithoutBearer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	called := false
	socialService := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusOK)
	}))
	defer socialService.Close()
	t.Setenv("SOCIAL_SERVICE_URL", socialService.URL)

	router := gin.New()
	routes.SetupRoutes(router)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/social/friends", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-User-ID", "spoofed-user")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", response.StatusCode)
	}
	if called {
		t.Fatalf("social-service must not be reached without valid session")
	}
}

func TestVersionedSocialBlocksInternalRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	called := false
	socialService := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		writer.WriteHeader(http.StatusOK)
	}))
	defer socialService.Close()
	t.Setenv("SOCIAL_SERVICE_URL", socialService.URL)

	router := gin.New()
	routes.SetupRoutes(router)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	request, err := http.NewRequest(
		http.MethodPost,
		gateway.URL+"/v1/social/internal/blocks/exclude",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for internal route, got %d", response.StatusCode)
	}
	if called {
		t.Fatalf("internal route must not reach social-service")
	}
}

func TestSearchUsersRouteProxiesToUserServiceWithVerifiedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authService := newMockAuthServer(t, "user-token", "real-user-1", "usuario")
	defer authService.Close()
	t.Setenv("AUTH_SERVICE_URL", authService.URL)

	type forwardedRequest struct {
		path          string
		query         string
		userID        string
		authorization string
	}
	forwarded := make(chan forwardedRequest, 1)
	userService := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		forwarded <- forwardedRequest{
			path:          request.URL.Path,
			query:         request.URL.RawQuery,
			userID:        request.Header.Get("X-User-ID"),
			authorization: request.Header.Get("Authorization"),
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer userService.Close()
	t.Setenv("USER_SERVICE_URL", userService.URL)

	router := gin.New()
	routes.SetupRoutes(router)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	request, err := http.NewRequest(
		http.MethodGet,
		gateway.URL+"/v1/search/users?q=ana&limit=10",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-User-ID", "spoofed")
	request.Header.Set("Authorization", "Bearer user-token")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.StatusCode)
	}
	got := <-forwarded
	if got.path != "/v1/search/users" {
		t.Fatalf("unexpected path: %q", got.path)
	}
	if got.query != "q=ana&limit=10" {
		t.Fatalf("unexpected query: %q", got.query)
	}
	if got.userID != "real-user-1" {
		t.Fatalf("expected verified X-User-ID 'real-user-1', got %q", got.userID)
	}
	if got.authorization != "Bearer user-token" {
		t.Fatalf("expected Authorization forwarded, got %q", got.authorization)
	}
}

func TestMediaAndGamificationReceiveVerifiedIdentityAndStripSpoofedHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authService := newMockAuthServer(t, "session-tok", "verified-user-42", "usuario")
	defer authService.Close()
	t.Setenv("AUTH_SERVICE_URL", authService.URL)

	mediaUserIDs := make(chan string, 2)
	mediaService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaUserIDs <- r.Header.Get("X-User-ID")
		w.WriteHeader(http.StatusOK)
	}))
	defer mediaService.Close()
	t.Setenv("MEDIA_SERVICE_URL", mediaService.URL)

	gamificationUserIDs := make(chan string, 2)
	gamificationService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gamificationUserIDs <- r.Header.Get("X-User-ID")
		w.WriteHeader(http.StatusOK)
	}))
	defer gamificationService.Close()
	t.Setenv("GAMIFICATION_SERVICE_URL", gamificationService.URL)

	router := gin.New()
	routes.SetupRoutes(router)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	// 1. Authenticated POST /v1/media/upload gets verified X-User-ID
	reqMedia, _ := http.NewRequest(http.MethodPost, gateway.URL+"/v1/media/upload", nil)
	reqMedia.Header.Set("Authorization", "Bearer session-tok")
	reqMedia.Header.Set("X-User-ID", "spoofed")
	respMedia, err := http.DefaultClient.Do(reqMedia)
	if err != nil {
		t.Fatal(err)
	}
	respMedia.Body.Close()
	if got := <-mediaUserIDs; got != "verified-user-42" {
		t.Fatalf("media-service expected verified X-User-ID, got %q", got)
	}

	// 2. Unauthenticated POST /v1/media/upload strips spoofed X-User-ID
	reqMediaSpoof, _ := http.NewRequest(http.MethodPost, gateway.URL+"/v1/media/upload", nil)
	reqMediaSpoof.Header.Set("X-User-ID", "spoofed")
	respMediaSpoof, err := http.DefaultClient.Do(reqMediaSpoof)
	if err != nil {
		t.Fatal(err)
	}
	respMediaSpoof.Body.Close()
	if got := <-mediaUserIDs; got != "" {
		t.Fatalf("expected spoofed X-User-ID to be stripped, got %q", got)
	}

	// 3. Authenticated GET /api/v1/gamification/me/progress gets verified X-User-ID
	reqGamif, _ := http.NewRequest(http.MethodGet, gateway.URL+"/api/v1/gamification/me/progress", nil)
	reqGamif.Header.Set("Authorization", "Bearer session-tok")
	reqGamif.Header.Set("X-User-ID", "spoofed")
	respGamif, err := http.DefaultClient.Do(reqGamif)
	if err != nil {
		t.Fatal(err)
	}
	respGamif.Body.Close()
	if got := <-gamificationUserIDs; got != "verified-user-42" {
		t.Fatalf("gamification-service expected verified X-User-ID, got %q", got)
	}
}
