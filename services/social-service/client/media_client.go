package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/meloop/services/common/httpresponse"
)

// ErrMediaResolutionFailed indica que no fue posible resolver URLs de imágenes con media-service.
var ErrMediaResolutionFailed = errors.New("fallo en la resolución de imágenes con media-service")

// MediaURLResolver resuelve claves de fotos de perfil a URLs firmadas de descarga.
type MediaURLResolver interface {
	ResolveProfileImageURLs(ctx context.Context, objectKeys []string) (map[string]string, error)
}

type httpMediaClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewMediaClient crea un cliente para el endpoint interno de media-service.
func NewMediaClient(baseURL, token string) MediaURLResolver {
	return &httpMediaClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (c *httpMediaClient) ResolveProfileImageURLs(ctx context.Context, objectKeys []string) (map[string]string, error) {
	if len(objectKeys) == 0 {
		return map[string]string{}, nil
	}

	body, err := json.Marshal(map[string]any{"object_keys": objectKeys})
	if err != nil {
		return nil, fmt.Errorf("%w: error serializando claves: %v", ErrMediaResolutionFailed, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/media/profile-urls", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: error creando petición: %v", ErrMediaResolutionFailed, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMediaResolutionFailed, err)
	}
	defer resp.Body.Close()

	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			URLs map[string]string `json:"urls"`
		} `json:"data"`
		Error *httpresponse.ErrorBody `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: respuesta inválida: %v", ErrMediaResolutionFailed, err)
	}
	if resp.StatusCode != http.StatusOK || !payload.Success {
		message := "estado inesperado"
		if payload.Error != nil && payload.Error.Message != "" {
			message = payload.Error.Message
		}
		return nil, fmt.Errorf("%w: %s", ErrMediaResolutionFailed, message)
	}
	if payload.Data.URLs == nil {
		return map[string]string{}, nil
	}
	return payload.Data.URLs, nil
}
