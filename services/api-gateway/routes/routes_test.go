package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestVersionedSocialRouteForwardsPathAndQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	forwarded := make(chan string, 1)
	socialService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded <- r.Method + " " + r.URL.RequestURI()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer socialService.Close()

	t.Setenv("SOCIAL_SERVICE_URL", socialService.URL)
	gateway := httptest.NewServer(funcRouter())
	defer gateway.Close()

	response, err := http.Get(gateway.URL + "/v1/social/users/u2/mutual-friends?limit=1&cursor=u1")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Equal(t, "GET /v1/social/users/u2/mutual-friends?limit=1&cursor=u1", <-forwarded)
}

func TestSavedPostsRouteForwardsToPostService(t *testing.T) {
	gin.SetMode(gin.TestMode)
	forwarded := make(chan string, 1)
	postService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded <- r.Method + " " + r.URL.RequestURI()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer postService.Close()
	authService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/validate" || r.Header.Get("Authorization") != "Bearer test-session" {
			t.Errorf("auth request = %s with Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":"user-1","role":"user"},"error":null}`))
	}))
	defer authService.Close()

	t.Setenv("POST_SERVICE_URL", postService.URL)
	t.Setenv("AUTH_SERVICE_URL", authService.URL)
	gateway := httptest.NewServer(funcRouter())
	defer gateway.Close()

	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/me/saved?offset=20&limit=20", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer test-session")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Equal(t, "GET /v1/me/saved?offset=20&limit=20", <-forwarded)
}

func TestV1MediaRouteReplacesClientIdentityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	forwarded := make(chan http.Header, 1)
	mediaService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded <- r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer mediaService.Close()
	authService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/validate" || r.Header.Get("Authorization") != "Bearer valid-session" {
			t.Errorf("auth request = %s with Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":"authenticated-user","role":"user"},"error":null}`))
	}))
	defer authService.Close()

	t.Setenv("MEDIA_SERVICE_URL", mediaService.URL)
	t.Setenv("AUTH_SERVICE_URL", authService.URL)
	gateway := httptest.NewServer(funcRouter())
	defer gateway.Close()

	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/media/download-url?key=profiles/authenticated-user/avatar.png", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer valid-session")
	request.Header.Set("X-User-ID", "spoofed-user")
	request.Header.Set("X-User-Id", "also-spoofed")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNoContent, response.StatusCode)

	headers := <-forwarded
	require.Equal(t, "authenticated-user", headers.Get("X-User-ID"))
	require.Equal(t, "Bearer valid-session", headers.Get("Authorization"))
}

func funcRouter() http.Handler {
	router := gin.New()
	SetupRoutes(router)
	return router
}

func TestFriendsRoutePropagatesSuspensionBeforeProxy(t *testing.T) {
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer auth.Close()
	social := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("suspended session reached Social")
	}))
	defer social.Close()
	t.Setenv("AUTH_SERVICE_URL", auth.URL)
	t.Setenv("SOCIAL_SERVICE_URL", social.URL)
	request := httptest.NewRequest(http.MethodGet, "/friends", nil)
	request.Header.Set("Authorization", "Bearer active-session")
	response := httptest.NewRecorder()
	funcRouter().ServeHTTP(response, request)
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestVersionedMediaRouteRequiresSession(t *testing.T) {
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer auth.Close()
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unauthenticated request reached Media")
	}))
	defer media.Close()
	t.Setenv("AUTH_SERVICE_URL", auth.URL)
	t.Setenv("MEDIA_SERVICE_URL", media.URL)
	request := httptest.NewRequest(http.MethodPost, "/v1/media/upload", nil)
	request.Header.Set("X-User-ID", "forged-user")
	response := httptest.NewRecorder()
	funcRouter().ServeHTTP(response, request)
	require.Equal(t, http.StatusUnauthorized, response.Code)
}
