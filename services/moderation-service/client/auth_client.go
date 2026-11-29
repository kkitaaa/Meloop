package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/meloop/services/common/authz"
)

var ErrInvalidSession = errors.New("invalid or expired session")

type ValidatedSession struct {
	UserID string
	Role   string
}

type AuthClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewAuthClient(baseURL string) *AuthClient {
	return &AuthClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (c *AuthClient) ValidateToken(ctx context.Context, token string) (ValidatedSession, error) {
	if c == nil || c.httpClient == nil || strings.TrimSpace(c.baseURL) == "" {
		return ValidatedSession{}, errors.New("auth service is not configured")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return ValidatedSession{}, ErrInvalidSession
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/auth/validate", nil)
	if err != nil {
		return ValidatedSession{}, fmt.Errorf("create auth validation request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)

	response, err := c.httpClient.Do(request)
	if err != nil {
		return ValidatedSession{}, fmt.Errorf("call auth service: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return ValidatedSession{}, ErrInvalidSession
	}
	if response.StatusCode != http.StatusOK {
		return ValidatedSession{}, fmt.Errorf("auth service returned status %d", response.StatusCode)
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return ValidatedSession{}, fmt.Errorf("decode auth service response: %w", err)
	}
	if !result.Success || strings.TrimSpace(result.Data.ID) == "" {
		return ValidatedSession{}, errors.New("auth service returned no authenticated user")
	}
	role, valid := authz.NormalizeRole(result.Data.Role)
	if !valid {
		role = ""
	}
	return ValidatedSession{UserID: strings.TrimSpace(result.Data.ID), Role: role}, nil
}
