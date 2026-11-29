package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MaxFriendRecommendationLimit es el máximo aceptado por el contrato de
// Recommendation Service corregido en PR #95 y por el endpoint versionado.
const MaxFriendRecommendationLimit = 50

// recommendationServiceTimeout cubre el tiempo que Recommendation Service puede
// tardar antes de entregar su respuesta de contingencia. No se añaden reintentos
// ni circuit breaker: esos mecanismos pertenecen al propio servicio.
const recommendationServiceTimeout = 12 * time.Second

const (
	FriendRecommendationSourceML       = "ml"
	FriendRecommendationSourceFallback = "fallback"
)

var (
	ErrRecommendationUnavailable     = errors.New("recommendation-service unavailable")
	ErrInvalidRecommendationResponse = errors.New("invalid recommendation-service response")
	ErrInvalidRecommendationLimit    = errors.New("recommendation limit must be between 1 and 50")
)

// FriendRecommendationClient consume el contrato corregido de recomendaciones
// de amistad. No implementa caché, backup, reintentos ni circuit breaker: esas
// responsabilidades permanecen en Recommendation Service.
type FriendRecommendationClient interface {
	GetFriendRecommendations(ctx context.Context, userID string, limit int) (FriendRecommendationResult, error)
}

type FriendRecommendation struct {
	UserID string
	Score  float64
	Reason string
}

type FriendRecommendationResult struct {
	UserID          string
	Recommendations []FriendRecommendation
	Source          string
	GeneratedAt     time.Time
}

type httpFriendRecommendationClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewFriendRecommendationClient(baseURL string, httpClients ...*http.Client) FriendRecommendationClient {
	httpClient := &http.Client{Timeout: recommendationServiceTimeout}
	if len(httpClients) > 0 && httpClients[0] != nil {
		httpClient = httpClients[0]
	}
	return &httpFriendRecommendationClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: httpClient,
	}
}

func (c *httpFriendRecommendationClient) GetFriendRecommendations(ctx context.Context, userID string, limit int) (FriendRecommendationResult, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return FriendRecommendationResult{}, fmt.Errorf("%w: user_id is required", ErrInvalidRecommendationResponse)
	}
	if limit < 1 || limit > MaxFriendRecommendationLimit {
		// No se recorta silenciosamente una solicitud: el límite público ya
		// valida este rango antes de llegar al cliente.
		return FriendRecommendationResult{}, ErrInvalidRecommendationLimit
	}
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return FriendRecommendationResult{}, fmt.Errorf("%w: recommendation-service is not configured", ErrRecommendationUnavailable)
	}

	endpoint := fmt.Sprintf("%s/recommendations/friends/%s?limit=%d",
		c.baseURL, url.PathEscape(userID), limit)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return FriendRecommendationResult{}, fmt.Errorf("%w: could not create request: %v", ErrRecommendationUnavailable, err)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return FriendRecommendationResult{}, fmt.Errorf("%w: %v", ErrRecommendationUnavailable, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return FriendRecommendationResult{}, fmt.Errorf("%w: status %d", ErrRecommendationUnavailable, response.StatusCode)
	}

	var payload struct {
		UserID          string `json:"user_id"`
		Recommendations []struct {
			ItemID string  `json:"item_id"`
			Score  float64 `json:"score"`
			Reason string  `json:"reason"`
		} `json:"recommendations"`
		Model        string    `json:"model"`
		FromBackup   bool      `json:"from_backup"`
		CalculatedAt time.Time `json:"calculated_at,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload); err != nil {
		return FriendRecommendationResult{}, fmt.Errorf("%w: %v", ErrInvalidRecommendationResponse, err)
	}
	if strings.TrimSpace(payload.UserID) != userID {
		return FriendRecommendationResult{}, fmt.Errorf("%w: user_id mismatch", ErrInvalidRecommendationResponse)
	}

	source, ok := friendRecommendationSource(response.Header.Get("X-Recommendations-Source"))
	if !ok {
		return FriendRecommendationResult{}, fmt.Errorf("%w: unknown recommendations source", ErrInvalidRecommendationResponse)
	}

	recommendations := make([]FriendRecommendation, 0, len(payload.Recommendations))
	for _, item := range payload.Recommendations {
		itemID := strings.TrimSpace(item.ItemID)
		if itemID == "" {
			return FriendRecommendationResult{}, fmt.Errorf("%w: recommendation without item_id", ErrInvalidRecommendationResponse)
		}
		recommendations = append(recommendations, FriendRecommendation{
			UserID: itemID,
			Score:  item.Score,
			Reason: strings.TrimSpace(item.Reason),
		})
	}

	return FriendRecommendationResult{
		UserID:          payload.UserID,
		Recommendations: recommendations,
		Source:          source,
		GeneratedAt:     payload.CalculatedAt,
	}, nil
}

func friendRecommendationSource(sourceHeader string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(sourceHeader)) {
	case FriendRecommendationSourceML:
		return FriendRecommendationSourceML, true
	case "backup", "fallback", "popular":
		return FriendRecommendationSourceFallback, true
	default:
		return "", false
	}
}
