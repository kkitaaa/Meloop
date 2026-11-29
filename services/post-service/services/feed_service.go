package services

import (
	"errors"
	"strings"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

var ErrInvalidFeedMode = errors.New("modo de ordenamiento del feed no válido")

type FeedModeRepository interface {
	GetMainFeedWithMode(userID, mode string, limit, offset int) ([]models.FeedPost, error)
}

type FeedService struct {
	repo repositories.FeedRepository
}

func NewFeedService(repo repositories.FeedRepository) *FeedService {
	return &FeedService{repo: repo}
}

// GetFeed calcula el paginado en modo cronológico por defecto
func (s *FeedService) GetFeed(userID string, page, limit int) ([]models.FeedPost, error) {
	return s.GetFeedWithMode(userID, "recent", page, limit)
}

// GetFeedWithMode valida el modo (recent / popular), calcula el paginado y solicita los datos al repositorio (P-07 / P-08)
func (s *FeedService) GetFeedWithMode(userID, mode string, page, limit int) ([]models.FeedPost, error) {
	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	if normalizedMode == "" {
		normalizedMode = "recent"
	}
	if normalizedMode != "recent" && normalizedMode != "popular" {
		return nil, ErrInvalidFeedMode
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}

	offset := (page - 1) * limit
	if modeRepo, ok := s.repo.(FeedModeRepository); ok {
		return modeRepo.GetMainFeedWithMode(userID, normalizedMode, limit, offset)
	}
	return s.repo.GetMainFeed(userID, limit, offset)
}
