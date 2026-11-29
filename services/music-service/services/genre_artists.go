package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

var (
	ErrGenreNotFound = errors.New("genre not found")
	ErrInvalidCursor = errors.New("invalid genre artists cursor")
)

const (
	genreArtistsFresh     = 24 * time.Hour
	genreArtistsRetention = 8 * 24 * time.Hour
	spotifySearchEnd      = 1010
)

type GenreArtist struct {
	SpotifyID string `json:"spotify_id"`
	Name      string `json:"name"`
}

type GenreArtistsPage struct {
	Artists    []GenreArtist `json:"artists"`
	HasMore    bool          `json:"has_more"`
	NextCursor *string       `json:"next_cursor"`
	Stale      bool          `json:"stale"`
	UpdatedAt  time.Time     `json:"updated_at"`
}

type genreCursor struct {
	Genre  string `json:"g"`
	Market string `json:"m"`
	Offset int    `json:"o"`
	Limit  int    `json:"l"`
}

func (s *SpotifyCatalog) GenreArtists(ctx context.Context, genre string, limit int, cursor string) (GenreArtistsPage, error) {
	found := false
	for _, item := range availableGenres {
		if item.ID == genre {
			found = true
			break
		}
	}
	if !found {
		return GenreArtistsPage{}, ErrGenreNotFound
	}
	if limit < 1 || limit > 50 {
		return GenreArtistsPage{}, ErrInvalidCursor
	}
	market := s.clientMarket()
	offset := 0
	if cursor != "" {
		if len(cursor) > 512 {
			return GenreArtistsPage{}, ErrInvalidCursor
		}
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		var decoded genreCursor
		if err != nil || json.Unmarshal(raw, &decoded) != nil ||
			decoded.Genre != genre || decoded.Market != market ||
			decoded.Limit != limit || decoded.Offset <= 0 || decoded.Offset >= spotifySearchEnd {
			return GenreArtistsPage{}, ErrInvalidCursor
		}
		offset = decoded.Offset
	}
	key := fmt.Sprintf("music:genre:%s:artists:%s:%d:%d", genre, market, offset, limit)
	var cached *GenreArtistsPage
	if s.cache != nil {
		value, ok, err := s.cache.Get(ctx, key)
		if err != nil {
			searchLogger.Warn("genre_artists_cache_read_failed", "error", err)
		} else if ok {
			data, marshalErr := json.Marshal(value)
			var page GenreArtistsPage
			if marshalErr == nil && json.Unmarshal(data, &page) == nil &&
				page.Artists != nil && !page.UpdatedAt.IsZero() &&
				!page.UpdatedAt.After(time.Now()) && time.Since(page.UpdatedAt) < genreArtistsRetention &&
				page.HasMore == (page.NextCursor != nil) {
				cached = &page
				if time.Since(page.UpdatedAt) < genreArtistsFresh {
					page.Stale = false
					return page, nil
				}
			} else {
				searchLogger.Warn("genre_artists_cache_invalid", "genre", genre)
			}
		}
	}

	result, err := s.searchSpotify(ctx, fmt.Sprintf("genre:%q", genre), "artist", offset, min(limit, spotifySearchEnd-offset))
	if err != nil {
		if cached != nil && spotifyUnavailable(err) {
			cached.Stale = true
			return *cached, nil
		}
		return GenreArtistsPage{}, err
	}
	items, ok := result["results"].([]musicSearchItem)
	total, totalOK := result["total"].(int)
	if !ok || !totalOK {
		return GenreArtistsPage{}, errors.New("invalid normalized Spotify artist page")
	}
	page := GenreArtistsPage{Artists: make([]GenreArtist, 0, len(items)), UpdatedAt: time.Now().UTC()}
	for _, item := range items {
		page.Artists = append(page.Artists, GenreArtist{SpotifyID: item.SpotifyID, Name: item.Name})
	}
	next := offset + len(items)
	page.HasMore = len(items) == limit && next < total && next < spotifySearchEnd
	if page.HasMore {
		data, err := json.Marshal(genreCursor{Genre: genre, Market: market, Offset: next, Limit: limit})
		if err != nil {
			return GenreArtistsPage{}, fmt.Errorf("encode cursor: %w", err)
		}
		value := base64.RawURLEncoding.EncodeToString(data)
		page.NextCursor = &value
	}
	if s.cache != nil {
		data, err := json.Marshal(page)
		var value map[string]any
		if err == nil {
			err = json.Unmarshal(data, &value)
		}
		if err == nil {
			err = s.cache.Set(ctx, key, value, genreArtistsRetention)
		}
		if err != nil {
			searchLogger.Warn("genre_artists_cache_write_failed", "error", err)
		}
	}
	return page, nil
}

func spotifyUnavailable(err error) bool {
	var apiErr *SpotifyAPIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= http.StatusInternalServerError && apiErr.StatusCode <= 599
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
