package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
)

func TestRegisteredRoutesRequireAuthenticationExceptHealth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	authMiddleware := controllers.AuthRequired(nil)
	SetupRoutes(router, authMiddleware, nil, nil, nil, nil, nil, nil)

	routes := router.Routes()
	if len(routes) < 2 {
		t.Fatalf("registered routes = %d, expected service routes", len(routes))
	}

	registered := make(map[string]bool, len(routes))
	for _, route := range routes {
		registered[route.Method+" "+route.Path] = true
	}
	for _, expected := range []string{
		"POST /api/v1/posts/:id/save",
		"DELETE /api/v1/posts/:id/save",
		"GET /api/v1/users/me/saved",
		"GET /api/v1/posts/search",
		"GET /api/v1/posts/:id",
		"GET /api/v1/posts/author/:authorId",
	} {
		if !registered[expected] {
			t.Errorf("missing registered route %s", expected)
		}
	}

	for _, route := range routes {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			requestPath := strings.NewReplacer(
				":postId", "post-1",
				":authorId", "author-1",
				":commentId", "comment-1",
				":id", "item-1",
			).Replace(route.Path)
			request := httptest.NewRequest(route.Method, requestPath, nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if route.Path == "/health" {
				if recorder.Code != http.StatusOK {
					t.Fatalf("public health status = %d, want %d", recorder.Code, http.StatusOK)
				}
				return
			}
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusUnauthorized, recorder.Body.String())
			}
		})
	}
}

func TestCommentLikeRoutesRequireAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	SetupCommentLikeRoutes(router, nil, controllers.AuthRequired(nil))

	want := map[string]bool{
		"POST /comments/:id/likes":           false,
		"DELETE /comments/:id/likes/:userId": false,
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
		requestPath := strings.NewReplacer(":id", "comment-1", ":userId", "caller-id").Replace(route.Path)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(route.Method, requestPath, nil))
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s status = %d, want %d", key, recorder.Code, http.StatusUnauthorized)
		}
	}
	for route, registered := range want {
		if !registered {
			t.Errorf("missing route %s", route)
		}
	}
}

func TestAdditionalRouteRegistrarsRequireAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	authMiddleware := controllers.AuthRequired(nil)

	t.Run("post read routes", func(t *testing.T) {
		router := gin.New()
		SetupPostRoutes(router.Group(""), nil, authMiddleware)
		assertAllRoutesRequireAuthentication(t, router)
	})

	t.Run("interaction routes", func(t *testing.T) {
		router := gin.New()
		SetupInteractionRoutes(router, nil, authMiddleware)
		assertAllRoutesRequireAuthentication(t, router)
		assertHasRoute(t, router, http.MethodGet, "/v1/me/saved")
		assertHasRoute(t, router, http.MethodPost, "/v1/me/saved")
		assertHasRoute(t, router, http.MethodDelete, "/v1/me/saved/:id")
		assertHasRoute(t, router, http.MethodPost, "/v1/posts/:id/save")
		assertHasRoute(t, router, http.MethodDelete, "/v1/posts/:id/save")
		assertHasRoute(t, router, http.MethodPost, "/v1/posts/:id/share")
		assertHasRoute(t, router, http.MethodPost, "/api/v1/posts/:id/save")
		assertHasRoute(t, router, http.MethodDelete, "/api/v1/posts/:id/save")
		assertHasRoute(t, router, http.MethodPost, "/api/v1/posts/:id/share")
		assertHasRoute(t, router, http.MethodGet, "/api/v1/users/me/saved")
	})

	t.Run("internal content route", func(t *testing.T) {
		router := gin.New()
		SetupInternalContentRoutes(router, nil, "service-secret")
		request := httptest.NewRequest(http.MethodGet, "/internal/v1/content/post/post-1?viewer_id=user-1", nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusUnauthorized, recorder.Body.String())
		}
	})
}

func assertHasNoRoute(t *testing.T, router *gin.Engine, method, path string) {
	t.Helper()
	for _, route := range router.Routes() {
		if route.Method == method && route.Path == path {
			t.Fatalf("unexpected duplicate route %s %s", method, path)
		}
	}
}

func assertHasRoute(t *testing.T, router *gin.Engine, method, path string) {
	t.Helper()
	for _, route := range router.Routes() {
		if route.Method == method && route.Path == path {
			return
		}
	}
	t.Fatalf("route %s %s was not registered", method, path)
}

func assertAllRoutesRequireAuthentication(t *testing.T, router *gin.Engine) {
	t.Helper()
	for _, route := range router.Routes() {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			requestPath := strings.NewReplacer(":id", "item-1", ":authorId", "author-1").Replace(route.Path)
			request := httptest.NewRequest(route.Method, requestPath, nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusUnauthorized, recorder.Body.String())
			}
		})
	}
}
