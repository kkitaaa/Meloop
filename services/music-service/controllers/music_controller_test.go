package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/controllers"
	"github.com/meloop/music-service/routes"
	"github.com/meloop/music-service/services"
)

type fakeCatalog struct {
	searchResult map[string]any
	detailResult map[string]any
	err          error
}

type batchStore struct{}

func (batchStore) GetBatch(_ context.Context, ids []string) (map[string]services.UserPreferences, error) {
	result := make(map[string]services.UserPreferences, len(ids))
	for _, id := range ids {
		result[id] = services.UserPreferences{Songs: []string{}, Artists: []string{"artist"}, Genres: []string{}}
	}
	return result, nil
}

func TestInternalPreferencesBatchContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := controllers.NewMusicController(fakeCatalog{})
	ctrl.SetPreferencesBatch(services.NewPreferencesBatchService(batchStore{}, nil))
	router := gin.New()
	routes.SetupRoutes(router, ctrl)
	tooMany, err := json.Marshal(map[string]any{"user_ids": make([]string, 201)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body     string
		status   int
		expected string
	}{
		{`{"user_ids":["u1","u2"],"types":["artista"]}`, 200, `"preferences":{"u1":{"cancion":[],"artista":["artist"],"genero":[]}`},
		{`{"user_ids":[]}`, 200, `"preferences":{}`},
		{`{"user_ids":["u1"],"types":["album"]}`, 400, "INVALID_PARAMETER"},
		{string(tooMany), 422, "TOO_MANY_USERS"},
		{`{`, 400, "INVALID_PARAMETER"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/internal/v1/music/preferences/batch", strings.NewReader(tc.body)))
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.expected) {
			t.Errorf("body %s: got %d %s", tc.body, response.Code, response.Body.String())
		}
	}
	unavailable := controllers.NewMusicController(fakeCatalog{})
	unavailable.SetPreferencesBatch(services.NewPreferencesBatchService(nil, nil))
	router = gin.New()
	routes.SetupRoutes(router, unavailable)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/internal/v1/music/preferences/batch", strings.NewReader(`{"user_ids":["u1"]}`)))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "PREFERENCES_UNAVAILABLE") {
		t.Fatalf("unavailable database: got %d %s", response.Code, response.Body.String())
	}
}

func (f fakeCatalog) Search(context.Context, string, string, int, int) (map[string]any, error) {
	return f.searchResult, f.err
}

func (f fakeCatalog) Detail(context.Context, string, string) (map[string]any, error) {
	return f.detailResult, f.err
}

func (f fakeCatalog) GenreArtists(context.Context, string, int, string) (services.GenreArtistsPage, error) {
	return services.GenreArtistsPage{Artists: []services.GenreArtist{}}, f.err
}

func TestInternalGenreArtistsContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		query  string
		err    error
		status int
		code   string
	}{
		{"/internal/v1/music/genres/rock/artists", nil, http.StatusOK, `"artists":[]`},
		{"/internal/v1/music/genres/rock/artists?limit=51", nil, http.StatusBadRequest, "INVALID_PARAMETER"},
		{"/internal/v1/music/genres/unknown/artists", services.ErrGenreNotFound, http.StatusNotFound, "GENRE_NOT_FOUND"},
		{"/internal/v1/music/genres/rock/artists?cursor=bad", services.ErrInvalidCursor, http.StatusBadRequest, "INVALID_PARAMETER"},
		{"/internal/v1/music/genres/rock/artists", &services.SpotifyAPIError{StatusCode: 429, RetryAfter: "7"}, http.StatusServiceUnavailable, "MUSIC_RATE_LIMITED"},
		{"/internal/v1/music/genres/rock/artists", context.DeadlineExceeded, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE"},
	} {
		router := gin.New()
		routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{err: tc.err}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.query, nil))
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.code) {
			t.Errorf("%s: got %d %s", tc.query, response.Code, response.Body.String())
		}
		if tc.status == http.StatusOK {
			var body map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"artists", "has_more", "next_cursor", "stale", "updated_at"} {
				if _, exists := body[key]; !exists {
					t.Errorf("missing %s in %s", key, response.Body.String())
				}
			}
			if _, exists := body["data"]; exists {
				t.Errorf("internal response must not be wrapped: %s", response.Body.String())
			}
		}
		if response.Header().Get("X-Request-ID") == "" {
			t.Errorf("%s: missing request ID", tc.query)
		}
		if tc.code == "MUSIC_RATE_LIMITED" && response.Header().Get("Retry-After") != "7" {
			t.Errorf("missing Retry-After")
		}
	}
}

func TestSearchReturnsMeloopEnvelopeWithCatalogData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{
		searchResult: map[string]any{"tracks": map[string]any{"items": []any{}}},
	}))

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/music/search?q=hello&type=track", nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Tracks map[string]any `json:"tracks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Success || body.Data.Tracks == nil {
		t.Fatalf("unexpected response envelope: %s", response.Body.String())
	}
}

func TestSearchRejectsInvalidPagination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{}))

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/music/search?q=hello&offset=1001", nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "INVALID_PARAMETER") {
		t.Fatalf("got %d %s, want 400 INVALID_PARAMETER", response.Code, response.Body.String())
	}
}

func TestDetailRejectsInvalidSpotifyID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{}))

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/music/tracks/not-a-spotify-id", nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "INVALID_PARAMETER") {
		t.Fatalf("got %d %s, want 400 INVALID_PARAMETER", response.Code, response.Body.String())
	}
}

func TestRateLimitPropagatesRetryAfterWithoutProviderDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{
		err: &services.SpotifyAPIError{
			StatusCode: http.StatusTooManyRequests,
			RetryAfter: "7",
		},
	}))

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/music/search?q=hello", nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", response.Code)
	}
	if got := response.Header().Get("Retry-After"); got != "7" {
		t.Fatalf("Retry-After = %q, want 7", got)
	}
	if !strings.Contains(response.Body.String(), "MUSIC_RATE_LIMITED") {
		t.Fatalf("unexpected error body: %s", response.Body.String())
	}
}

func TestSearchValidatesUnicodeLengthAndRequestedLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{
		searchResult: map[string]any{"results": []any{}},
	}))
	cases := []struct {
		query  string
		status int
	}{
		{"/v1/music/search?q=" + url.QueryEscape(strings.Repeat("á", 100)) + "&limit=20", 200},
		{"/v1/music/search?q=" + url.QueryEscape(strings.Repeat("á", 101)), 400},
		{"/v1/music/search?q=ok&limit=21", 400},
		{"/v1/music/search?q=ok&offset=1000&limit=11", 400},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.query, nil))
		if response.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.query, response.Code, tc.status)
		}
		if tc.status == 400 && !strings.Contains(response.Body.String(), "INVALID_PARAMETER") {
			t.Errorf("%s: unexpected error: %s", tc.query, response.Body.String())
		}
	}
}

func TestDetailReturnsContractErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{&services.SpotifyAPIError{StatusCode: http.StatusNotFound}, http.StatusNotFound, "MUSIC_NOT_FOUND"},
		{&services.SpotifyAPIError{StatusCode: http.StatusBadGateway}, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE"},
		{&services.SpotifyAPIError{StatusCode: http.StatusTooManyRequests, RetryAfter: "7"}, http.StatusServiceUnavailable, "MUSIC_RATE_LIMITED"},
		{context.DeadlineExceeded, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE"},
	}

	for _, tc := range cases {
		router := gin.New()
		routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{err: tc.err}))
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/v1/music/tracks/4iV5W9uYEdYUVa79Axb7Rh", nil)
		router.ServeHTTP(response, request)
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.code) {
			t.Errorf("error %v: got %d %s", tc.err, response.Code, response.Body.String())
		}
		if tc.code == "MUSIC_RATE_LIMITED" && response.Header().Get("Retry-After") != "7" {
			t.Errorf("missing Retry-After: %v", response.Header())
		}
	}

}

func TestSearchReturnsUnavailableForProviderFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, failure := range []error{context.DeadlineExceeded, &services.SpotifyAPIError{StatusCode: http.StatusBadGateway}} {
		router := gin.New()
		routes.SetupRoutes(router, controllers.NewMusicController(fakeCatalog{err: failure}))
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/v1/music/search?q=hello", nil)
		request.Header.Set("X-Request-ID", "music-test-123")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "MUSIC_UNAVAILABLE") {
			t.Errorf("error %v: got %d %s", failure, response.Code, response.Body.String())
		}
		if response.Header().Get("X-Request-ID") != "music-test-123" {
			t.Errorf("request ID = %q", response.Header().Get("X-Request-ID"))
		}
	}
}
