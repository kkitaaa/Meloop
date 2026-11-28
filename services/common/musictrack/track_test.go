package musictrack

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchValidatesAndNormalizesTrack(t *testing.T) {
	const id = "1234567890123456789012"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/music/tracks/"+id {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"spotify_id":"1234567890123456789012","name":" Song ","artists":[" Artist "]}}`))
	}))
	defer server.Close()
	client := NewClient(server.URL)
	track, err := client.Fetch(context.Background(), id)
	if err != nil || track.SpotifyID != id || track.Title != "Song" || track.Artist != "Artist" {
		t.Fatalf("track = %+v, error = %v", track, err)
	}
	if _, err := client.Fetch(context.Background(), "bad-id"); !errors.Is(err, ErrInvalidID) || requests != 1 {
		t.Fatalf("invalid ID: error = %v, requests = %d", err, requests)
	}
}

func TestFetchMapsUnavailableAndMissingTracks(t *testing.T) {
	const id = "1234567890123456789012"
	status := http.StatusNotFound
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer server.Close()
	client := NewClient(server.URL)
	if _, err := client.Fetch(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not found error = %v", err)
	}

	status = http.StatusServiceUnavailable
	if _, err := client.Fetch(context.Background(), id); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unavailable error = %v", err)
	}
}

func TestFetchRejectsIncompleteMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"data":{"spotify_id":"1234567890123456789012","name":"Song","artists":[]}}`))
	}))
	defer server.Close()
	if _, err := NewClient(server.URL).Fetch(context.Background(), "1234567890123456789012"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("incomplete track: error = %v", err)
	}
}
