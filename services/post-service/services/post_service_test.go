package services

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/post-service/repositories"
	"github.com/meloop/services/common/musictrack"
)

type fakePostRepository struct {
	postRepository
	calls int
	track *musictrack.Track
}

func (r *fakePostRepository) CreatePost(_ context.Context, _, _ string, _ *string, track *musictrack.Track) (*repositories.Post, error) {
	r.calls++
	r.track = track
	return &repositories.Post{}, nil
}

type fakeResolver struct {
	err error
}

func (r fakeResolver) Fetch(_ context.Context, id string) (musictrack.Track, error) {
	return musictrack.Track{SpotifyID: id, Title: "Song", Artist: "Artist"}, r.err
}

func TestCreatePostValidatesMusicBeforePersistence(t *testing.T) {
	repo := &fakePostRepository{}
	id := "1234567890123456789012"
	service := NewPostService(repo, fakeResolver{})
	if _, err := service.CreatePost(context.Background(), "user", "text", nil, id); err != nil {
		t.Fatal(err)
	}
	if repo.calls != 1 || repo.track == nil || repo.track.SpotifyID != id || repo.track.Artist != "Artist" {
		t.Fatalf("calls = %d, track = %+v", repo.calls, repo.track)
	}
}

func TestCreatePostDoesNotPersistWhenMusicUnavailable(t *testing.T) {
	repo := &fakePostRepository{}
	service := NewPostService(repo, fakeResolver{err: musictrack.ErrUnavailable})
	_, err := service.CreatePost(context.Background(), "user", "text", nil, "1234567890123456789012")
	if !errors.Is(err, musictrack.ErrUnavailable) || repo.calls != 0 {
		t.Fatalf("error = %v, repository calls = %d", err, repo.calls)
	}
}

func TestCreatePostWithoutMusicDoesNotValidateTrack(t *testing.T) {
	repo := &fakePostRepository{}
	service := NewPostService(repo, fakeResolver{err: musictrack.ErrUnavailable})
	if _, err := service.CreatePost(context.Background(), "user", "text", nil, ""); err != nil {
		t.Fatal(err)
	}
	if repo.calls != 1 || repo.track != nil {
		t.Fatalf("calls = %d, track = %+v", repo.calls, repo.track)
	}
}
