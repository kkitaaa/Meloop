package services

import (
	"errors"
	"testing"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

type likeRepoStub struct {
	addErr, removeErr error
	count             int
	liked             bool
	added             models.Like
}

func (r *likeRepoStub) AddLike(like models.Like) error  { r.added = like; return r.addErr }
func (r *likeRepoStub) RemoveLike(string, string) error { return r.removeErr }
func (r *likeRepoStub) HasLiked(string, string) bool    { return r.liked }
func (r *likeRepoStub) CountLikes(string) int           { return r.count }

func TestLikeServiceDelegatesAndPropagatesResults(t *testing.T) {
	repo := &likeRepoStub{count: 3, liked: true}
	service := NewLikeService(repo)
	like, count, err := service.AddLike("post", "user")
	if err != nil || count != 3 || like.PostID != "post" || like.UserID != "user" || like.CreatedAt.IsZero() {
		t.Fatalf("AddLike = %#v, %d, %v", like, count, err)
	}
	if repo.added.PostID != "post" || !service.HasLiked("post", "user") || service.CountLikes("post") != 3 {
		t.Fatal("like service did not delegate to repository")
	}
	if count, err = service.RemoveLike("post", "user"); err != nil || count != 3 {
		t.Fatalf("RemoveLike = %d, %v", count, err)
	}
	repo.addErr = repositories.ErrLikeAlreadyExists
	if like, count, err = service.AddLike("post", "user"); !errors.Is(err, repositories.ErrLikeAlreadyExists) || like != nil || count != 0 {
		t.Fatalf("AddLike error result = %#v, %d, %v", like, count, err)
	}
	repo.removeErr = repositories.ErrLikeNotFound
	if count, err = service.RemoveLike("post", "user"); !errors.Is(err, repositories.ErrLikeNotFound) || count != 0 {
		t.Fatalf("RemoveLike error result = %d, %v", count, err)
	}
}

type commentRepoStub struct {
	created models.Comment
	result  models.Comment
	list    []models.Comment
	err     error
}

func (r *commentRepoStub) Create(comment models.Comment) (models.Comment, error) {
	r.created = comment
	return r.result, r.err
}
func (r *commentRepoStub) CreateWithOutbox(comment models.Comment, buildOutbox repositories.OutboxBuilder) (models.Comment, error) {
	created, err := r.Create(comment)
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
func (r *commentRepoStub) GetThreadedComments(string, time.Time, int, []string) ([]models.Comment, error) {
	return r.list, r.err
}
func (r *commentRepoStub) GetPostAuthorID(string) (string, error) { return "post-author", r.err }
func (r *commentRepoStub) GetCommentAuthorID(string, string) (string, error) {
	return "author", r.err
}
func (r *commentRepoStub) Delete(string, string, string) error { return r.err }
func (r *commentRepoStub) ListCommentAuthorIDs(string) ([]string, error) {
	return []string{"author"}, r.err
}

func TestCommentServiceBuildsCommandsAndDelegatesQueries(t *testing.T) {
	repo := &commentRepoStub{result: models.Comment{ID: "created"}, list: []models.Comment{{ID: "listed"}}}
	service := NewCommentService(repo)
	comment, err := service.CreateComment("post", models.CreateCommentRequest{AuthorID: "author", Content: "body"})
	if err != nil || comment.ID != "created" || repo.created.PostID != "post" || repo.created.ParentCommentID != nil {
		t.Fatalf("CreateComment = %#v, %v; repository input %#v", comment, err, repo.created)
	}
	comment, err = service.CreateReply("parent", "post", models.CreateCommentRequest{AuthorID: "author", Content: "reply"})
	if err != nil || comment.ID != "created" || repo.created.ParentCommentID == nil || *repo.created.ParentCommentID != "parent" {
		t.Fatalf("CreateReply = %#v, %v; repository input %#v", comment, err, repo.created)
	}
	items, err := service.GetThreadedComments("post", time.Now(), 10, []string{"blocked"})
	if err != nil || len(items) != 1 || items[0].ID != "listed" {
		t.Fatalf("GetThreadedComments = %#v, %v", items, err)
	}
	if author, err := service.GetCommentAuthorID("post", "comment"); err != nil || author != "author" {
		t.Fatalf("GetCommentAuthorID = %q, %v", author, err)
	}
	if authors, err := service.ListCommentAuthorIDs("post"); err != nil || len(authors) != 1 {
		t.Fatalf("ListCommentAuthorIDs = %v, %v", authors, err)
	}
	repo.err = errors.New("repository failed")
	if _, err := service.CreateComment("post", models.CreateCommentRequest{Content: "valid content"}); !errors.Is(err, repo.err) {
		t.Fatalf("CreateComment error = %v", err)
	}
}

type commentLikeRepoStub struct {
	addErr, removeErr error
	count             int
	added             models.CommentLike
}

func (r *commentLikeRepoStub) AddLike(like models.CommentLike) error { r.added = like; return r.addErr }
func (r *commentLikeRepoStub) RemoveLike(string, string) error       { return r.removeErr }
func (r *commentLikeRepoStub) HasLiked(string, string) bool          { return false }
func (r *commentLikeRepoStub) CountLikes(string) int                 { return r.count }

func TestCommentLikeServiceDelegatesAndPropagatesErrors(t *testing.T) {
	repo := &commentLikeRepoStub{count: 2}
	service := NewCommentLikeService(repo)
	if service.CountLikes("comment") != 2 {
		t.Fatal("CountLikes did not delegate")
	}
	like, count, err := service.AddLike("comment", "user")
	if err != nil || count != 2 || like.CommentID != "comment" || like.UserID != "user" || like.CreatedAt.IsZero() || repo.added.CommentID != "comment" {
		t.Fatalf("AddLike = %#v, %d, %v", like, count, err)
	}
	if count, err = service.RemoveLike("comment", "user"); err != nil || count != 2 {
		t.Fatalf("RemoveLike = %d, %v", count, err)
	}
	repo.addErr = repositories.ErrLikeAlreadyExists
	if like, count, err = service.AddLike("comment", "user"); !errors.Is(err, repositories.ErrLikeAlreadyExists) || like != nil || count != 0 {
		t.Fatalf("AddLike error result = %#v, %d, %v", like, count, err)
	}
	repo.removeErr = repositories.ErrLikeNotFound
	if count, err = service.RemoveLike("comment", "user"); !errors.Is(err, repositories.ErrLikeNotFound) || count != 0 {
		t.Fatalf("RemoveLike error result = %d, %v", count, err)
	}
}
