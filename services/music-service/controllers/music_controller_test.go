package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/services"
)

type stubMusicRepo struct {
	lastSearch models.SongSearchFilters
	searchPage *models.SongSearchPage
	detail     *models.SongDetail
	detailErr  error
	upserted   *models.Song
}

func (s *stubMusicRepo) SearchSongs(_ context.Context, filters models.SongSearchFilters) (*models.SongSearchPage, error) {
	s.lastSearch = filters
	return s.searchPage, nil
}

func (s *stubMusicRepo) GetSongDetail(context.Context, string, string, int) (*models.SongDetail, error) {
	if s.detailErr != nil {
		return nil, s.detailErr
	}
	return s.detail, nil
}

func (s *stubMusicRepo) UpsertSong(_ context.Context, req models.CreateSongRequest) (*models.Song, error) {
	title := req.Title
	artist := req.ArtistName
	s.upserted = &models.Song{
		ID:         "song-new",
		Title:      &title,
		ArtistName: &artist,
	}
	return s.upserted, nil
}

func setupMusicTestRouter(repo *stubMusicRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if uid := c.GetHeader("X-User-ID"); uid != "" {
			c.Set("userID", uid)
		}
		c.Next()
	})
	ctrl := NewMusicController(services.NewMusicService(repo), nil, nil)
	router.GET("/api/v1/music/search", ctrl.Search)
	router.GET("/api/v1/music/:id", ctrl.GetSongByID)
	router.POST("/api/v1/music", ctrl.CreateSong)
	return router
}

func TestMusicSearchReturnsMatchingSongsAndForwardsUser(t *testing.T) {
	title := "Blinding Lights"
	artist := "The Weeknd"
	repo := &stubMusicRepo{
		searchPage: &models.SongSearchPage{
			Items: []models.Song{
				{ID: "song-1", Title: &title, ArtistName: &artist, PostsCount: 4},
			},
			Limit:  10,
			Offset: 0,
			Total:  1,
		},
	}

	router := setupMusicTestRouter(repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/music/search?q=weeknd&limit=10&offset=0", nil)
	req.Header.Set("X-User-ID", "user-42")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if repo.lastSearch.Query != "weeknd" || repo.lastSearch.RequesterID != "user-42" {
		t.Fatalf("unexpected search filters: %+v", repo.lastSearch)
	}
}

func TestMusicSearchRejectsInvalidPagination(t *testing.T) {
	repo := &stubMusicRepo{}
	router := setupMusicTestRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/music/search?q=rock&limit=abc", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestGetSongDetailReturnsAssociatedPosts(t *testing.T) {
	title := "Clocks"
	artist := "Coldplay"
	repo := &stubMusicRepo{
		detail: &models.SongDetail{
			Song: models.Song{ID: "song-7", Title: &title, ArtistName: &artist, PostsCount: 1},
			AssociatedPosts: []models.AssociatedPost{
				{ID: "post-9", AuthorID: "user-3", AuthorUsername: "chris", Content: "Gran tema", CreatedAt: time.Now().UTC()},
			},
		},
	}

	router := setupMusicTestRouter(repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/music/song-7", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body models.SongDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if len(body.AssociatedPosts) != 1 || body.AssociatedPosts[0].ID != "post-9" {
		t.Fatalf("expected associated post in response, got %+v", body)
	}
}

func TestGetSongDetailNotFound(t *testing.T) {
	repo := &stubMusicRepo{detailErr: repositories.ErrSongNotFound}
	router := setupMusicTestRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/music/missing", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestCreateSongValidatesSpotifyID(t *testing.T) {
	repo := &stubMusicRepo{}
	router := setupMusicTestRouter(repo)

	payload := []byte(`{"title":"Test","artist_name":"Artist","spotify_id":"invalid-id"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/music", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid spotify_id, got %d", rec.Code)
	}
}
