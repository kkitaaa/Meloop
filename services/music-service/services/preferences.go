package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
)

var (
	ErrInvalid  = errors.New("invalid preference")
	ErrNotFound = errors.New("spotify item not found")
	ErrLimit    = errors.New("preference limit reached")
)

type preferenceStore interface {
	Add(context.Context, string, string, string, int) (models.Preference, error)
	List(context.Context, string, string) ([]models.Preference, error)
	Count(context.Context, string, string) (int, error)
	Delete(context.Context, string, int64) (bool, error)
}
type SpotifyValidator interface {
	Exists(context.Context, string, string) (bool, error)
}
type EventPublisher interface {
	PublishPreferencesChanged(context.Context, string) error
}
type PreferenceService struct {
	store     preferenceStore
	spotify   SpotifyValidator
	publisher EventPublisher
	limit     int
}

func NewPreferenceService(store *repositories.PreferenceRepository, spotify SpotifyValidator, publisher EventPublisher, limit int) *PreferenceService {
	if limit < 1 {
		limit = 30
	}
	return &PreferenceService{store: store, spotify: spotify, publisher: publisher, limit: limit}
}

func (s *PreferenceService) Add(ctx context.Context, userID string, request models.AddPreferenceRequest) (models.Preference, error) {
	kind := strings.ToLower(strings.TrimSpace(request.Type))
	id := strings.TrimSpace(request.SpotifyID)
	if id == "" {
		return models.Preference{}, ErrInvalid
	}
	spotifyKind := kind
	switch kind {
	case "artist", "artista":
		kind = "artista"
		spotifyKind = "artist"
	case "song", "track", "cancion":
		kind = "cancion"
		spotifyKind = "cancion"
	case "genre", "genero":
		kind = "genero"
	default:
		return models.Preference{}, ErrInvalid
	}
	if kind != "genero" {
		if s.spotify == nil {
			return models.Preference{}, errors.New("Spotify validation is not configured")
		}
		exists, err := s.spotify.Exists(ctx, spotifyKind, id)
		if err != nil {
			return models.Preference{}, err
		}
		if !exists {
			return models.Preference{}, ErrNotFound
		}
	} else {
		id = strings.ToLower(strings.Join(strings.Fields(id), " "))
	}
	p, err := s.store.Add(ctx, userID, kind, id, s.limit)
	if errors.Is(err, repositories.ErrLimit) {
		return models.Preference{}, ErrLimit
	}
	if err != nil {
		return p, err
	}
	if s.publisher != nil {
		if err := s.publisher.PublishPreferencesChanged(ctx, userID); err != nil {
			return p, fmt.Errorf("publish preference change event: %w", err)
		}
	}
	return p, nil
}

func (s *PreferenceService) List(ctx context.Context, userID, kind string) ([]models.Preference, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "":
	case "song", "track":
		kind = "cancion"
	case "artist", "artista":
		kind = "artista"
	case "genre", "genero":
		kind = "genero"
	case "cancion":
	default:
		return nil, ErrInvalid
	}
	return s.store.List(ctx, userID, kind)
}

func (s *PreferenceService) Delete(ctx context.Context, userID string, id int64) (bool, error) {
	deleted, err := s.store.Delete(ctx, userID, id)
	if err != nil || !deleted {
		return deleted, err
	}
	if s.publisher != nil {
		if err := s.publisher.PublishPreferencesChanged(ctx, userID); err != nil {
			return true, fmt.Errorf("publish preference change event: %w", err)
		}
	}
	return true, nil
}
