package spotify

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenProvider_InitialFetchAndReuse(t *testing.T) {
	var calls int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Method != http.MethodPost {
			t.Errorf("método esperado POST, recibido %s", r.Method)
		}
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("test-id:test-secret"))
		if got := r.Header.Get("Authorization"); got != expectedAuth {
			t.Errorf("Authorization esperado %q, recibido %q", expectedAuth, got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "grant_type=client_credentials" {
			t.Errorf("body inesperado: %s", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{"access_token":"token-inicial-123","token_type":"Bearer","expires_in":3600}\`))
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("test-id", "test-secret", server.URL, nil)
	if err != nil {
		t.Fatalf("error creando TokenProvider: %v", err)
	}
	if provider.httpClient.Timeout != 5*time.Second {
		t.Fatalf("timeout esperado 5s, obtenido %v", provider.httpClient.Timeout)
	}

	for i := 0; i < 5; i++ {
		token, err := provider.Token(context.Background())
		if err != nil || token != "token-inicial-123" {
			t.Fatalf("llamada %d: token=%q err=%v", i, token, err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("se esperaba 1 petición a Spotify, hubo %d", got)
	}
}

func TestTokenProvider_AutoRefreshAt80Percent(t *testing.T) {
	var calls int32
	currentTime := time.Date(2026, 11, 17, 16, 0, 0, 0, time.UTC)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, \`{"access_token":"token-v%d","token_type":"Bearer","expires_in":1000}\`, n)
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider.nowFunc = func() time.Time { return currentTime }

	token, err := provider.Token(context.Background())
	if err != nil || token != "token-v1" {
		t.Fatalf("esperado token-v1, obtenido %q (err=%v)", token, err)
	}

	currentTime = currentTime.Add(799 * time.Second)
	token, err = provider.Token(context.Background())
	if err != nil || token != "token-v1" || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("no debió renovar antes del 80%%; token=%q calls=%d err=%v", token, calls, err)
	}

	currentTime = currentTime.Add(time.Second)
	token, err = provider.Token(context.Background())
	if err != nil || token != "token-v2" {
		t.Fatalf("esperado token-v2 al alcanzar el 80%%, obtenido %q (err=%v)", token, err)
	}
}

func TestTokenProvider_DoRefreshesAndRetriesAfterSpotify401(t *testing.T) {
	var tokenCalls int32
	var apiCalls int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			n := atomic.AddInt32(&tokenCalls, 1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, \`{"access_token":"token-v%d","token_type":"Bearer","expires_in":3600}\`, n)
		case "/v1/me":
			atomic.AddInt32(&apiCalls, 1)
			switch r.Header.Get("Authorization") {
			case "Bearer token-v1":
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(\`{"error":"invalid_token"}\`))
			case "Bearer token-v2":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(\`{"id":"spotify-user"}\`))
			default:
				t.Errorf("Authorization inesperada: %q", r.Header.Get("Authorization"))
				w.WriteHeader(http.StatusUnauthorized)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", server.URL+"/api/token", nil)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := provider.Do(req)
	if err != nil {
		t.Fatalf("Do devolvió error: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("se esperaba HTTP 200 después de renovar, se obtuvo %d", response.StatusCode)
	}
	if got := atomic.LoadInt32(&tokenCalls); got != 2 {
		t.Fatalf("se esperaban 2 solicitudes de token, hubo %d", got)
	}
	if got := atomic.LoadInt32(&apiCalls); got != 2 {
		t.Fatalf("se esperaban 2 solicitudes a la API, hubo %d", got)
	}
}

func TestTokenProvider_ConcurrentRefreshDeduplication(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		time.Sleep(40 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{"access_token":"token-concurrente","token_type":"Bearer","expires_in":3600}\`))
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 20
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]string, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = provider.Token(context.Background())
		}(i)
	}
	wg.Wait()

	for i := range workers {
		if errs[i] != nil || results[i] != "token-concurrente" {
			t.Fatalf("worker %d: token=%q err=%v", i, results[i], errs[i])
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("se esperaba una única renovación concurrente, hubo %d", got)
	}
}

func TestTokenProvider_RefreshAfterUnauthorizedReusesConcurrentRefresh(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, \`{"access_token":"token-%d","token_type":"Bearer","expires_in":3600}\`, n)
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldToken, err := provider.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	const workers = 20
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]string, workers)
	errs := make([]error, workers)
	for i := range workers {
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = provider.RefreshAfterUnauthorized(context.Background(), oldToken)
		}(i)
	}
	wg.Wait()

	for i := range workers {
		if errs[i] != nil || results[i] != "token-2" {
			t.Fatalf("worker %d: token=%q err=%v", i, results[i], errs[i])
		}
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("se esperaban dos llamadas en total (inicial y una renovación), hubo %d", got)
	}
}

func TestTokenProvider_InvalidCredentialsAndSpotifyDownFallback(t *testing.T) {
	if _, err := NewTokenProvider("", "secret"); !errors.Is(err, ErrMissingCredentials) {
		t.Fatalf("esperado ErrMissingCredentials, obtenido %v", err)
	}

	authFailure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(\`{"error":"invalid_client"}\`))
	}))
	defer authFailure.Close()

	providerFailure, err := NewTokenProviderWithConfig("bad-id", "bad-secret", authFailure.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := providerFailure.Token(context.Background()); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("esperado ErrInvalidCredentials, obtenido %v", err)
	}

	var failMode int32
	currentTime := time.Date(2026, 11, 17, 17, 0, 0, 0, time.UTC)
	flakyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&failMode) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("service unavailable"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{"access_token":"token-respaldo","token_type":"Bearer","expires_in":1000}\`))
	}))
	defer flakyServer.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", flakyServer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider.nowFunc = func() time.Time { return currentTime }

	token, err := provider.Token(context.Background())
	if err != nil || token != "token-respaldo" {
		t.Fatalf("falló obtención inicial: token=%q err=%v", token, err)
	}

	atomic.StoreInt32(&failMode, 1)
	currentTime = currentTime.Add(850 * time.Second)
	fallbackToken, err := provider.Token(context.Background())
	if err != nil || fallbackToken != "token-respaldo" {
		t.Fatalf("debía reutilizar el token vigente: token=%q err=%v", fallbackToken, err)
	}

	currentTime = currentTime.Add(151 * time.Second)
	if _, err := provider.Token(context.Background()); err == nil {
		t.Fatal("se esperaba error cuando el token expiró y Spotify seguía caído")
	}
}

func TestTokenProvider_RejectsMalformedTokenResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{"access_token":"token-sin-expiracion","expires_in":0}\`))
	}))
	defer server.Close()

	provider, err := NewTokenProviderWithConfig("id", "secret", server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Token(context.Background()); !errors.Is(err, ErrInvalidTokenReply) {
		t.Fatalf("se esperaba ErrInvalidTokenReply, obtenido %v", err)
	}
}
