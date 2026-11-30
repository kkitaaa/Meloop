package controllers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/redis/go-redis/v9"
)

func TestFeedControllerRequiresAuthenticatedContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := NewFeedController(nil, 0)
	router := gin.New()
	router.GET("/v1/feed", controller.GetMainFeed)
	request := httptest.NewRequest(http.MethodGet, "/v1/feed", nil)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

type feedControllerRepo struct{ err error }

func (r feedControllerRepo) ListCandidates(context.Context, string, []string, []string, int) ([]repositories.FeedCandidate, error) {
	return nil, r.err
}
func (r feedControllerRepo) GetPostsByIDs(context.Context, string, []string, []string) ([]repositories.Post, error) {
	return nil, r.err
}

type feedControllerSnapshots struct {
	getErr, setErr error
	snapshot       models.FeedSnapshot
}

func (s feedControllerSnapshots) Get(context.Context, string) (models.FeedSnapshot, error) {
	return s.snapshot, s.getErr
}
func (s feedControllerSnapshots) Set(context.Context, string, models.FeedSnapshot, time.Duration) error {
	return s.setErr
}

type feedControllerBlocked struct{}

func (feedControllerBlocked) BlockedWith(context.Context, string, []string) ([]string, error) {
	return nil, nil
}

type feedControllerRecommendations struct{ err error }

func (r feedControllerRecommendations) GetPostRecommendations(context.Context, string, int) ([]services.FeedRecommendation, error) {
	return nil, r.err
}

func TestFeedControllerValidatesPaginationAndReturnsEmptyFeed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := services.NewFeedService(feedControllerRepo{}, feedControllerSnapshots{}, feedControllerBlocked{}, feedControllerRecommendations{})
	controller := NewFeedController(service, time.Second)
	request := func(query string) *httptest.ResponseRecorder {
		router := gin.New()
		router.GET("/feed", func(c *gin.Context) { c.Set("userID", "viewer"); controller.GetMainFeed(c) })
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/feed"+query, nil))
		return recorder
	}
	if got := request("?limit=abc"); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status=%d", got.Code)
	}
	if got := request("?limit=0"); got.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range limit status=%d", got.Code)
	}
	if got := request("?cursor=" + strings.Repeat("a", 1025)); got.Code != http.StatusBadRequest {
		t.Fatalf("oversized cursor status=%d", got.Code)
	}
	if got := request(""); got.Code != http.StatusOK {
		t.Fatalf("empty feed status=%d body=%s", got.Code, got.Body)
	}
}

func TestFeedControllerMapsSnapshotFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rawCursor, _ := json.Marshal(map[string]any{"snapshot_id": "expected", "offset": 0})
	cursor := base64.RawURLEncoding.EncodeToString(rawCursor)
	assertStatus := func(service *services.FeedService, query string, status int) {
		t.Helper()
		controller := NewFeedController(service, time.Second)
		router := gin.New()
		router.GET("/feed", func(c *gin.Context) { c.Set("userID", "viewer"); controller.GetMainFeed(c) })
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/feed"+query, nil))
		if recorder.Code != status {
			t.Fatalf("status=%d want=%d body=%s", recorder.Code, status, recorder.Body)
		}
	}
	assertStatus(services.NewFeedService(feedControllerRepo{}, feedControllerSnapshots{snapshot: models.FeedSnapshot{ID: "different"}}, feedControllerBlocked{}, feedControllerRecommendations{}), "?cursor="+cursor, http.StatusGone)
	assertStatus(services.NewFeedService(feedControllerRepo{}, feedControllerSnapshots{setErr: errors.New("redis unavailable")}, feedControllerBlocked{}, feedControllerRecommendations{}), "", http.StatusServiceUnavailable)
	assertStatus(services.NewFeedService(feedControllerRepo{err: errors.New("database unavailable")}, feedControllerSnapshots{}, feedControllerBlocked{}, feedControllerRecommendations{}), "", http.StatusInternalServerError)
	assertStatus(services.NewFeedService(feedControllerRepo{}, feedControllerSnapshots{getErr: redis.Nil}, feedControllerBlocked{}, feedControllerRecommendations{}), "?cursor="+cursor, http.StatusGone)
}
