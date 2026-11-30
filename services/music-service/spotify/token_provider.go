package spotify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	DefaultTokenURL      = "https://accounts.spotify.com/api/token"
	DefaultHTTPTimeout   = 5 * time.Second
	refreshThresholdFrac = 0.80
	maxTokenResponseSize = 64 << 10
)

var (
	ErrMissingCredentials = errors.New("credenciales de Spotify no configuradas (SPOTIFY_CLIENT_ID / SPOTIFY_CLIENT_SECRET)")
	ErrInvalidCredentials = errors.New("Spotify rechazó las credenciales de cliente")
	ErrInvalidTokenReply  = errors.New("Spotify devolvió una respuesta de token inválida")
)

type tokenResponse struct {
	AccessToken string \`json:"access_token"\`
	TokenType   string \`json:"token_type"\`
	ExpiresIn   int    \`json:"expires_in"\`
}

// TokenProvider mantiene en memoria el token OAuth2 de Spotify.
// refreshMu serializa las renovaciones; mu protege el estado compartido.
type TokenProvider struct {
	clientID     string
	clientSecret string
	tokenURL     string
	httpClient   *http.Client
	nowFunc      func() time.Time

	mu          sync.RWMutex
	accessToken string
	refreshAt   time.Time
	expiresAt   time.Time

	refreshMu sync.Mutex
}

func NewTokenProviderFromEnv() (*TokenProvider, error) {
	return NewTokenProvider(
		os.Getenv("SPOTIFY_CLIENT_ID"),
		os.Getenv("SPOTIFY_CLIENT_SECRET"),
	)
}

func NewTokenProvider(clientID, clientSecret string) (*TokenProvider, error) {
	return NewTokenProviderWithConfig(
		clientID,
		clientSecret,
		DefaultTokenURL,
		&http.Client{Timeout: DefaultHTTPTimeout},
	)
}

// NewTokenProviderWithConfig permite inyectar URL y cliente HTTP para pruebas.
// El timeout nunca supera los 5 segundos ni queda ilimitado.
func NewTokenProviderWithConfig(clientID, clientSecret, tokenURL string, httpClient *http.Client) (*TokenProvider, error) {
	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	if clientID == "" || clientSecret == "" {
		return nil, ErrMissingCredentials
	}

	tokenURL = strings.TrimSpace(tokenURL)
	if tokenURL == "" {
		tokenURL = DefaultTokenURL
	}
	parsedURL, err := url.ParseRequestURI(tokenURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return nil, fmt.Errorf("URL de autenticación de Spotify inválida")
	}

	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultHTTPTimeout}
	} else {
		clientCopy := *httpClient
		if clientCopy.Timeout <= 0 || clientCopy.Timeout > DefaultHTTPTimeout {
			clientCopy.Timeout = DefaultHTTPTimeout
		}
		httpClient = &clientCopy
	}

	return &TokenProvider{
		clientID:     clientID,
		clientSecret: clientSecret,
		tokenURL:     tokenURL,
		httpClient:   httpClient,
		nowFunc:      time.Now,
	}, nil
}

// Token devuelve un token reutilizable y lo renueva cuando ya transcurrió el
// 80 % de su vida útil (queda el 20 % o menos).
func (p *TokenProvider) Token(ctx context.Context) (string, error) {
	now := p.nowFunc()
	p.mu.RLock()
	token := p.accessToken
	refreshAt := p.refreshAt
	p.mu.RUnlock()

	if token != "" && now.Before(refreshAt) {
		return token, nil
	}
	return p.refresh(ctx, false)
}

// ForceRefresh fuerza una renovación explícita. Si falla, devuelve el error.
func (p *TokenProvider) ForceRefresh(ctx context.Context) (string, error) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	return p.fetchAndStore(ctx)
}

// RefreshAfterUnauthorized renueva el token rechazado por Spotify.
// Si otra goroutine ya lo renovó, reutiliza ese token en vez de solicitar otro.
func (p *TokenProvider) RefreshAfterUnauthorized(ctx context.Context, rejectedToken string) (string, error) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	now := p.nowFunc()
	p.mu.RLock()
	currentToken := p.accessToken
	expiresAt := p.expiresAt
	p.mu.RUnlock()

	if currentToken != "" && currentToken != rejectedToken && now.Before(expiresAt) {
		return currentToken, nil
	}
	return p.fetchAndStore(ctx)
}

// Do ejecuta una petición autenticada a la API de Spotify. Si Spotify responde
// 401, renueva el token una vez y repite la petición cuando el cuerpo es reproducible.
func (p *TokenProvider) Do(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("la petición HTTP no puede ser nil")
	}

	token, err := p.Token(req.Context())
	if err != nil {
		return nil, err
	}

	replayable := req.Body == nil || req.GetBody != nil
	firstRequest, err := cloneRequestWithToken(req, token)
	if err != nil {
		return nil, err
	}
	response, err := p.httpClient.Do(firstRequest)
	if err != nil || response.StatusCode != http.StatusUnauthorized || !replayable {
		return response, err
	}

	if response.Body != nil {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}

	refreshedToken, err := p.RefreshAfterUnauthorized(req.Context(), token)
	if err != nil {
		return nil, err
	}

	retryRequest, err := cloneRequestWithToken(req, refreshedToken)
	if err != nil {
		return nil, err
	}
	return p.httpClient.Do(retryRequest)
}

func cloneRequestWithToken(req *http.Request, token string) (*http.Request, error) {
	cloned := req.Clone(req.Context())
	cloned.Header = req.Header.Clone()
	if req.Body != nil {
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, fmt.Errorf("no se pudo reproducir el cuerpo de la petición: %w", err)
			}
			cloned.Body = body
		} else {
			cloned.Body = req.Body
		}
	}
	cloned.Header.Set("Authorization", "Bearer "+token)
	return cloned, nil
}

func (p *TokenProvider) refresh(ctx context.Context, force bool) (string, error) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	now := p.nowFunc()
	p.mu.RLock()
	currentToken := p.accessToken
	refreshAt := p.refreshAt
	expiresAt := p.expiresAt
	p.mu.RUnlock()

	if !force && currentToken != "" && now.Before(refreshAt) {
		return currentToken, nil
	}

	token, expiresIn, statusCode, err := p.fetchTokenFromSpotify(ctx)
	if err != nil {
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusBadRequest {
			return "", fmt.Errorf("%w: %v", ErrInvalidCredentials, err)
		}
		if !force && currentToken != "" && now.Before(expiresAt) {
			log.Printf("[WARN] Spotify no está disponible; se reutiliza el token vigente hasta %s", expiresAt.Format(time.RFC3339))
			return currentToken, nil
		}
		return "", fmt.Errorf("error obteniendo token de Spotify: %w", err)
	}

	p.storeToken(token, expiresIn)
	return token, nil
}

func (p *TokenProvider) fetchAndStore(ctx context.Context) (string, error) {
	token, expiresIn, statusCode, err := p.fetchTokenFromSpotify(ctx)
	if err != nil {
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusBadRequest {
			return "", fmt.Errorf("%w: %v", ErrInvalidCredentials, err)
		}
		return "", fmt.Errorf("error obteniendo token de Spotify: %w", err)
	}
	p.storeToken(token, expiresIn)
	return token, nil
}

func (p *TokenProvider) storeToken(token string, expiresIn int) {
	obtainedAt := p.nowFunc()
	ttl := time.Duration(expiresIn) * time.Second

	p.mu.Lock()
	p.accessToken = token
	p.refreshAt = obtainedAt.Add(time.Duration(float64(ttl) * refreshThresholdFrac))
	p.expiresAt = obtainedAt.Add(ttl)
	p.mu.Unlock()
}

func (p *TokenProvider) fetchTokenFromSpotify(ctx context.Context) (string, int, int, error) {
	form := url.Values{}
	form.Set("grant_type", "client_credentials")

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.tokenURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", 0, 0, fmt.Errorf("no se pudo construir la petición de token: %w", err)
	}

	credentials := base64.StdEncoding.EncodeToString([]byte(p.clientID + ":" + p.clientSecret))
	req.Header.Set("Authorization", "Basic "+credentials)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	response, err := p.httpClient.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxTokenResponseSize))
	if err != nil {
		return "", 0, response.StatusCode, fmt.Errorf("no se pudo leer la respuesta de Spotify: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return "", 0, response.StatusCode, fmt.Errorf(
			"Spotify respondió HTTP %d: %s",
			response.StatusCode,
			strings.TrimSpace(string(body)),
		)
	}

	var payload tokenResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", 0, response.StatusCode, fmt.Errorf("%w: JSON no válido: %v", ErrInvalidTokenReply, err)
	}
	if strings.TrimSpace(payload.AccessToken) == "" || payload.ExpiresIn <= 0 {
		return "", 0, response.StatusCode, fmt.Errorf("%w: faltan access_token o expires_in válido", ErrInvalidTokenReply)
	}

	return payload.AccessToken, payload.ExpiresIn, response.StatusCode, nil
}
