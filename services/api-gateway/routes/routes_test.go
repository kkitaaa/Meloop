package routes_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/api-gateway/routes"
)

func TestVersionedSocialRouteProxiesToSocialServiceAndStripsSpoofedHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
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
	if requestReceived.userID != "" {
		t.Fatalf("expected spoofed X-User-ID to be stripped, got %q", requestReceived.userID)
	}
	if requestReceived.userRole != "" {
		t.Fatalf("expected spoofed X-User-Role to be stripped, got %q", requestReceived.userRole)
	}
	if requestReceived.authorization != "Bearer real-token" {
		t.Fatalf("expected Authorization header to be forwarded, got %q", requestReceived.authorization)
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

func TestSearchUsersRouteProxiesToUserService(t *testing.T) {
	gin.SetMode(gin.TestMode)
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
	if got.userID != "" {
		t.Fatalf("expected X-User-ID stripped, got %q", got.userID)
	}
	if got.authorization != "Bearer user-token" {
		t.Fatalf("expected Authorization forwarded, got %q", got.authorization)
	}
}
