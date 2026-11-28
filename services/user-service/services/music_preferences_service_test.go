package services

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/services/common/musictrack"
	"github.com/meloop/user-service/models"
)

type mockMusicPreferencesRepository struct {
	addRequest *models.AddMusicPreferenceRequest
	addLimit   int
	addCalls   int
	track      *musictrack.Track
}

func (m *mockMusicPreferencesRepository) GetMusicPreferences(
	context.Context,
	string,
) (*models.MusicPreferencesResponse, error) {
	return &models.MusicPreferencesResponse{}, nil
}

func (m *mockMusicPreferencesRepository) AddMusicPreference(
	_ context.Context,
	_ string,
	request *models.AddMusicPreferenceRequest,
	track *musictrack.Track,
	limit int,
) (*models.MusicPreferencesResponse, error) {
	m.addCalls++
	m.addRequest = request
	m.track = track
	m.addLimit = limit
	return &models.MusicPreferencesResponse{}, nil
}

func (m *mockMusicPreferencesRepository) RemoveMusicPreference(
	context.Context,
	string,
	string,
	string,
) (*models.MusicPreferencesResponse, error) {
	return &models.MusicPreferencesResponse{}, nil
}

type fakeTrackResolver struct {
	err error
}

func (f fakeTrackResolver) Fetch(_ context.Context, id string) (musictrack.Track, error) {
	return musictrack.Track{SpotifyID: id, Title: "Example song", Artist: "Artist"}, f.err
}

func TestMusicPreferencesServiceAddNormalizesAndEnforcesContract(t *testing.T) {
	repository := &mockMusicPreferencesRepository{}
	service := NewMusicPreferencesService(repository, fakeTrackResolver{})
	artworkURL := "https://i.scdn.co/image/example"
	request := &models.AddMusicPreferenceRequest{
		Type:       " Track ",
		ItemID:     " 1234567890123456789012 ",
		Name:       " Example song ",
		ArtworkURL: &artworkURL,
	}

	if _, err := service.Add(context.Background(), "user-1", request); err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if repository.addCalls != 1 || repository.addLimit != MusicPreferenceLimit {
		t.Fatalf("repository calls/limit = %d/%d", repository.addCalls, repository.addLimit)
	}
	if repository.track == nil || repository.track.Artist != "Artist" {
		t.Fatalf("validated track not passed to repository: %+v", repository.track)
	}
	if repository.addRequest.Type != "track" ||
		repository.addRequest.ItemID != "1234567890123456789012" ||
		repository.addRequest.Name != "Example song" {
		t.Fatalf("request was not normalized: %+v", repository.addRequest)
	}
	if request.Type != " Track " || request.ItemID != " 1234567890123456789012 " {
		t.Fatalf("service mutated caller request: %+v", request)
	}
}

func TestMusicPreferencesServiceAddRejectsInvalidArtworkWithoutPersistence(t *testing.T) {
	repository := &mockMusicPreferencesRepository{}
	service := NewMusicPreferencesService(repository, fakeTrackResolver{})
	artworkURL := "http://example.test/image"

	_, err := service.Add(context.Background(), "user-1", &models.AddMusicPreferenceRequest{
		Type:       "track",
		ItemID:     "1234567890123456789012",
		Name:       "Example song",
		ArtworkURL: &artworkURL,
	})
	if !errors.Is(err, ErrInvalidMusicPreference) {
		t.Fatalf("Add error = %v, want ErrInvalidMusicPreference", err)
	}

	if repository.addCalls != 0 {
		t.Fatalf("invalid preference reached repository %d times", repository.addCalls)
	}
}

func TestMusicPreferencesRejectsTrackWhenValidationUnavailable(t *testing.T) {
	repository := &mockMusicPreferencesRepository{}
	service := NewMusicPreferencesService(repository, fakeTrackResolver{err: musictrack.ErrUnavailable})
	_, err := service.Add(context.Background(), "user-1", &models.AddMusicPreferenceRequest{
		Type: "track", ItemID: "1234567890123456789012", Name: "Song",
	})
	if !errors.Is(err, musictrack.ErrUnavailable) || repository.addCalls != 0 {
		t.Fatalf("error = %v, repository calls = %d", err, repository.addCalls)
	}
}
