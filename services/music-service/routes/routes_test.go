package routes

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/controllers"
)

func TestSetupRoutesSeparatesSpotifyAndCatalogSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	controller := controllers.NewMusicController(nil, nil, nil)

	SetupRoutes(router, controller)

	registered := make(map[string]bool)
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /v1/music/search",
		"GET /v1/music/catalog/search",
		"GET /api/v1/music/search",
	} {
		if !registered[route] {
			t.Errorf("ruta esperada no registrada: %s", route)
		}
	}
}
