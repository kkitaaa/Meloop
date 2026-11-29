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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type controllerPostRepositoryFake struct {
	post          *repositories.Post
	createErr     error
	updateErr     error
	deleteErr     error
	saveErr       error
	unsaveErr     error
	authorErr     error
	authorID      string
	createArgs    []any
	updateArgs    []any
	deleteArgs    []any
	saveArgs      []any
	unsaveArgs    []any
	savedArgs     []any
	savedCalls    int
	postAccessErr error
}

func (repo *controllerPostRepositoryFake) CreatePost(_ context.Context, authorID, content string, mediaURL *string) (*repositories.Post, error) {
	repo.createArgs = []any{authorID, content, mediaURL}
	return repo.post, repo.createErr
}

func (repo *controllerPostRepositoryFake) UpdatePost(_ context.Context, postID, authorID, content string) error {
	repo.updateArgs = []any{postID, authorID, content}
	if repo.updateErr == nil && repo.post != nil {
		repo.post.Content = content
	}
	return repo.updateErr
}

func (repo *controllerPostRepositoryFake) DeletePost(_ context.Context, postID, authorID string) error {
	repo.deleteArgs = []any{postID, authorID}
	if repo.deleteErr != nil {
		return repo.deleteErr
	}
	repo.post = nil
	return nil
}
func (repo *controllerPostRepositoryFake) GetPostByIDExcluding(_ context.Context, postID, _ string, _ []string) (*repositories.Post, error) {
	if repo.postAccessErr != nil {
		return nil, repo.postAccessErr
	}
	authorID := repo.authorID
	if authorID == "" {
		authorID = "author-1"
	}
	return &repositories.Post{ID: postID, AuthorID: authorID}, nil
}
func (*controllerPostRepositoryFake) GetPostsByAuthorExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error) {
	return nil, nil
}
func (*controllerPostRepositoryFake) SearchPostsExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error) {
	return nil, nil
}
func (*controllerPostRepositoryFake) ListSearchPostAuthorIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (*controllerPostRepositoryFake) ListSavedPostAuthorIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (*controllerPostRepositoryFake) AddLike(context.Context, string, string) error { return nil }
func (repo *controllerPostRepositoryFake) GetPostAuthorID(context.Context, string) (string, error) {
	if repo.authorID == "" {
		return "author-1", repo.authorErr
	}
	return repo.authorID, repo.authorErr
}
func (repo *controllerPostRepositoryFake) SavePost(_ context.Context, userID, postID string) error {
	repo.saveArgs = []any{userID, postID}
	return repo.saveErr
}
func (repo *controllerPostRepositoryFake) UnsavePost(_ context.Context, userID, postID string) error {
	repo.unsaveArgs = []any{userID, postID}
	return repo.unsaveErr
}
func (repo *controllerPostRepositoryFake) GetSavedPosts(_ context.Context, userID string, excluded []string, limit, offset int) ([]repositories.Post, error) {
	repo.savedCalls++
	repo.savedArgs = []any{userID, excluded, limit, offset}
	return nil, nil
}
func (*controllerPostRepositoryFake) CanAccessMedia(context.Context, string, string, string, []string) (bool, error) {
	return true, nil
}
func (*controllerPostRepositoryFake) RemoveLike(context.Context, string, string) error { return nil }

func newPostControllerRequest(method, path, body, userID string, repo *controllerPostRepositoryFake) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	postService := services.NewPostService(repo, testBlockedUsers{})
	postService.SetMediaVerifier(controllerMediaVerifierFake{})
	controller := NewPostController(postService)
	route := path
	if method == http.MethodPut || method == http.MethodDelete {
		route = "/posts/:id"
	}
	router.Handle(method, route, func(c *gin.Context) {
		if userID != "" {
			c.Set("userID", userID)
		}
		switch method {
		case http.MethodPost:
			controller.CreatePost(c)
		case http.MethodPut:
			controller.UpdatePost(c)
		case http.MethodDelete:
			controller.DeletePost(c)
		}
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
	return recorder
}

type testBlockedUsers struct{}

type controllerMediaVerifierFake struct{}

func (controllerMediaVerifierFake) VerifyMedia(context.Context, string) error { return nil }

func (testBlockedUsers) BlockedWith(context.Context, string, []string) ([]string, error) {
	return nil, nil
}

type testBlockedUsersList []string

func (users testBlockedUsersList) BlockedWith(context.Context, string, []string) ([]string, error) {
	return users, nil
}

type testFriendshipValidator struct {
	userID        string
	friendID      string
	authorization string
}

func (validator *testFriendshipValidator) ValidateFriendship(_ context.Context, userID, friendID, authorization string) error {
	validator.userID = userID
	validator.friendID = friendID
	validator.authorization = authorization
	return nil
}

type testPostShareSender struct {
	senderID    string
	recipientID string
	postID      string
}

func (sender *testPostShareSender) SendPostShare(_ context.Context, senderID, recipientID, postID string) (string, error) {
	sender.senderID = senderID
	sender.recipientID = recipientID
	sender.postID = postID
	return "message-1", nil
}

func TestCreatePostReturnsPersistedPost(t *testing.T) {
	mediaURL := "posts/author-1/post.png"
	repo := &controllerPostRepositoryFake{
		post: &repositories.Post{ID: "post-1", AuthorID: "author-1", Content: "hello", UrlMultimedia: &mediaURL},
	}

	response := newPostControllerRequest(http.MethodPost, "/posts", `{"content":"hello","user_id":"attacker","media_urls":["posts/author-1/post.png"]}`, "author-1", repo)

	assert.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"id":"post-1"`)
	assert.Equal(t, []any{"author-1", "hello", &mediaURL}, repo.createArgs)
}

func TestCreatePostReturnsHTTPValidationAndPersistenceErrors(t *testing.T) {
	for _, test := range []struct {
		name       string
		userID     string
		body       string
		repoError  error
		wantStatus int
	}{
		{name: "unauthenticated", body: `{"content":"hello"}`, wantStatus: http.StatusUnauthorized},
		{name: "invalid body", userID: "author-1", body: `{`, wantStatus: http.StatusBadRequest},
		{name: "repository failure", userID: "author-1", body: `{"content":"hello"}`, repoError: errors.New("db unavailable"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &controllerPostRepositoryFake{createErr: test.repoError}
			response := newPostControllerRequest(http.MethodPost, "/posts", test.body, test.userID, repo)
			assert.Equal(t, test.wantStatus, response.Code, response.Body.String())
		})
	}
}

func TestEditAndDeletePostAuthorizationAndNotFoundResponses(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		userID     string
		repoError  error
		wantStatus int
	}{
		{name: "unauthenticated edit", method: http.MethodPut, wantStatus: http.StatusUnauthorized},
		{name: "unauthenticated delete", method: http.MethodDelete, wantStatus: http.StatusUnauthorized},
		{name: "unauthorized edit", method: http.MethodPut, userID: "reader-1", repoError: repositories.ErrUnauthorized, wantStatus: http.StatusForbidden},
		{name: "unauthorized delete", method: http.MethodDelete, userID: "reader-1", repoError: repositories.ErrUnauthorized, wantStatus: http.StatusForbidden},
		{name: "missing edit", method: http.MethodPut, userID: "author-1", repoError: repositories.ErrPostNotFound, wantStatus: http.StatusNotFound},
		{name: "missing delete", method: http.MethodDelete, userID: "author-1", repoError: repositories.ErrPostNotFound, wantStatus: http.StatusNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &controllerPostRepositoryFake{
				post:      &repositories.Post{ID: "post-1", AuthorID: "author-1", Content: "original"},
				updateErr: test.repoError,
				deleteErr: test.repoError,
			}
			response := newPostControllerRequest(test.method, "/posts/post-1", `{"content":"changed"}`, test.userID, repo)

			require.Equal(t, test.wantStatus, response.Code, response.Body.String())
			require.NotNil(t, repo.post, "rejected operations must preserve the post")
			assert.Equal(t, "original", repo.post.Content, "rejected operations must preserve original content")
		})
	}
}

func TestAuthorCanEditAndDeletePost(t *testing.T) {
	repo := &controllerPostRepositoryFake{
		post: &repositories.Post{ID: "post-1", AuthorID: "author-1", Content: "original"},
	}
	response := newPostControllerRequest(http.MethodPut, "/posts/post-1", `{"content":"edited"}`, "author-1", repo)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "edited", repo.post.Content)
	assert.Equal(t, []any{"post-1", "author-1", "edited"}, repo.updateArgs)

	response = newPostControllerRequest(http.MethodDelete, "/posts/post-1", "", "author-1", repo)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Nil(t, repo.post)
	assert.Equal(t, []any{"post-1", "author-1"}, repo.deleteArgs)
}

func TestInteractionControllerSavesAndSharesPost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &controllerPostRepositoryFake{}
	friendshipValidator := &testFriendshipValidator{}
	shareSender := &testPostShareSender{}
	service := services.NewPostServiceWithSharing(repo, testBlockedUsers{}, friendshipValidator, shareSender)
	controller := NewInteractionController(service)
	router := gin.New()
	router.POST("/posts/:id/save", func(c *gin.Context) {
		c.Set("userID", "reader-1")
		controller.SavePost(c)
	})
	router.POST("/posts/:id/share", func(c *gin.Context) {
		c.Set("userID", "reader-1")
		controller.SharePost(c)
	})

	saveResponse := httptest.NewRecorder()
	router.ServeHTTP(saveResponse, httptest.NewRequest(http.MethodPost, "/posts/post-1/save", nil))
	require.Equal(t, http.StatusOK, saveResponse.Code, saveResponse.Body.String())
	assert.Equal(t, []any{"reader-1", "post-1"}, repo.saveArgs)

	shareResponse := httptest.NewRecorder()
	shareRequest := httptest.NewRequest(http.MethodPost, "/posts/post-1/share", strings.NewReader(`{"recipient_id":"friend-1"}`))
	shareRequest.Header.Set("Authorization", "Bearer session-token")
	router.ServeHTTP(shareResponse, shareRequest)
	require.Equal(t, http.StatusOK, shareResponse.Code, shareResponse.Body.String())
	assert.Contains(t, shareResponse.Body.String(), `"message_id":"message-1"`)
	assert.NotContains(t, shareResponse.Body.String(), "share_link")
	assert.Equal(t, []string{"reader-1", "friend-1", "Bearer session-token"}, []string{
		friendshipValidator.userID,
		friendshipValidator.friendID,
		friendshipValidator.authorization,
	})
	assert.Equal(t, []string{"reader-1", "friend-1", "post-1"}, []string{
		shareSender.senderID,
		shareSender.recipientID,
		shareSender.postID,
	})
}

func TestSaveBlockedPostReturnsForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &controllerPostRepositoryFake{}
	service := services.NewPostService(repo, testBlockedUsersList{"author-1"})
	controller := NewInteractionController(service)
	router := gin.New()
	router.POST("/posts/:id/save", func(c *gin.Context) {
		c.Set("userID", "reader-1")
		controller.SavePost(c)
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/posts/post-1/save", nil))

	assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
	assert.Empty(t, repo.saveArgs, "blocked post must not reach persistence")
}

func TestGetSavedPostsValidatesPaginationBeforeRepositoryQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &controllerPostRepositoryFake{}
	controller := NewInteractionController(services.NewPostService(repo, testBlockedUsers{}))
	router := gin.New()
	router.GET("/v1/me/saved", func(c *gin.Context) {
		c.Set("userID", "reader-1")
		controller.GetSavedPosts(c)
	})

	for _, query := range []string{
		"?limit=-1",
		"?limit=51",
		"?limit=invalid",
		"?offset=-1",
		"?offset=10001",
		"?offset=invalid",
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/me/saved"+query, nil))
		assert.Equal(t, http.StatusBadRequest, recorder.Code, query)
	}
	assert.Zero(t, repo.savedCalls, "invalid pagination must not reach the repository")

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/me/saved?limit=10&offset=2", nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, 1, repo.savedCalls)
	assert.Equal(t, []any{"reader-1", []string(nil), 11, 2}, repo.savedArgs)

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/me/saved?limit=50&offset=10000", nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Equal(t, []any{"reader-1", []string(nil), 51, 10000}, repo.savedArgs)
}
