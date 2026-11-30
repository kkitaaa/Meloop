package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type likeControllerRepo struct {
	addErr, removeErr error
	count             int
}

func (r *likeControllerRepo) AddLike(models.Like) error       { return r.addErr }
func (r *likeControllerRepo) RemoveLike(string, string) error { return r.removeErr }
func (*likeControllerRepo) HasLiked(string, string) bool      { return false }
func (r *likeControllerRepo) CountLikes(string) int           { return r.count }

type interactionAccessStub struct{ err error }

func (s interactionAccessStub) EnsureCanInteract(context.Context, string, string) error { return s.err }

func runLikeHandler(handler gin.HandlerFunc, method, path, userID string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, "/test", func(c *gin.Context) {
		postID := "post-1"
		if path == "/posts/:id" || path == "/comments/:id" {
			postID = ""
		}
		c.Params = gin.Params{{Key: "id", Value: postID}}
		if userID != "" {
			c.Set("userID", userID)
		}
		handler(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, "/test", nil))
	return recorder
}

func TestLikeControllerCoversValidationAccessAndRepositoryOutcomes(t *testing.T) {
	repo := &likeControllerRepo{count: 4}
	controller := NewLikeController(services.NewLikeService(repo), interactionAccessStub{})
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/posts/:id", "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("missing post ID status = %d", got.Code)
	}
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/posts/post-1", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user status = %d", got.Code)
	}
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/posts/post-1", "user"); got.Code != http.StatusCreated {
		t.Fatalf("AddLike success status = %d body=%s", got.Code, got.Body)
	}
	repo.addErr = repositories.ErrLikeAlreadyExists
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/posts/post-1", "user"); got.Code != http.StatusOK {
		t.Fatalf("duplicate AddLike status = %d", got.Code)
	}
	repo.addErr = errors.New("database failure")
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/posts/post-1", "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("failed AddLike status = %d", got.Code)
	}
	blocked := NewLikeController(services.NewLikeService(repo), interactionAccessStub{err: services.ErrBlocked})
	if got := runLikeHandler(blocked.AddLike, http.MethodPost, "/posts/post-1", "user"); got.Code != http.StatusForbidden {
		t.Fatalf("blocked AddLike status = %d", got.Code)
	}
	if got := runLikeHandler(NewLikeController(services.NewLikeService(repo)).AddLike, http.MethodPost, "/posts/post-1", "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("missing access validator status = %d", got.Code)
	}
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/posts/post-1", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user on RemoveLike status = %d", got.Code)
	}
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/posts/:id", "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("missing post ID on RemoveLike status = %d", got.Code)
	}
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/posts/post-1", "user"); got.Code != http.StatusOK {
		t.Fatalf("RemoveLike success status = %d", got.Code)
	}
	repo.removeErr = repositories.ErrLikeNotFound
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/posts/post-1", "user"); got.Code != http.StatusNotFound {
		t.Fatalf("missing like status = %d", got.Code)
	}
	repo.removeErr = errors.New("database failure")
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/posts/post-1", "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("failed RemoveLike status = %d", got.Code)
	}
}

type commentLikeControllerRepo struct {
	addErr, removeErr error
	count             int
}

func (r *commentLikeControllerRepo) AddLike(models.CommentLike) error { return r.addErr }
func (r *commentLikeControllerRepo) RemoveLike(string, string) error  { return r.removeErr }
func (*commentLikeControllerRepo) HasLiked(string, string) bool       { return false }
func (r *commentLikeControllerRepo) CountLikes(string) int            { return r.count }

func TestCommentLikeControllerValidationAndOutcomes(t *testing.T) {
	repo := &commentLikeControllerRepo{count: 2}
	controller := NewCommentLikeController(services.NewCommentLikeService(repo))
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/comments/:id", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user status = %d", got.Code)
	}
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/comments/:id", "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("missing comment status = %d", got.Code)
	}
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/comments/comment-1", "user"); got.Code != http.StatusCreated {
		t.Fatalf("AddLike success status = %d", got.Code)
	}
	repo.addErr = repositories.ErrLikeAlreadyExists
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/comments/comment-1", "user"); got.Code != http.StatusOK {
		t.Fatalf("duplicate AddLike status = %d", got.Code)
	}
	repo.addErr = errors.New("database failure")
	if got := runLikeHandler(controller.AddLike, http.MethodPost, "/comments/comment-1", "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("failed AddLike status = %d", got.Code)
	}
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/comments/:id", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user on RemoveLike status = %d", got.Code)
	}
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/comments/:id", "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("missing comment on RemoveLike status = %d", got.Code)
	}
	repo.addErr = nil
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/comments/comment-1", "user"); got.Code != http.StatusOK {
		t.Fatalf("RemoveLike success status = %d", got.Code)
	}
	repo.removeErr = repositories.ErrLikeNotFound
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/comments/comment-1", "user"); got.Code != http.StatusNotFound {
		t.Fatalf("missing like status = %d", got.Code)
	}
	repo.removeErr = errors.New("database failure")
	if got := runLikeHandler(controller.RemoveLike, http.MethodDelete, "/comments/comment-1", "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("failed RemoveLike status = %d", got.Code)
	}
}
