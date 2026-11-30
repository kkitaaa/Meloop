package repositories

import (
	"errors"
	"testing"

	"github.com/meloop/post-service/models"
)

func TestMemoryLikeRepositoryLifecycleAndIsolation(t *testing.T) {
	repo := NewMemoryLikeRepository()
	if repo.HasLiked("post", "user") || repo.CountLikes("post") != 0 {
		t.Fatal("new repository should have no likes")
	}
	first := models.Like{PostID: "post", UserID: "user"}
	if err := repo.AddLike(first); err != nil {
		t.Fatalf("AddLike: %v", err)
	}
	if !repo.HasLiked("post", "user") || repo.CountLikes("post") != 1 {
		t.Fatal("like should be present after insertion")
	}
	if err := repo.AddLike(first); !errors.Is(err, ErrLikeAlreadyExists) {
		t.Fatalf("duplicate AddLike error = %v", err)
	}
	if err := repo.AddLike(models.Like{PostID: "other", UserID: "user"}); err != nil {
		t.Fatalf("AddLike for different post: %v", err)
	}
	if repo.CountLikes("post") != 1 || repo.CountLikes("other") != 1 {
		t.Fatal("counts should be isolated by post")
	}
	if err := repo.RemoveLike("post", "missing"); !errors.Is(err, ErrLikeNotFound) {
		t.Fatalf("missing RemoveLike error = %v", err)
	}
	if err := repo.RemoveLike("post", "user"); err != nil {
		t.Fatalf("RemoveLike: %v", err)
	}
	if repo.HasLiked("post", "user") || repo.CountLikes("post") != 0 || repo.CountLikes("other") != 1 {
		t.Fatal("removed like should not affect unrelated posts")
	}
}
