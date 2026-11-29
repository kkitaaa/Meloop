package routes

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
)

func TestFriendshipValidationRouteMatchesPostServiceClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	SetupRoutes(router, controllers.NewFriendshipController(nil), nil)

	for _, route := range router.Routes() {
		if route.Method == http.MethodPost && route.Path == "/friends/validate-friendship" {
			return
		}
	}
	t.Fatal("POST /friends/validate-friendship is not registered")
}
