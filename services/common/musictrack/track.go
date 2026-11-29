package musictrack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidID   = errors.New("invalid Spotify track ID")
	ErrNotFound    = errors.New("Spotify track not found")
	ErrUnavailable = errors.New("music service unavailable")
	idPattern      = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
)

type Track struct {
	SpotifyID string
	Title     string
	Artist    string
}

type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 40 * time.Second}}
}

func (c *Client) Fetch(ctx context.Context, id string) (Track, error) {
	if !idPattern.MatchString(id) {
		return Track{}, ErrInvalidID
	}
	endpoint, err := url.JoinPath(c.baseURL, "/v1/music/tracks/", id)
	if err != nil {
		return Track{}, fmt.Errorf("%w: invalid service URL", ErrUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Track{}, fmt.Errorf("%w: invalid request", ErrUnavailable)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return Track{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return Track{}, ErrNotFound
	}
	if response.StatusCode != http.StatusOK {
		return Track{}, fmt.Errorf("%w: HTTP %d", ErrUnavailable, response.StatusCode)
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			SpotifyID string   `json:"spotify_id"`
			Name      string   `json:"name"`
			Artists   []string `json:"artists"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return Track{}, fmt.Errorf("%w: invalid response", ErrUnavailable)
	}
	if !result.Success || !idPattern.MatchString(result.Data.SpotifyID) || len(result.Data.Artists) == 0 {
		return Track{}, fmt.Errorf("%w: incomplete track", ErrUnavailable)
	}
	track := Track{SpotifyID: id, Title: strings.TrimSpace(result.Data.Name), Artist: strings.TrimSpace(result.Data.Artists[0])}
	if track.Title == "" || track.Artist == "" || utf8.RuneCountInString(track.Title) > 150 || utf8.RuneCountInString(track.Artist) > 150 {
		return Track{}, fmt.Errorf("%w: invalid track metadata", ErrUnavailable)
	}
	return track, nil
}

type ExecFunc func(context.Context, string, ...any) error

func EnsureTrack(ctx context.Context, exec ExecFunc, track Track) error {
	if !idPattern.MatchString(track.SpotifyID) || track.Title == "" || track.Artist == "" {
		return errors.New("invalid track for persistence")
	}
	if err := exec(ctx, `
		INSERT INTO CANCION (id_cancion, spotify_id, titulo, artista_nombre)
		VALUES ($1, $1, $2, $3)
		ON CONFLICT (spotify_id) DO NOTHING
	`, track.SpotifyID, track.Title, track.Artist); err != nil {
		return fmt.Errorf("insert song: %w", err)
	}
	if err := exec(ctx, `
		UPDATE CANCION
		SET titulo = CASE WHEN NULLIF(TRIM(titulo), '') IS NULL THEN $2 ELSE titulo END,
		    artista_nombre = CASE WHEN NULLIF(TRIM(artista_nombre), '') IS NULL THEN $3 ELSE artista_nombre END
		WHERE spotify_id = $1
		  AND (NULLIF(TRIM(titulo), '') IS NULL OR NULLIF(TRIM(artista_nombre), '') IS NULL)
	`, track.SpotifyID, track.Title, track.Artist); err != nil {
		return fmt.Errorf("complete song metadata: %w", err)
	}
	return nil
}
