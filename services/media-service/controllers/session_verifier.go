package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type HTTPAuthSessionVerifier struct {
	authServiceURL string
	httpClient     *http.Client
}

func NewHTTPAuthSessionVerifier(authServiceURL string) SessionVerifier {
	return &HTTPAuthSessionVerifier{
		authServiceURL: strings.TrimRight(authServiceURL, "/"),
		httpClient:     &http.Client{Timeout: 5 * time.Second},
	}
}

func (v *HTTPAuthSessionVerifier) AuthenticatedUserID(ctx context.Context, authorization string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.authServiceURL+"/auth/validate", nil)
	if err != nil {
		return "", fmt.Errorf("crear solicitud de validación de sesión: %w", err)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrSessionServiceUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return "", ErrInvalidSession
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: auth-service respondió HTTP %d", ErrSessionServiceUnavailable, resp.StatusCode)
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", fmt.Errorf("%w: respuesta inválida de auth-service: %v", ErrSessionServiceUnavailable, err)
	}
	if !result.Success {
		return "", ErrInvalidSession
	}
	if strings.TrimSpace(result.Data.ID) == "" {
		return "", ErrInvalidSession
	}
	return result.Data.ID, nil
}
