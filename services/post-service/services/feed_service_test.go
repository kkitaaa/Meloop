package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/redis/go-redis/v9"
)

type feedRepositoryFake struct {
	candidates []repositories.FeedCandidate
	posts      map[string]repositories.Post
	blocked    map[string]bool
	blockErr   error
}

func (repo *feedRepositoryFake) ListCandidates(context.Context, string, []string) ([]repositories.FeedCandidate, error) {
	return repo.candidates, nil
}

func (repo *feedRepositoryFake) GetPostsByIDs(_ context.Context, _ string, postIDs []string) ([]repositories.Post, error) {
	posts := make([]repositories.Post, 0, len(postIDs))
	for _, postID := range postIDs {
		if post, ok := repo.posts[postID]; ok {
			posts = append(posts, post)
		}
	}
	return posts, nil
}

func (repo *feedRepositoryFake) ExcludeBlockedAuthors(_ context.Context, _ string, authorIDs []string) ([]string, error) {
	if repo.blockErr != nil {
		return nil, repo.blockErr
	}
	allowed := make([]string, 0, len(authorIDs))
	for _, authorID := range authorIDs {
		if !repo.blocked[authorID] {
			allowed = append(allowed, authorID)
		}
	}
	return allowed, nil
}

type feedSnapshotStoreFake struct {
	snapshots map[string]models.FeedSnapshot
	lastSet   models.FeedSnapshot
	getErr    error
	setErr    error
}

func (store *feedSnapshotStoreFake) Get(_ context.Context, key string) (models.FeedSnapshot, error) {
	if store.getErr != nil {
		return models.FeedSnapshot{}, store.getErr
	}
	snapshot, exists := store.snapshots[key]
	if !exists {
		return models.FeedSnapshot{}, redis.Nil
	}
	return snapshot, nil
}

func (store *feedSnapshotStoreFake) Set(_ context.Context, key string, snapshot models.FeedSnapshot, ttl time.Duration) error {
	if ttl != feedSnapshotTTL {
		return errors.New("unexpected feed snapshot TTL")
	}
	if store.setErr != nil {
		return store.setErr
	}
	if store.snapshots == nil {
		store.snapshots = make(map[string]models.FeedSnapshot)
	}
	store.snapshots[key] = snapshot
	store.lastSet = snapshot
	return nil
}

type feedBlockFilterFake struct {
	blocked map[string]bool
	err     error
}

func (filter feedBlockFilterFake) ExcludeBlocked(_ context.Context, _ string, authorIDs []string) ([]string, error) {
	if filter.err != nil {
		return nil, filter.err
	}
	allowed := make([]string, 0, len(authorIDs))
	for _, authorID := range authorIDs {
		if !filter.blocked[authorID] {
			allowed = append(allowed, authorID)
		}
	}
	return allowed, nil
}

type feedRecommendationFake []FeedRecommendation

func (recommendations feedRecommendationFake) GetPostRecommendations(context.Context, string, int) ([]FeedRecommendation, error) {
	return recommendations, nil
}

func TestGetFeedKeepsSnapshotOrderAndFiltersBlockedAuthors(t *testing.T) {
	now := time.Now()
	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{
			{Post: repositories.Post{ID: "post-a", AuthorID: "author-a", CreatedAt: now.Add(-time.Hour)}, CommentsCount: 1},
			{Post: repositories.Post{ID: "post-a", AuthorID: "author-a", CreatedAt: now.Add(-time.Hour)}, CommentsCount: 1},
			{Post: repositories.Post{ID: "post-b", AuthorID: "author-b", CreatedAt: now.Add(-2 * time.Hour)}},
			{Post: repositories.Post{ID: "post-blocked", AuthorID: "author-blocked", CreatedAt: now}},
		},
		posts: map[string]repositories.Post{
			"post-a":       {ID: "post-a", AuthorID: "author-a"},
			"post-b":       {ID: "post-b", AuthorID: "author-b"},
			"post-blocked": {ID: "post-blocked", AuthorID: "author-blocked"},
		},
	}
	store := &feedSnapshotStoreFake{}
	service := NewFeedService(
		repo,
		store,
		feedBlockFilterFake{blocked: map[string]bool{"author-blocked": true}},
		feedRecommendationFake{{PostID: "post-b", Score: 2}},
	)

	firstPage, err := service.GetFeed(context.Background(), "viewer", 1, "")
	if err != nil {
		t.Fatalf("get first feed page: %v", err)
	}
	if len(firstPage.Posts) != 1 || firstPage.Posts[0].ID != "post-b" {
		t.Fatalf("first page = %#v, want recommended post-b", firstPage.Posts)
	}
	if firstPage.NextCursor == "" {
		t.Fatal("expected a cursor for the next page")
	}
	if got, want := store.lastSet.PostIDs, []string{"post-b", "post-a"}; !equalStrings(got, want) {
		t.Fatalf("snapshot IDs = %v, want %v", got, want)
	}

	repo.candidates = append(repo.candidates,
		repositories.FeedCandidate{Post: repositories.Post{ID: "new-post", AuthorID: "author-new", CreatedAt: now.Add(time.Minute)}})
	repo.posts["new-post"] = repositories.Post{ID: "new-post", AuthorID: "author-new"}

	secondPage, err := service.GetFeed(context.Background(), "viewer", 1, firstPage.NextCursor)
	if err != nil {
		t.Fatalf("get second feed page: %v", err)
	}
	if len(secondPage.Posts) != 1 || secondPage.Posts[0].ID != "post-a" {
		t.Fatalf("second page = %#v, want post-a from the original snapshot", secondPage.Posts)
	}
	if secondPage.NextCursor != "" {
		t.Fatalf("last page cursor = %q, want empty", secondPage.NextCursor)
	}
}

func TestGetFeedRejectsExpiredAndMalformedCursors(t *testing.T) {
	service := NewFeedService(
		&feedRepositoryFake{},
		&feedSnapshotStoreFake{},
		feedBlockFilterFake{},
		nil,
	)
	if _, err := service.GetFeed(context.Background(), "viewer", 20, "not-a-cursor"); !errors.Is(err, ErrInvalidFeedCursor) {
		t.Fatalf("malformed cursor error = %v, want ErrInvalidFeedCursor", err)
	}
	cursor, err := encodeFeedCursor(feedCursor{SnapshotID: "expired", Offset: 0})
	if err != nil {
		t.Fatalf("encode test cursor: %v", err)
	}
	if _, err := service.GetFeed(context.Background(), "viewer", 20, cursor); !errors.Is(err, ErrFeedSnapshotExpired) {
		t.Fatalf("expired cursor error = %v, want ErrFeedSnapshotExpired", err)
	}
}

func TestGetFeedFallsBackToPostgresWhenSocialServiceFails(t *testing.T) {
	socialServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "unavailable", http.StatusServiceUnavailable)
	}))
	defer socialServer.Close()

	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{
			{Post: repositories.Post{ID: "allowed", AuthorID: "author-allowed"}},
			{Post: repositories.Post{ID: "blocked", AuthorID: "author-blocked"}},
		},
		posts: map[string]repositories.Post{
			"allowed": {ID: "allowed", AuthorID: "author-allowed"},
			"blocked": {ID: "blocked", AuthorID: "author-blocked"},
		},
		blocked: map[string]bool{"author-blocked": true},
	}
	service := NewFeedService(
		repo,
		&feedSnapshotStoreFake{},
		NewSocialFeedClient(socialServer.URL, time.Second),
		nil,
	)

	page, err := service.GetFeed(context.Background(), "viewer", 20, "")
	if err != nil {
		t.Fatalf("get feed with PostgreSQL block fallback: %v", err)
	}
	if len(page.Posts) != 1 || page.Posts[0].ID != "allowed" {
		t.Fatalf("feed posts = %#v, want only allowed post", page.Posts)
	}
}

func TestGetFeedFailsClosedWhenBothBlockFiltersFail(t *testing.T) {
	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{{Post: repositories.Post{ID: "candidate", AuthorID: "author"}}},
		blockErr:   errors.New("database unavailable"),
	}
	service := NewFeedService(
		repo,
		&feedSnapshotStoreFake{},
		feedBlockFilterFake{err: errors.New("social-service unavailable")},
		nil,
	)
	if _, err := service.GetFeed(context.Background(), "viewer", 20, ""); err == nil {
		t.Fatal("expected an error when both block filters fail")
	}
}

func TestGetFeedReturnsControlledErrorWhenRedisIsUnavailable(t *testing.T) {
	now := time.Now()
	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{
			{Post: repositories.Post{ID: "post-a", AuthorID: "author-a", CreatedAt: now}},
			{Post: repositories.Post{ID: "post-b", AuthorID: "author-b", CreatedAt: now.Add(-time.Minute)}},
		},
		posts: map[string]repositories.Post{
			"post-a": {ID: "post-a", AuthorID: "author-a"},
			"post-b": {ID: "post-b", AuthorID: "author-b"},
		},
	}
	store := &feedSnapshotStoreFake{
		setErr: errors.New("redis unavailable"),
	}
	service := NewFeedService(repo, store, feedBlockFilterFake{}, nil)

	if _, err := service.GetFeed(context.Background(), "viewer", 1, ""); !errors.Is(err, ErrFeedSnapshotUnavailable) {
		t.Fatalf("first page error = %v, want ErrFeedSnapshotUnavailable", err)
	}

	store.setErr = nil
	firstPage, err := service.GetFeed(context.Background(), "viewer", 1, "")
	if err != nil {
		t.Fatalf("get first page while Redis is available: %v", err)
	}
	if firstPage.NextCursor == "" {
		t.Fatal("expected a cursor for the next page")
	}

	store.getErr = errors.New("redis unavailable")
	if _, err := service.GetFeed(context.Background(), "viewer", 1, firstPage.NextCursor); !errors.Is(err, ErrFeedSnapshotUnavailable) {
		t.Fatalf("next page error = %v, want ErrFeedSnapshotUnavailable", err)
	}
}

func TestGetFeedUsesDistinctSharedSnapshotsForConcurrentPagination(t *testing.T) {
	now := time.Now()
	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{
			{Post: repositories.Post{ID: "first", AuthorID: "author-first", CreatedAt: now}},
			{Post: repositories.Post{ID: "second", AuthorID: "author-second", CreatedAt: now.Add(-time.Minute)}},
			{Post: repositories.Post{ID: "third", AuthorID: "author-third", CreatedAt: now.Add(-2 * time.Minute)}},
		},
		posts: map[string]repositories.Post{
			"first":  {ID: "first", AuthorID: "author-first"},
			"second": {ID: "second", AuthorID: "author-second"},
			"third":  {ID: "third", AuthorID: "author-third"},
		},
	}
	store := &feedSnapshotStoreFake{}
	service := NewFeedService(repo, store, feedBlockFilterFake{}, nil)

	firstPage, err := service.GetFeed(context.Background(), "viewer", 1, "")
	if err != nil {
		t.Fatalf("create first snapshot: %v", err)
	}
	secondSnapshot, err := service.GetFeed(context.Background(), "viewer", 2, "")
	if err != nil {
		t.Fatalf("create second snapshot: %v", err)
	}
	nextPage, err := service.GetFeed(context.Background(), "viewer", 1, firstPage.NextCursor)
	if err != nil {
		t.Fatalf("continue first snapshot after creating another: %v", err)
	}
	if len(nextPage.Posts) != 1 || nextPage.Posts[0].ID != "second" {
		t.Fatalf("next page = %+v, want second post from first snapshot", nextPage)
	}
	if secondSnapshot.NextCursor == "" {
		t.Fatal("expected second snapshot to have a cursor")
	}
}

func TestGetFeedSelectsTopPostsBeforeApplyingSnapshotLimit(t *testing.T) {
	now := time.Now()
	candidates := make([]repositories.FeedCandidate, 201)
	posts := make(map[string]repositories.Post, len(candidates))
	for index := range candidates {
		id := fmt.Sprintf("post-%03d", index)
		authorID := fmt.Sprintf("author-%03d", index)
		candidates[index] = repositories.FeedCandidate{
			Post: repositories.Post{ID: id, AuthorID: authorID, CreatedAt: now},
		}
		posts[id] = repositories.Post{ID: id, AuthorID: authorID}
	}
	candidates[200].LikesCount = 1000000
	repo := &feedRepositoryFake{candidates: candidates, posts: posts}
	store := &feedSnapshotStoreFake{}
	service := NewFeedService(repo, store, feedBlockFilterFake{}, nil)

	if _, err := service.GetFeed(context.Background(), "viewer", maxFeedPageSize, ""); err != nil {
		t.Fatalf("create ranked snapshot: %v", err)
	}
	if len(store.lastSet.PostIDs) != maxFeedSnapshotPosts {
		t.Fatalf("snapshot size = %d, want %d", len(store.lastSet.PostIDs), maxFeedSnapshotPosts)
	}
	if store.lastSet.PostIDs[0] != "post-200" {
		t.Fatalf("top-ranked post = %q, want post-200", store.lastSet.PostIDs[0])
	}
}

func TestGetFeedSkipsPostsDeletedAfterSnapshot(t *testing.T) {
	now := time.Now()
	repo := &feedRepositoryFake{
		candidates: []repositories.FeedCandidate{
			{Post: repositories.Post{ID: "first", AuthorID: "author-first", CreatedAt: now}},
			{Post: repositories.Post{ID: "deleted", AuthorID: "author-deleted", CreatedAt: now.Add(-time.Minute)}},
			{Post: repositories.Post{ID: "later", AuthorID: "author-later", CreatedAt: now.Add(-2 * time.Minute)}},
		},
		posts: map[string]repositories.Post{
			"first":   {ID: "first", AuthorID: "author-first"},
			"deleted": {ID: "deleted", AuthorID: "author-deleted"},
			"later":   {ID: "later", AuthorID: "author-later"},
		},
	}
	store := &feedSnapshotStoreFake{}
	service := NewFeedService(repo, store, feedBlockFilterFake{}, nil)

	firstPage, err := service.GetFeed(context.Background(), "viewer", 1, "")
	if err != nil {
		t.Fatalf("get first page: %v", err)
	}
	delete(repo.posts, "deleted")

	secondPage, err := service.GetFeed(context.Background(), "viewer", 1, firstPage.NextCursor)
	if err != nil {
		t.Fatalf("get page after a post was deleted: %v", err)
	}
	if len(secondPage.Posts) != 1 || secondPage.Posts[0].ID != "later" {
		t.Fatalf("second page = %+v, want later post after skipping deleted post", secondPage.Posts)
	}
	if secondPage.NextCursor != "" {
		t.Fatalf("next cursor = %q, want empty", secondPage.NextCursor)
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
