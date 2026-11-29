package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrMusicNotFound    = errors.New("MUSIC_NOT_FOUND")
	ErrMusicUnavailable = errors.New("MUSIC_UNAVAILABLE")
)

type MusicValidator interface {
	ValidateTrack(context.Context, string) error
}

type HTTPMusicValidator struct {
	baseURL string
	client  *http.Client
}

func NewHTTPMusicValidator(baseURL string) *HTTPMusicValidator {
	return &HTTPMusicValidator{baseURL: strings.TrimRight(baseURL, "/"), client: &http.Client{Timeout: 3 * time.Second}}
}

func (v *HTTPMusicValidator) ValidateTrack(ctx context.Context, id string) error {
	endpoint := v.baseURL + "/internal/v1/music/validate?type=track&id=" + url.QueryEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ErrMusicUnavailable
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return ErrMusicUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return ErrMusicNotFound
	default:
		return ErrMusicUnavailable
	}
}
