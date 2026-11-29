package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type broadPostRepo struct {
	*controllerPostRepositoryFake
	deleteErr, queryErr error
	post                *repositories.Post
	posts               []repositories.Post
}

func (r *broadPostRepo) DeletePost(context.Context, string, string) error { return r.deleteErr }
func (r *broadPostRepo) GetPostByIDExcluding(context.Context, string, string, []string) (*repositories.Post, error) {
	return r.post, r.queryErr
}
func (r *broadPostRepo) GetPostsByAuthorExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error) {
	return r.posts, r.queryErr
}
func (r *broadPostRepo) SearchPostsExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error) {
	return r.posts, r.queryErr
}
func (r *broadPostRepo) ListSearchPostAuthorIDs(context.Context, string) ([]string, error) {
	return []string{"author-1"}, r.queryErr
}
func (r *broadPostRepo) ListSavedPostAuthorIDs(context.Context, string) ([]string, error) {
	return []string{"author-1"}, r.queryErr
}

func runPostHandler(handler gin.HandlerFunc, method, path, userID string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, "/posts/:id", func(c *gin.Context) {
		c.Params = gin.Params{{Key: "id", Value: "post-1"}, {Key: "authorId", Value: "author-1"}}
		if strings.Contains(path, ":id") {
			c.Params[0].Value = ""
		}
		if userID != "" {
			c.Set("userID", userID)
		}
		handler(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, "/posts/post-1", nil))
	return recorder
}

func TestPostControllerDeleteMapsAuthorizationAndPersistenceErrors(t *testing.T) {
	repo := &broadPostRepo{controllerPostRepositoryFake: &controllerPostRepositoryFake{}}
	controller := NewPostController(services.NewPostService(repo))
	if got := runPostHandler(controller.DeletePost, http.MethodDelete, "/posts/post-1", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user status=%d", got.Code)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{
		{repositories.ErrPostNotFound, http.StatusNotFound},
		{repositories.ErrPostNotOwned, http.StatusForbidden},
		{errors.New("database unavailable"), http.StatusInternalServerError},
		{nil, http.StatusOK},
	} {
		repo.deleteErr = tc.err
		if got := runPostHandler(controller.DeletePost, http.MethodDelete, "/posts/post-1", "author"); got.Code != tc.status {
			t.Fatalf("DeletePost error %v status=%d want=%d", tc.err, got.Code, tc.status)
		}
	}
}

func TestPostControllerReadsMapServiceResultsAndErrors(t *testing.T) {
	repo := &broadPostRepo{controllerPostRepositoryFake: &controllerPostRepositoryFake{authorID: "author-1"}, post: &repositories.Post{ID: "post-1"}, posts: []repositories.Post{{ID: "post-1"}}}
	controller := NewPostController(services.NewPostService(repo, testBlockedUsers{}))
	if got := runPostHandler(controller.GetPostByID, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusOK {
		t.Fatalf("GetPostByID status=%d body=%s", got.Code, got.Body)
	}
	repo.queryErr = repositories.ErrPostNotFound
	if got := runPostHandler(controller.GetPostByID, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusNotFound {
		t.Fatalf("missing post status=%d", got.Code)
	}
	repo.queryErr = errors.New("database unavailable")
	if got := runPostHandler(controller.GetPostsByAuthor, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusInternalServerError {
		t.Fatalf("author query error status=%d", got.Code)
	}
	if got := runPostHandler(controller.Search, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusInternalServerError {
		t.Fatalf("search error status=%d", got.Code)
	}
	repo.queryErr = nil
	if got := runPostHandler(controller.GetPostsByAuthor, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusOK {
		t.Fatalf("GetPostsByAuthor status=%d", got.Code)
	}
	if got := runPostHandler(controller.Search, http.MethodGet, "/posts/post-1", "reader"); got.Code != http.StatusOK {
		t.Fatalf("Search status=%d", got.Code)
	}
}
