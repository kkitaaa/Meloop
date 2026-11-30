package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type PostMediaVerifier interface {
	VerifyMedia(ctx context.Context, key string) error
}

type HTTPPostMediaVerifier struct {
	baseURL string
	client  *http.Client
}

func NewHTTPPostMediaVerifier(baseURL string, timeout time.Duration) *HTTPPostMediaVerifier {
	return &HTTPPostMediaVerifier{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: timeout},
	}
}

func (v *HTTPPostMediaVerifier) VerifyMedia(ctx context.Context, key string) error {
	if v == nil || v.baseURL == "" {
		return fmt.Errorf("media-service URL no configurada")
	}
	endpoint := v.baseURL + "/media/verify?key=" + url.QueryEscape(key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("media-service respondió HTTP %d", resp.StatusCode)
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Exists bool `json:"exists"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.Success || !result.Data.Exists {
		return fmt.Errorf("el objeto no se verificó")
	}
	return nil
}

func (s *PostService) SetMediaVerifier(verifier PostMediaVerifier) {
	s.mediaVerifier = verifier
}
