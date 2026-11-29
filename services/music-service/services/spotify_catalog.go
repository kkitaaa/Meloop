package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/meloop/music-service/config"
)

const (
	spotifyAPIURL   = "https://api.spotify.com/v1"
	spotifyTokenURL = "https://accounts.spotify.com/api/token"
	maxResponseSize = 4 << 20
	spotifyTimeout  = 5 * time.Second
)

type requestIDKey struct{}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

type SpotifyAPIError struct {
	StatusCode int
	RetryAfter string
}

func (e *SpotifyAPIError) Error() string {
	return fmt.Sprintf("Spotify API returned status %d", e.StatusCode)
}

type spotifyTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

type spotifyAccessToken struct {
	value     string
	expiresAt time.Time
}

type spotifyClient struct {
	clientID     string
	clientSecret string
	market       string
	httpClient   *http.Client
	apiURL       string
	tokenURL     string

	tokenMu   sync.Mutex
	tokenGate chan struct{}
	token     spotifyAccessToken
}

type SpotifyCatalog struct {
	client *spotifyClient
	cache  SearchCache
}

func NewSpotifyCatalog(cfg config.Config) (*SpotifyCatalog, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &SpotifyCatalog{
		client: &spotifyClient{
			clientID:     cfg.SpotifyClientID,
			clientSecret: cfg.SpotifyClientSecret,
			market:       cfg.SpotifyMarket,
			httpClient:   &http.Client{Timeout: spotifyTimeout},
			apiURL:       spotifyAPIURL,
			tokenURL:     spotifyTokenURL,
			tokenGate:    make(chan struct{}, 1),
		},
	}, nil
}

func (s *SpotifyCatalog) Search(
	ctx context.Context,
	query string,
	itemType string,
	offset int,
	limit int,
) (map[string]any, error) {
	key := searchCacheKey(query, itemType, offset, limit, s.clientMarket())
	if s.cache != nil {
		cached, found, err := s.cache.Get(ctx, key)
		if err != nil {
			searchLogger.Warn("search_cache_read_failed", "error", err)
		} else if found {
			return cached, nil
		}
	}

	var result map[string]any
	var err error
	if itemType == "genre" {
		result = searchGenres(query, offset, limit)
	} else {
		result, err = s.searchSpotify(ctx, query, itemType, offset, limit)
		if err != nil {
			return nil, err
		}
	}

	if s.cache != nil {
		if err := s.cache.Set(ctx, key, result, searchCacheTTL); err != nil {
			searchLogger.Warn("search_cache_write_failed", "error", err)
		}
	}
	return result, nil
}

func (s *SpotifyCatalog) clientMarket() string {
	if s.client == nil {
		return ""
	}
	return s.client.market
}

func (s *SpotifyCatalog) Detail(
	ctx context.Context,
	itemType string,
	spotifyID string,
) (map[string]any, error) {
	return s.getDetail(ctx, itemType, spotifyID)
}

func (c *spotifyClient) get(
	ctx context.Context,
	path string,
	params url.Values,
) (map[string]any, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}

	endpoint, err := url.JoinPath(c.apiURL, path)
	if err != nil {
		return nil, err
	}
	requestURL, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	requestURL.RawQuery = params.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)

	started := time.Now()
	response, err := c.do(request)
	if err != nil {
		return nil, err
	}

	if response.StatusCode == http.StatusUnauthorized {
		c.invalidateToken(token)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		apiErr := &SpotifyAPIError{
			StatusCode: response.StatusCode,
			RetryAfter: response.Header.Get("Retry-After"),
		}
		_ = response.Body.Close()
		return nil, apiErr
	}

	var result map[string]any
	decodeErr := json.NewDecoder(io.LimitReader(response.Body, maxResponseSize)).Decode(&result)
	closeErr := response.Body.Close()
	if decodeErr != nil {
		searchLogger.Warn("spotify_response_invalid", "request_id", requestID(ctx), "endpoint", request.URL.Path, "duration_ms", time.Since(started).Milliseconds())
		return nil, fmt.Errorf("decode Spotify response: %w", decodeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close Spotify response: %w", closeErr)
	}
	return result, nil
}

func (c *spotifyClient) accessToken(ctx context.Context) (string, error) {
	select {
	case c.tokenGate <- struct{}{}:
		defer func() { <-c.tokenGate }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	c.tokenMu.Lock()
	if c.token.value != "" && time.Now().Before(c.token.expiresAt) {
		token := c.token.value
		c.tokenMu.Unlock()
		return token, nil
	}
	c.tokenMu.Unlock()

	form := url.Values{"grant_type": {"client_credentials"}}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.tokenURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", err
	}
	request.SetBasicAuth(c.clientID, c.clientSecret)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	started := time.Now()
	response, err := c.do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", &SpotifyAPIError{
			StatusCode: response.StatusCode,
			RetryAfter: response.Header.Get("Retry-After"),
		}
	}

	var tokenResponse spotifyTokenResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&tokenResponse); err != nil {
		searchLogger.Warn("spotify_response_invalid", "request_id", requestID(ctx), "endpoint", request.URL.Path, "duration_ms", time.Since(started).Milliseconds())
		return "", fmt.Errorf("decode Spotify token response: %w", err)
	}
	if tokenResponse.AccessToken == "" || tokenResponse.ExpiresIn <= 0 {
		searchLogger.Warn("spotify_response_invalid", "request_id", requestID(ctx), "endpoint", request.URL.Path, "duration_ms", time.Since(started).Milliseconds())
		return "", errors.New("Spotify returned an invalid access token response")
	}

	cacheDuration := time.Duration(tokenResponse.ExpiresIn)*time.Second - 30*time.Second
	if cacheDuration <= 0 {
		cacheDuration = time.Duration(tokenResponse.ExpiresIn) * time.Second / 2
	}
	c.tokenMu.Lock()
	c.token = spotifyAccessToken{
		value:     tokenResponse.AccessToken,
		expiresAt: time.Now().Add(cacheDuration),
	}
	c.tokenMu.Unlock()
	return tokenResponse.AccessToken, nil
}

func (c *spotifyClient) do(request *http.Request) (*http.Response, error) {
	delays := [...]time.Duration{200 * time.Millisecond, 600 * time.Millisecond}
	for attempt := 0; ; attempt++ {
		if attempt > 0 && request.GetBody != nil {
			body, err := request.GetBody()
			if err != nil {
				return nil, fmt.Errorf("recreate Spotify request body: %w", err)
			}
			request = request.Clone(request.Context())
			request.Body = body
		}
		started := time.Now()
		response, err := c.httpClient.Do(request)
		if err == nil && response.StatusCode >= 200 && response.StatusCode < 300 {
			return response, nil
		}

		status := 0
		if response != nil {
			status = response.StatusCode
		}
		searchLogger.Warn("spotify_request_failed",
			"request_id", requestID(request.Context()),
			"endpoint", request.URL.Path,
			"duration_ms", time.Since(started).Milliseconds(),
			"status", status,
			"attempt", attempt+1,
		)

		var networkErr net.Error
		retryable := status >= 500 && status <= 599 ||
			err != nil && (errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF))
		if !retryable || attempt >= len(delays) || request.Context().Err() != nil {
			return response, err
		}
		if response != nil {
			if closeErr := response.Body.Close(); closeErr != nil {
				return nil, fmt.Errorf("close Spotify response: %w", closeErr)
			}
		}
		timer := time.NewTimer(delays[attempt])
		select {
		case <-request.Context().Done():
			timer.Stop()
			return nil, request.Context().Err()
		case <-timer.C:
		}
	}
}

func (c *spotifyClient) invalidateToken(token string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.token.value == token {
		c.token = spotifyAccessToken{}
	}
}

type genre struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var availableGenres = []genre{
	{ID: "alternative", Name: "Alternativo"},
	{ID: "ambient", Name: "Ambiental"},
	{ID: "blues", Name: "Blues"},
	{ID: "classical", Name: "Clásica"},
	{ID: "country", Name: "Country"},
	{ID: "dance", Name: "Dance"},
	{ID: "electronic", Name: "Electrónica"},
	{ID: "folk", Name: "Folk"},
	{ID: "funk", Name: "Funk"},
	{ID: "hip-hop", Name: "Hip Hop"},
	{ID: "indie", Name: "Indie"},
	{ID: "jazz", Name: "Jazz"},
	{ID: "k-pop", Name: "K-pop"},
	{ID: "latin", Name: "Latino"},
	{ID: "metal", Name: "Metal"},
	{ID: "pop", Name: "Pop"},
	{ID: "punk", Name: "Punk"},
	{ID: "r-and-b", Name: "R&B"},
	{ID: "reggae", Name: "Reggae"},
	{ID: "reggaeton", Name: "Reggaetón"},
	{ID: "rock", Name: "Rock"},
	{ID: "salsa", Name: "Salsa"},
	{ID: "soul", Name: "Soul"},
	{ID: "soundtrack", Name: "Bandas sonoras"},
	{ID: "trap", Name: "Trap"},
	{ID: "urbano-chileno", Name: "Urbano chileno"},
}

func searchGenres(query string, offset int, limit int) map[string]any {
	query = strings.ToLower(strings.TrimSpace(query))
	filtered := make([]genre, 0, len(availableGenres))
	for _, item := range availableGenres {
		if strings.Contains(strings.ToLower(item.Name), query) ||
			strings.Contains(strings.ToLower(item.ID), query) {
			filtered = append(filtered, item)
		}
	}

	start := min(offset, len(filtered))
	end := min(start+limit, len(filtered))
	items := make([]musicSearchItem, 0, end-start)
	for _, item := range filtered[start:end] {
		items = append(items, musicSearchItem{
			Type: "genre", SpotifyID: item.ID, Name: item.Name, Artists: []string{},
		})
	}
	return map[string]any{
		"results": items,
		"offset":  offset,
		"limit":   limit,
		"total":   len(filtered),
	}
}
