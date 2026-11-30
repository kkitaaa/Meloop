package services

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type postRepositoryFake struct {
	post           *repositories.Post
	posts          []repositories.Post
	authorID       string
	savedAuthorIDs []string
	createErr      error
	updateErr      error
	likeErr        error
	saveErr        error
	unsaveErr      error
	removeErr      error
	getPostErr     error
	getAuthorErr   error
	getSavedErr    error
	deleteErr      error
	mediaAllowed   bool
	mediaErr       error
	createArgs     []any
	updateArgs     []any
	authorArgs     []any
	searchArgs     []any
	saveArgs       []any
	unsaveArgs     []any
	removeArgs     []any
	likeArgs       []any
	getPostArgs    []any
	savedArgs      []any
	deletedArgs    []any
}

func (repo *postRepositoryFake) CreatePost(_ context.Context, params repositories.CreatePostParams) (*repositories.Post, error) {
	repo.createArgs = []any{params.AuthorID, params.Content, params.UrlMultimedia}
	if repo.createErr != nil {
		return nil, repo.createErr
	}
	return repo.post, nil
}

func (repo *postRepositoryFake) UpdatePost(_ context.Context, postID, authorID, content string) error {
	repo.updateArgs = []any{postID, authorID, content}
	return repo.updateErr
}

func (repo *postRepositoryFake) DeletePost(_ context.Context, postID, authorID string) (string, error) {
	repo.deletedArgs = []any{postID, authorID}
	return "", repo.deleteErr
}

func (repo *postRepositoryFake) GetPostByIDExcluding(_ context.Context, postID, requesterID string, excluded []string) (*repositories.Post, error) {
	repo.getPostArgs = []any{postID, requesterID, excluded}
	if repo.getPostErr != nil {
		return nil, repo.getPostErr
	}
	if repo.post != nil {
		return repo.post, nil
	}
	return &repositories.Post{ID: postID, AuthorID: repo.authorID}, nil
}

func (repo *postRepositoryFake) GetPostAuthorID(_ context.Context, postID string) (string, error) {
	repo.authorArgs = []any{postID}
	if repo.getAuthorErr != nil {
		return "", repo.getAuthorErr
	}
	if repo.authorID != "" {
		return repo.authorID, nil
	}
	if repo.post != nil {
		return repo.post.AuthorID, nil
	}
	return "", nil
}

func (repo *postRepositoryFake) GetPostsByAuthorExcluding(_ context.Context, authorID, requesterID string, limit, offset int, excluded []string) ([]repositories.Post, error) {
	repo.authorArgs = []any{authorID, requesterID, limit, offset, excluded}
	return repo.posts, nil
}

func (repo *postRepositoryFake) SearchPostsWithFilters(_ context.Context, filters repositories.PostSearchFilters) ([]repositories.Post, error) {
	repo.searchArgs = []any{filters.Query, filters.RequesterID, filters.Limit, filters.Offset, filters.Category, filters.MusicID, filters.AuthorID}
	return repo.posts, nil
}

func (repo *postRepositoryFake) ListSavedPostAuthorIDs(context.Context, string) ([]string, error) {
	if repo.savedAuthorIDs != nil {
		return repo.savedAuthorIDs, nil
	}
	return []string{"blocked-author"}, nil
}

func (repo *postRepositoryFake) AddLike(_ context.Context, postID, userID string) error {
	repo.likeArgs = []any{postID, userID}
	return repo.likeErr
}

func (repo *postRepositoryFake) SavePost(_ context.Context, userID, postID string) error {
	repo.saveArgs = []any{userID, postID}
	return repo.saveErr
}

func (repo *postRepositoryFake) UnsavePost(_ context.Context, userID, postID string) error {
	repo.unsaveArgs = []any{userID, postID}
	return repo.unsaveErr
}

func (repo *postRepositoryFake) GetSavedPosts(_ context.Context, userID string, excluded []string, limit, offset int) ([]repositories.Post, error) {
	repo.savedArgs = []any{userID, excluded, limit, offset}
	posts := repo.posts
	if posts == nil {
		posts = []repositories.Post{{ID: "saved"}}
	}
	return posts, repo.getSavedErr
}

func (repo *postRepositoryFake) CanAccessMedia(_ context.Context, requesterID, authorID, objectKey string, excluded []string) (bool, error) {
	repo.getPostArgs = []any{requesterID, authorID, objectKey, excluded}
	return repo.mediaAllowed, repo.mediaErr
}

func (repo *postRepositoryFake) RemoveLike(_ context.Context, postID, userID string) error {
	repo.removeArgs = []any{postID, userID}
	return repo.removeErr
}

type blockedUsersFake struct {
	ids []string
	err error
}

func (provider blockedUsersFake) BlockedWith(context.Context, string, []string) ([]string, error) {
	return provider.ids, provider.err
}

type freshBlockedUsersFake struct {
	cachedIDs []string
	freshIDs  []string
	calls     int
}

type mediaVerifierFake struct{}

func (mediaVerifierFake) VerifyMedia(context.Context, string) error { return nil }

func (provider *freshBlockedUsersFake) BlockedWith(context.Context, string, []string) ([]string, error) {
	provider.calls++
	return provider.freshIDs, nil
}

type friendshipValidatorFake struct {
	args []any
	err  error
}

func (validator *friendshipValidatorFake) ValidateFriendship(_ context.Context, userID, friendID, authorization string) error {
	validator.args = []any{userID, friendID, authorization}
	return validator.err
}

type postShareSenderFake struct {
	args      []any
	messageID string
	err       error
}

func (sender *postShareSenderFake) SendPostShare(_ context.Context, senderID, friendID, postID string) (string, error) {
	sender.args = []any{senderID, friendID, postID}
	return sender.messageID, sender.err
}

func serviceWithBlockedUsers(repo PostRepository, provider BlockedUsersProvider) *PostService {
	service := NewPostService(repo)
	service.SetBlockedUsersProvider(provider)
	return service
}

func TestCreatePostPersistsContentAndMediaURL(t *testing.T) {
	mediaURL := "posts/author-1/post.png"
	wantPost := &repositories.Post{ID: "post-1", AuthorID: "author-1", Content: "hello", UrlMultimedia: &mediaURL}
	repo := &postRepositoryFake{post: wantPost}
	service := NewPostService(repo)
	service.SetMediaVerifier(mediaVerifierFake{})

	post, err := service.CreatePost(context.Background(), CreatePostInput{
		AuthorID:  "author-1",
		Content:   "hello",
		MediaURLs: []string{mediaURL},
	})

	require.NoError(t, err)
	assert.Equal(t, wantPost, post)
	assert.Equal(t, []any{"author-1", "hello", &mediaURL}, repo.createArgs)
}

func TestCreatePostRejectsEmptyContentAndMasksRepositoryError(t *testing.T) {
	repo := &postRepositoryFake{createErr: errors.New("database unavailable")}
	service := NewPostService(repo)

	post, err := service.CreatePost(context.Background(), CreatePostInput{AuthorID: "author-1"})
	require.ErrorIs(t, err, ErrInvalidPostInput)
	assert.Nil(t, post)
	assert.Nil(t, repo.createArgs)

	post, err = service.CreatePost(context.Background(), CreatePostInput{AuthorID: "author-1", Content: "content"})
	require.ErrorIs(t, err, ErrInternalPostCreation)
	assert.Nil(t, post)
	assert.Equal(t, []any{"author-1", "content", (*string)(nil)}, repo.createArgs)
}

func TestEditPostValidatesAndUpdatesContent(t *testing.T) {
	repo := &postRepositoryFake{}
	service := NewPostService(repo)

	require.ErrorContains(t, service.EditPost(context.Background(), "post-1", "author-1", ""), "no puede estar vacío")
	assert.Nil(t, repo.updateArgs)
	require.NoError(t, service.EditPost(context.Background(), "post-1", "author-1", "edited"))
	assert.Equal(t, []any{"post-1", "author-1", "edited"}, repo.updateArgs)

	repo.updateErr = repositories.ErrPostNotFoundOrUnauthorized
	assert.ErrorIs(t, service.EditPost(context.Background(), "post-1", "author-1", "new"), repositories.ErrPostNotFoundOrUnauthorized)
}

func TestLikeSaveAndShareRespectBlockedIdentity(t *testing.T) {
	repo := &postRepositoryFake{authorID: "author-1", post: &repositories.Post{ID: "post-1", AuthorID: "author-1"}}
	service := serviceWithBlockedUsers(repo, blockedUsersFake{ids: []string{"author-1"}})
	ctx := context.Background()

	assert.ErrorIs(t, service.AddLike(ctx, "post-1", "reader-1"), ErrBlocked)
	assert.Nil(t, repo.likeArgs)
	assert.ErrorIs(t, service.SavePost(ctx, "reader-1", "post-1"), ErrBlocked)
	assert.Nil(t, repo.saveArgs)
	_, err := service.SharePost(ctx, "reader-1", "post-1", "friend-1", "Bearer token")
	assert.ErrorIs(t, err, ErrBlocked)

	validator := &friendshipValidatorFake{}
	sender := &postShareSenderFake{messageID: "message-1"}
	service = NewPostServiceWithSharing(repo, blockedUsersFake{}, validator, sender)
	require.NoError(t, service.AddLike(ctx, "post-1", "reader-1"))
	require.NoError(t, service.SavePost(ctx, "reader-1", "post-1"))
	messageID, err := service.SharePost(ctx, "reader-1", "post-1", "friend-1", "Bearer token")
	require.NoError(t, err)
	assert.Equal(t, "message-1", messageID)
	assert.Equal(t, []any{"reader-1", "friend-1", "Bearer token"}, validator.args)
	assert.Equal(t, []any{"reader-1", "friend-1", "post-1"}, sender.args)
	assert.Equal(t, []any{"post-1", "reader-1"}, repo.likeArgs)
	assert.Equal(t, []any{"reader-1", "post-1"}, repo.saveArgs)
}

func TestInteractionsUseFreshBlockStatusInsteadOfCachedStatus(t *testing.T) {
	repo := &postRepositoryFake{authorID: "author-1", post: &repositories.Post{ID: "post-1", AuthorID: "author-1"}}
	provider := &freshBlockedUsersFake{freshIDs: []string{"author-1"}}
	service := serviceWithBlockedUsers(repo, provider)

	assert.ErrorIs(t, service.AddLike(context.Background(), "post-1", "reader-1"), ErrBlocked)
	assert.ErrorIs(t, service.SavePost(context.Background(), "reader-1", "post-1"), ErrBlocked)
	_, err := service.SharePost(context.Background(), "reader-1", "post-1", "friend-1", "Bearer token")
	assert.ErrorIs(t, err, ErrBlocked)
	assert.Equal(t, 3, provider.calls)
	assert.Nil(t, repo.likeArgs)
	assert.Nil(t, repo.saveArgs)
}

func TestSaveAndShareRequirePostVisibility(t *testing.T) {
	repo := &postRepositoryFake{authorID: "author-1", getPostErr: repositories.ErrPostNotFound}
	validator := &friendshipValidatorFake{}
	sender := &postShareSenderFake{}
	service := NewPostServiceWithSharing(repo, blockedUsersFake{}, validator, sender)
	ctx := context.Background()

	assert.ErrorIs(t, service.SavePost(ctx, "reader-1", "private-post"), repositories.ErrPostNotFound)
	_, err := service.SharePost(ctx, "reader-1", "private-post", "friend-1", "Bearer token")
	assert.ErrorIs(t, err, repositories.ErrPostNotFound)
	assert.Nil(t, repo.saveArgs)
	assert.Nil(t, validator.args)
	assert.Nil(t, sender.args)
}

func TestEnsureCanInteractWithUserRejectsTargetWhoBlockedRequester(t *testing.T) {
	service := serviceWithBlockedUsers(&postRepositoryFake{}, blockedUsersFake{ids: []string{"target-1"}})
	assert.ErrorIs(t, service.EnsureCanInteractWithUser(context.Background(), "requester-1", "target-1"), ErrBlocked)
}

func TestGetSavedPostsAddsLookaheadAndNormalizesPagination(t *testing.T) {
	repo := &postRepositoryFake{savedAuthorIDs: []string{"blocked-author"}}
	service := serviceWithBlockedUsers(repo, blockedUsersFake{ids: []string{"blocked-author"}})

	posts, hasMore, err := service.GetSavedPosts(context.Background(), "reader-1", 0, -2)
	require.NoError(t, err)
	assert.False(t, hasMore)
	assert.Equal(t, []repositories.Post{{ID: "saved"}}, posts)
	assert.Equal(t, []any{"reader-1", []string{"blocked-author"}, 21, 0}, repo.savedArgs)

	repo.getSavedErr = errors.New("database unavailable")
	posts, hasMore, err = service.GetSavedPosts(context.Background(), "reader-1", 10, 0)
	require.EqualError(t, err, "database unavailable")
	assert.Nil(t, posts)
	assert.False(t, hasMore)

	repo.getSavedErr = nil
	repo.posts = []repositories.Post{{ID: "one"}, {ID: "two"}, {ID: "three"}}
	posts, hasMore, err = service.GetSavedPosts(context.Background(), "reader-1", 2, 0)
	require.NoError(t, err)
	assert.True(t, hasMore)
	assert.Equal(t, []repositories.Post{{ID: "one"}, {ID: "two"}}, posts)
	assert.Equal(t, []any{"reader-1", []string{"blocked-author"}, 3, 0}, repo.savedArgs)
}

func TestCanAccessMediaValidatesPathAndFreshBlocks(t *testing.T) {
	repo := &postRepositoryFake{mediaAllowed: true}
	blocked := &freshBlockedUsersFake{cachedIDs: []string{}, freshIDs: []string{"blocked-author"}}
	service := NewPostService(repo)
	service.SetBlockedUsersProvider(blocked)

	allowed, err := service.CanAccessMedia(context.Background(), "reader-1", "posts/author-1/image.png")
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.Equal(t, 1, blocked.calls)
	assert.Equal(t, []any{"reader-1", "author-1", "posts/author-1/image.png", []string{"blocked-author"}}, repo.getPostArgs)

	allowed, err = service.CanAccessMedia(context.Background(), "reader-1", "posts/author-1/../secret.png")
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Equal(t, 1, blocked.calls, "una clave no canónica no debe consultar permisos")
}

func TestPostQueriesApplySafePaginationAndBlockedUsers(t *testing.T) {
	repo := &postRepositoryFake{
		post:  &repositories.Post{ID: "post-1", AuthorID: "author-1"},
		posts: []repositories.Post{{ID: "post-1"}},
	}
	provider := blockedUsersFake{ids: []string{"blocked-author"}}
	service := serviceWithBlockedUsers(repo, provider)
	ctx := context.Background()

	post, err := service.GetPost(ctx, "post-1", "reader-1")
	require.NoError(t, err)
	assert.Equal(t, "post-1", post.ID)
	assert.Equal(t, []any{"post-1", "reader-1", []string{"blocked-author"}}, repo.getPostArgs)

	posts, err := service.GetAuthorPosts(ctx, "author-1", "reader-1", 500, -3)
	require.NoError(t, err)
	assert.Len(t, posts, 1)
	assert.Equal(t, []any{"author-1", "reader-1", 10, 0, []string{"blocked-author"}}, repo.authorArgs)

	posts, err = service.SearchPosts(ctx, "song", "reader-1", 5, 2)
	require.NoError(t, err)
	assert.Len(t, posts, 1)
	assert.Equal(t, []any{"song", "reader-1", 5, 2, "", "", ""}, repo.searchArgs)

	service = serviceWithBlockedUsers(repo, blockedUsersFake{err: errors.New("social service unavailable")})
	_, err = service.GetPost(ctx, "post-1", "reader-1")
	require.EqualError(t, err, "social service unavailable")

	service = NewPostService(repo)
	_, err = service.GetPost(ctx, "post-1", "reader-1")
	require.ErrorContains(t, err, "provider is not configured")
}

func TestDeleteUnsaveAndRemoveLikeDelegateToRepository(t *testing.T) {
	repo := &postRepositoryFake{authorID: "author-1"}
	service := NewPostService(repo)
	ctx := context.Background()

	require.NoError(t, service.DeletePost(ctx, "post-1", "author-1"))
	require.NoError(t, service.UnsavePost(ctx, "reader-1", "post-1"))
	require.NoError(t, service.RemoveLike(ctx, "post-1", "reader-1"))
	assert.Equal(t, []any{"post-1", "author-1"}, repo.deletedArgs)
	assert.Equal(t, []any{"reader-1", "post-1"}, repo.unsaveArgs)
	assert.Equal(t, []any{"post-1", "reader-1"}, repo.removeArgs)

	repo.deleteErr = errors.New("delete failed")
	assert.EqualError(t, service.DeletePost(ctx, "post-1", "author-1"), "delete failed")
}

func TestValidateMusicReferences(t *testing.T) {
	valid := []models.MusicReference{
		{Provider: "spotify", ReferenceID: "1234567890123456789012", ReferenceType: models.TrackReference},
		{Provider: "youtube", ReferenceID: "video-id", ReferenceType: models.AlbumReference},
	}
	require.NoError(t, ValidateMusicReferences(valid))

	for _, ref := range []models.MusicReference{
		{Provider: "spotify", ReferenceID: "123", ReferenceType: models.TrackReference},
		{Provider: "unknown", ReferenceID: "id", ReferenceType: models.TrackReference},
		{Provider: "youtube", ReferenceType: models.TrackReference},
		{Provider: "youtube", ReferenceID: "id", ReferenceType: "playlist"},
	} {
		assert.Error(t, ValidateMusicReferences([]models.MusicReference{ref}), "reference %+v should be rejected", ref)
	}
}
