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

func TestVersionedSocialSuggestionsForwardsPathQueryAndBearer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	forwarded := make(chan string, 1)
	authorizations := make(chan string, 1)
	socialService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded <- r.Method + " " + r.URL.RequestURI()
		authorizations <- r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer socialService.Close()

	t.Setenv("SOCIAL_SERVICE_URL", socialService.URL)
	gateway := httptest.NewServer(funcRouter())
	defer gateway.Close()

	request, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/social/suggestions?limit=10", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer session-token")

	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Equal(t, "GET /v1/social/suggestions?limit=10", <-forwarded)
	require.Equal(t, "Bearer session-token", <-authorizations)
}

func funcRouter() http.Handler {
	router := gin.New()
	SetupRoutes(router)
	return router
}
