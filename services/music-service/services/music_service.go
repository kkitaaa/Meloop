package services

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
)

const (
	DefaultMusicSearchLimit = 10
	MaxMusicSearchLimit     = 50
)

var (
	ErrInvalidSpotifyID = errors.New("formato de spotify_id inválido (debe tener 22 caracteres alfanuméricos)")
	ErrInvalidSongInput = errors.New("título y artista son obligatorios")
	spotifyIDPattern    = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)
)

type MusicService struct {
	repo repositories.MusicRepository
}

func NewMusicService(repo repositories.MusicRepository) *MusicService {
	return &MusicService{repo: repo}
}

func (s *MusicService) SearchSongs(ctx context.Context, filters models.SongSearchFilters) (*models.SongSearchPage, error) {
	if filters.Limit <= 0 {
		filters.Limit = DefaultMusicSearchLimit
	}
	if filters.Limit > MaxMusicSearchLimit {
		filters.Limit = MaxMusicSearchLimit
	}
	if filters.Offset < 0 {
		filters.Offset = 0
	}
	return s.repo.SearchSongs(ctx, filters)
}

func (s *MusicService) GetSongDetail(ctx context.Context, songID string, requesterID string, postsLimit int) (*models.SongDetail, error) {
	trimmed := strings.TrimSpace(songID)
	if trimmed == "" {
		return nil, repositories.ErrSongNotFound
	}
	if postsLimit <= 0 || postsLimit > MaxMusicSearchLimit {
		postsLimit = DefaultMusicSearchLimit
	}
	return s.repo.GetSongDetail(ctx, trimmed, requesterID, postsLimit)
}

func (s *MusicService) RegisterSong(ctx context.Context, req models.CreateSongRequest) (*models.Song, error) {
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.ArtistName) == "" {
		return nil, ErrInvalidSongInput
	}
	if sid := strings.TrimSpace(req.SpotifyID); sid != "" && !spotifyIDPattern.MatchString(sid) {
		return nil, ErrInvalidSpotifyID
	}
	return s.repo.UpsertSong(ctx, req)
}
