package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type stubPostRepo struct {
	lastFilters repositories.PostSearchFilters
	results     []repositories.Post
	err         error
}

func (s *stubPostRepo) CreatePost(context.Context, repositories.CreatePostParams) (*repositories.Post, error) {
	return nil, nil
}
func (s *stubPostRepo) UpdatePost(context.Context, string, string, string) error   { return nil }
func (s *stubPostRepo) DeletePost(context.Context, string, string) (string, error) { return "", nil }
func (s *stubPostRepo) GetPostByID(context.Context, string, string) (*repositories.Post, error) {
	return nil, nil
}
func (s *stubPostRepo) GetPostByIDExcluding(context.Context, string, string, []string) (*repositories.Post, error) {
	return nil, nil
}
func (s *stubPostRepo) GetPostsByAuthorExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error) {
	return nil, nil
}
func (s *stubPostRepo) SavePost(context.Context, string, string) error   { return nil }
func (s *stubPostRepo) UnsavePost(context.Context, string, string) error { return nil }
func (s *stubPostRepo) ListSavedPostAuthorIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}
func (s *stubPostRepo) GetSavedPosts(context.Context, string, []string, int, int) ([]repositories.Post, error) {
	return []repositories.Post{}, nil
}
func (s *stubPostRepo) GetPostAuthorID(context.Context, string) (string, error) {
	return "", repositories.ErrPostNotFound
}
func (s *stubPostRepo) GetPostsByAuthor(context.Context, string, string, int, int) ([]repositories.Post, error) {
	return nil, nil
}
func (s *stubPostRepo) SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	return s.SearchPostsWithFilters(ctx, repositories.PostSearchFilters{
		Query:       searchTerm,
		RequesterID: requesterID,
		Limit:       limit,
		Offset:      offset,
	})
}
func (s *stubPostRepo) SearchPostsWithFilters(_ context.Context, filters repositories.PostSearchFilters) ([]repositories.Post, error) {
	s.lastFilters = filters
	if s.err != nil {
		return nil, s.err
	}
	return s.results, nil
}
func (s *stubPostRepo) AddLike(context.Context, string, string) error    { return nil }
func (s *stubPostRepo) RemoveLike(context.Context, string, string) error { return nil }
func (s *stubPostRepo) CanAccessMedia(context.Context, string, string, string, []string) (bool, error) {
	return true, nil
}

func setupSearchTestRouter(repo *stubPostRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if uid := c.GetHeader("X-User-ID"); uid != "" {
			c.Set("userID", uid)
		}
		c.Next()
	})
	ctrl := NewPostController(services.NewPostServiceWithStorage(repo, nil))
	router.GET("/api/v1/posts/search", ctrl.Search)
	return router
}

func TestSearchPostsPassesFiltersAndReturnsMusicMetadata(t *testing.T) {
	musicID := "song-123"
	title := "Bohemian Rhapsody"
	artist := "Queen"
	repo := &stubPostRepo{
		results: []repositories.Post{
			{
				ID:             "post-1",
				AuthorID:       "user-2",
				AuthorUsername: "freddie",
				Content:        "Clásico inmortal",
				MusicID:        &musicID,
				Music: &repositories.SongSummary{
					ID:         musicID,
					Title:      &title,
					ArtistName: &artist,
				},
				CreatedAt:  time.Now().UTC(),
				LikesCount: 12,
			},
		},
	}

	router := setupSearchTestRouter(repo)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/search?q=queen&category=music&music_id=song-123&limit=15&offset=5", nil)
	req.Header.Set("X-User-ID", "requester-99")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if repo.lastFilters.Query != "queen" ||
		repo.lastFilters.Category != "music" ||
		repo.lastFilters.MusicID != "song-123" ||
		repo.lastFilters.RequesterID != "requester-99" ||
		repo.lastFilters.Limit != 15 ||
		repo.lastFilters.Offset != 5 {
		t.Fatalf("unexpected filters forwarded to repo: %+v", repo.lastFilters)
	}

	var payload []repositories.Post
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if len(payload) != 1 || payload[0].Music == nil || payload[0].Music.Title == nil || *payload[0].Music.Title != "Bohemian Rhapsody" {
		t.Fatalf("expected song metadata in response, got %+v", payload)
	}
}

func TestSearchPostsRejectsInvalidCategory(t *testing.T) {
	repo := &stubPostRepo{}
	router := setupSearchTestRouter(repo)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/posts/search?q=rock&category=invalid_cat", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for invalid category, got %d", rec.Code)
	}
}
