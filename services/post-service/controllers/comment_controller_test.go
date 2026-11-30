package controllers

import (
	"bytes"
	"context"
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
)

type commentControllerRepo struct {
	createErr, listErr, authorErr, authorsErr error
	comments                                  []models.Comment
	created                                   models.Comment
}

func (r *commentControllerRepo) Create(c models.Comment) (models.Comment, error) {
	r.created = c
	return c, r.createErr
}
func (r *commentControllerRepo) CreateWithOutbox(c models.Comment, buildOutbox repositories.OutboxBuilder) (models.Comment, error) {
	created, err := r.Create(c)
	if err != nil {
		return models.Comment{}, err
	}
	if buildOutbox != nil {
		if _, err := buildOutbox(created); err != nil {
			return models.Comment{}, err
		}
	}
	return created, nil
}
func (r *commentControllerRepo) GetThreadedComments(string, time.Time, int, []string) ([]models.Comment, error) {
	return r.comments, r.listErr
}
func (r *commentControllerRepo) GetPostAuthorID(string) (string, error) {
	return "post-author", nil
}
func (r *commentControllerRepo) GetCommentAuthorID(string, string) (string, error) {
	return "comment-author", r.authorErr
}
func (r *commentControllerRepo) Delete(string, string, string) error { return nil }
func (r *commentControllerRepo) ListCommentAuthorIDs(string) ([]string, error) {
	return []string{"comment-author"}, r.authorsErr
}

type commentPostAccess struct{ err, userErr error }

func (a commentPostAccess) EnsureCanInteract(context.Context, string, string) error { return a.err }
func (a commentPostAccess) EnsureCanInteractWithUser(context.Context, string, string) error {
	return a.userErr
}

type commentBlockProvider struct {
	ids []string
	err error
}

func (p commentBlockProvider) BlockedWith(context.Context, string, []string) ([]string, error) {
	return p.ids, p.err
}

func commentRequest(handler gin.HandlerFunc, method, body, userID string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, "/posts/:id/comments/:commentId/replies", func(c *gin.Context) {
		c.Params = gin.Params{{Key: "id", Value: "post-1"}, {Key: "commentId", Value: "parent-1"}}
		if userID != "" {
			c.Set("userID", userID)
		}
		handler(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, "/posts/post-1/comments/parent-1/replies", strings.NewReader(body)))
	return recorder
}

func newCommentController(repo *commentControllerRepo, access commentPostAccess, blocks commentBlockProvider) *CommentController {
	return NewCommentController(services.NewCommentService(repo), access, blocks)
}

func TestCommentControllerCreateAndReplySuccessAndValidation(t *testing.T) {
	repo := &commentControllerRepo{}
	controller := newCommentController(repo, commentPostAccess{}, commentBlockProvider{})
	if got := commentRequest(controller.CreateComment, http.MethodPost, `{"content":"hello","author_id":"spoofed"}`, "user"); got.Code != http.StatusCreated {
		t.Fatalf("CreateComment status=%d body=%s", got.Code, got.Body)
	}
	if repo.created.AuthorID != "user" || repo.created.PostID != "post-1" {
		t.Fatalf("CreateComment persisted spoofed identity: %#v", repo.created)
	}
	if got := commentRequest(controller.CreateComment, http.MethodPost, `{`, "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON status=%d", got.Code)
	}
	if got := commentRequest(controller.CreateComment, http.MethodPost, `{}`, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing user status=%d", got.Code)
	}
	repo.createErr = errors.New("write failed")
	if got := commentRequest(controller.CreateComment, http.MethodPost, `{"content":"hello"}`, "user"); got.Code != http.StatusBadRequest {
		t.Fatalf("repository error status=%d", got.Code)
	}
	repo.createErr = nil
	if got := commentRequest(controller.CreateReply, http.MethodPost, `{"content":"reply"}`, "user"); got.Code != http.StatusCreated {
		t.Fatalf("CreateReply status=%d body=%s", got.Code, got.Body)
	}
	if repo.created.ParentCommentID == nil || *repo.created.ParentCommentID != "parent-1" {
		t.Fatalf("reply parent = %#v", repo.created.ParentCommentID)
	}
	repo.authorErr = repositories.ErrParentCommentNotFound
	if got := commentRequest(controller.CreateReply, http.MethodPost, `{"content":"reply"}`, "user"); got.Code != http.StatusNotFound {
		t.Fatalf("missing parent status=%d", got.Code)
	}
	repo.authorErr = errors.New("database unavailable")
	if got := commentRequest(controller.CreateReply, http.MethodPost, `{"content":"reply"}`, "user"); got.Code != http.StatusInternalServerError {
		t.Fatalf("parent lookup failure status=%d", got.Code)
	}
	blocked := newCommentController(repo, commentPostAccess{userErr: services.ErrBlocked}, commentBlockProvider{})
	repo.authorErr = nil
	if got := commentRequest(blocked.CreateReply, http.MethodPost, `{"content":"reply"}`, "user"); got.Code != http.StatusForbidden {
		t.Fatalf("blocked reply status=%d", got.Code)
	}
}

func TestCommentControllerGetCommentsMapsRowsAndDependencyErrors(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	repo := &commentControllerRepo{comments: []models.Comment{{ID: "comment-1", AuthorID: "author", Content: "hello", CreatedAt: now, Replies: []models.Comment{{ID: "reply-1", AuthorID: "reply-author", Content: "reply"}}}}}
	controller := newCommentController(repo, commentPostAccess{}, commentBlockProvider{ids: []string{"blocked"}})
	if got := commentRequest(controller.GetComments, http.MethodGet, "", "reader"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "reply-1") {
		t.Fatalf("GetComments status=%d body=%s", got.Code, got.Body)
	}
	repo.authorsErr = errors.New("author list failed")
	if got := commentRequest(controller.GetComments, http.MethodGet, "", "reader"); got.Code != http.StatusInternalServerError {
		t.Fatalf("author list failure status=%d", got.Code)
	}
	repo.authorsErr = nil
	controller = newCommentController(repo, commentPostAccess{}, commentBlockProvider{err: errors.New("social unavailable")})
	if got := commentRequest(controller.GetComments, http.MethodGet, "", "reader"); got.Code != http.StatusInternalServerError {
		t.Fatalf("block lookup failure status=%d", got.Code)
	}
	repo.listErr = errors.New("query failed")
	controller = newCommentController(repo, commentPostAccess{}, commentBlockProvider{})
	if got := commentRequest(controller.GetComments, http.MethodGet, "", "reader"); got.Code != http.StatusInternalServerError {
		t.Fatalf("query failure status=%d", got.Code)
	}
	repo.listErr = nil
	blocked := newCommentController(repo, commentPostAccess{err: services.ErrBlocked}, commentBlockProvider{})
	if got := commentRequest(blocked.GetComments, http.MethodGet, "", "reader"); got.Code != http.StatusForbidden {
		t.Fatalf("blocked read status=%d", got.Code)
	}
}
