package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meloop/music-service/config"
)

func TestExpiredTokenIsRenewed(t *testing.T) {
	var tokens atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			_, _ = fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, tokens.Add(1))
			return
		}
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", tokens.Load()) {
			t.Errorf("unexpected authorization on catalog request")
		}
		_, _ = w.Write([]byte(`{"id":"track-id","name":"Song"}`))
	}))
	defer server.Close()
	catalog, err := NewSpotifyCatalog(config.Config{SpotifyClientID: "id", SpotifyClientSecret: "secret", SpotifyMarket: "CL"})
	if err != nil {
		t.Fatal(err)
	}
	catalog.client.apiURL, catalog.client.tokenURL = server.URL+"/v1", server.URL+"/api/token"
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err != nil {
		t.Fatal(err)
	}
	catalog.client.token.expiresAt = time.Now().Add(-time.Second)
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err != nil {
		t.Fatal(err)
	}
	if got := tokens.Load(); got != 2 {
		t.Fatalf("token requests = %d, want 2", got)
	}
}

func TestUnauthorizedResponseRefreshesTokenOnce(t *testing.T) {
	var tokens, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			_, _ = fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600}`, tokens.Add(1))
			return
		}
		call := calls.Add(1)
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", call) {
			t.Errorf("unexpected authorization on retry %d", call)
		}
		if call == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"id":"track-id","name":"Song"}`))
	}))
	defer server.Close()
	catalog, err := NewSpotifyCatalog(config.Config{SpotifyClientID: "id", SpotifyClientSecret: "secret", SpotifyMarket: "CL"})
	if err != nil {
		t.Fatal(err)
	}
	catalog.client.apiURL, catalog.client.tokenURL = server.URL+"/v1", server.URL+"/api/token"
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 2 || calls.Load() != 2 {
		t.Fatalf("token requests = %d, detail requests = %d", tokens.Load(), calls.Load())
	}
}

func TestSpotifyHTTPFailureAndTimeout(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(status)
			})
			_, err := catalog.Detail(context.Background(), "tracks", "track-id")
			var apiErr *SpotifyAPIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != status || apiErr.RetryAfter != "7" {
				t.Fatalf("Spotify error = %v", err)
			}
		})
	}
	t.Run("timeout", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
		})
		defer close(release)
		if _, err := catalog.client.accessToken(context.Background()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := catalog.Detail(ctx, "tracks", "track-id")
			result <- err
		}()
		select {
		case <-started:
		case err := <-result:
			t.Fatalf("request did not reach Spotify: %v", err)
		}
		if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("HTTP timeout returned %v", err)
		}
	})
}
