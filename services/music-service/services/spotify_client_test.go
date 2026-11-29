package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meloop/music-service/config"
)

type failingSpotifyTransport struct {
	calls atomic.Int32
}

func (t *failingSpotifyTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.calls.Add(1)
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("unavailable")}
}

func TestSpotifyRetriesNetworkFailures(t *testing.T) {
	catalog, err := NewSpotifyCatalog(config.Config{SpotifyClientID: "id", SpotifyClientSecret: "secret", SpotifyMarket: "CL"})
	if err != nil {
		t.Fatal(err)
	}
	transport := &failingSpotifyTransport{}
	catalog.client.httpClient.Transport = transport
	_, err = catalog.client.accessToken(context.Background())
	if err == nil || transport.calls.Load() != 3 {
		t.Fatalf("error = %v, attempts = %d", err, transport.calls.Load())
	}
}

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

func TestUnauthorizedResponseIsNotRetriedAndInvalidatesToken(t *testing.T) {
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
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err == nil {
		t.Fatal("expected unauthorized error")
	}
	if tokens.Load() != 1 || calls.Load() != 1 {
		t.Fatalf("4xx was retried: token requests = %d, detail requests = %d", tokens.Load(), calls.Load())
	}
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 2 || calls.Load() != 2 {
		t.Fatalf("token requests = %d, detail requests = %d", tokens.Load(), calls.Load())
	}
}

func TestSpotifyRetriesServerFailuresWithGrowingDelays(t *testing.T) {
	var calls atomic.Int32
	var times []time.Time
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		times = append(times, time.Now())
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"id":"track-id","name":"Song"}`))
	})
	if catalog.client.httpClient.Timeout != 5*time.Second {
		t.Fatalf("timeout = %v", catalog.client.httpClient.Timeout)
	}
	if _, err := catalog.Detail(context.Background(), "tracks", "track-id"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || len(times) != 3 {
		t.Fatalf("calls = %d, times = %d", calls.Load(), len(times))
	}
	if times[1].Sub(times[0]) < 200*time.Millisecond || times[2].Sub(times[1]) < 600*time.Millisecond {
		t.Fatalf("retry delays = %v, %v", times[1].Sub(times[0]), times[2].Sub(times[1]))
	}
}

func TestSpotifyRetriesTokenRequestAndPreservesBody(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
			t.Errorf("token request body invalid: %v", err)
		}
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"fake-token","expires_in":3600}`))
	}))
	defer server.Close()
	catalog, err := NewSpotifyCatalog(config.Config{SpotifyClientID: "id", SpotifyClientSecret: "secret", SpotifyMarket: "CL"})
	if err != nil {
		t.Fatal(err)
	}
	catalog.client.tokenURL = server.URL + "/api/token"
	if _, err := catalog.client.accessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("token calls = %d", calls.Load())
	}
}

func TestSpotifyStopsRetriesWhenContextCanceled(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		cancel()
		w.WriteHeader(http.StatusBadGateway)
	})
	defer cancel()
	if _, err := catalog.Detail(ctx, "tracks", "track-id"); err == nil {
		t.Fatal("expected cancellation")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls after cancellation = %d", calls.Load())
	}
}

func TestSpotifyHTTPFailureAndTimeout(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(status)
			})
			_, err := catalog.Detail(context.Background(), "tracks", "track-id")
			var apiErr *SpotifyAPIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != status || apiErr.RetryAfter != "7" {
				t.Fatalf("Spotify error = %v", err)
			}
			if calls.Load() != 1 {
				t.Fatalf("4xx calls = %d", calls.Load())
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
