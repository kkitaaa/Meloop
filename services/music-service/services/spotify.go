package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type SpotifyClient struct {
	id, secret string
	http       *http.Client
	mu         sync.Mutex
	token      string
	expires    time.Time
}

func NewSpotifyClient(id, secret string) *SpotifyClient {
	return &SpotifyClient{id: id, secret: secret, http: &http.Client{Timeout: 6 * time.Second}}
}

func (s *SpotifyClient) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expires) {
		return s.token, nil
	}
	if s.id == "" || s.secret == "" {
		return "", fmt.Errorf("Spotify credentials are not configured")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://accounts.spotify.com/api/token", strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(s.id+":"+s.secret)))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := s.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Spotify token endpoint returned %d", response.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return "", err
	}
	s.token = payload.AccessToken
	s.expires = time.Now().Add(time.Duration(payload.ExpiresIn-30) * time.Second)
	return s.token, nil
}
func (s *SpotifyClient) Exists(ctx context.Context, kind, id string) (bool, error) {
	token, err := s.accessToken(ctx)
	if err != nil {
		return false, err
	}
	endpoint := ""
	switch kind {
	case "artist":
		endpoint = "artists"
	case "cancion":
		endpoint = "tracks"
	case "track":
		endpoint = "tracks"
	default:
		return false, fmt.Errorf("unsupported Spotify item type %q", kind)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.spotify.com/v1/"+endpoint+"/"+url.PathEscape(id), nil)
	if err != nil {
		return false, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := s.http.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false, fmt.Errorf("Spotify API returned %d", response.StatusCode)
	}
	return true, nil
}
