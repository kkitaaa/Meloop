package services

import (
	"context"
	"errors"
	"strings"

	"github.com/meloop/post-service/repositories"
)

type PostRepository interface {
	CreatePost(context.Context, string, string, *string, *string) (*repositories.Post, error)
	UpdatePost(context.Context, string, string, string) error
	DeletePost(context.Context, string, string) error
	GetPostByIDExcluding(context.Context, string, string, []string) (*repositories.Post, error)
	GetPostsByAuthorExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error)
	SearchPostsExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error)
	AddLike(context.Context, string, string) error
	GetPostAuthorID(context.Context, string) (string, error)
	SavePost(context.Context, string, string) error
	UnsavePost(context.Context, string, string) error
	GetSavedPosts(context.Context, string, []string, int, int) ([]repositories.Post, error)
	RemoveLike(context.Context, string, string) error
}

type PostService struct {
	repo           PostRepository
	blockedUsers   BlockedUsersProvider
	musicValidator MusicValidator
}

func NewPostService(repo PostRepository, blockedUsers ...BlockedUsersProvider) *PostService {
	service := &PostService{repo: repo}
	if len(blockedUsers) > 0 {
		service.blockedUsers = blockedUsers[0]
	}
	return service
}

func (s *PostService) SetMusicValidator(validator MusicValidator) { s.musicValidator = validator }

func (s *PostService) ValidateMusicTracks(ctx context.Context, ids []string) error {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return ErrMusicNotFound
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if s.musicValidator == nil {
			return ErrMusicUnavailable
		}
		if err := s.musicValidator.ValidateTrack(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// CreatePost valida y envía la nueva publicación al repositorio
func (s *PostService) CreatePost(ctx context.Context, authorID, content, musicID string, mediaURLs []string, musicReferences ...[]string) (*repositories.Post, error) {
	if content == "" {
		return nil, errors.New("el contenido de la publicación no puede estar vacío")
	}
	ids := []string{}
	if musicID != "" {
		ids = append(ids, musicID)
	}
	if len(musicReferences) > 0 {
		ids = append(ids, musicReferences[0]...)
	}
	if err := s.ValidateMusicTracks(ctx, ids); err != nil {
		return nil, err
	}
	return s.CreatePostWithValidatedMusic(ctx, authorID, content, musicID, mediaURLs, musicReferences...)
}

func (s *PostService) CreatePostWithValidatedMusic(ctx context.Context, authorID, content, musicID string, mediaURLs []string, musicReferences ...[]string) (*repositories.Post, error) {
	if content == "" {
		return nil, errors.New("el contenido de la publicación no puede estar vacío")
	}

	var url *string
	if len(mediaURLs) > 0 && mediaURLs[0] != "" {
		url = &mediaURLs[0]
	}
	var musicReferenceID *string
	if musicID != "" {
		musicReferenceID = &musicID
	} else if len(musicReferences) > 0 {
		for _, id := range musicReferences[0] {
			if id = strings.TrimSpace(id); id != "" {
				musicReferenceID = &id
				break
			}
		}
	}

	return s.repo.CreatePost(ctx, authorID, content, musicReferenceID, url)
}

// EditPost valida los datos antes de enviarlos a la base de datos (RF-17)
func (s *PostService) EditPost(ctx context.Context, postID string, authorID string, newContent string) error {
	if newContent == "" {
		return errors.New("el contenido de la publicación no puede estar vacío")
	}

	return s.repo.UpdatePost(ctx, postID, authorID, newContent)
}

// DeletePost procesa la solicitud de eliminación (RF-18)
func (s *PostService) DeletePost(ctx context.Context, postID string, authorID string) error {
	return s.repo.DeletePost(ctx, postID, authorID)
}

func (s *PostService) GetPost(ctx context.Context, postID string, requesterID string) (*repositories.Post, error) {
	blocked, err := s.blockedWith(ctx, requesterID)
	if err != nil {
		return nil, err
	}
	return s.repo.GetPostByIDExcluding(ctx, postID, requesterID, blocked)
}

func (s *PostService) GetAuthorPosts(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	if limit <= 0 || limit > 50 {
		limit = 10 // Máximo por defecto seguro
	}
	if offset < 0 {
		offset = 0
	}
	blocked, err := s.blockedWith(ctx, requesterID)
	if err != nil {
		return nil, err
	}
	return s.repo.GetPostsByAuthorExcluding(ctx, authorID, requesterID, limit, offset, blocked)
}

func (s *PostService) SearchPosts(ctx context.Context, query string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}
	blocked, err := s.blockedWith(ctx, requesterID)
	if err != nil {
		return nil, err
	}
	return s.repo.SearchPostsExcluding(ctx, query, requesterID, limit, offset, blocked)
}

// RF-20: Agregar Me gusta
func (s *PostService) AddLike(ctx context.Context, postID string, userID string) error {
	if err := s.EnsureCanInteract(ctx, userID, postID); err != nil {
		return err
	}
	return s.repo.AddLike(ctx, postID, userID)
}

var ErrBlocked = errors.New("BLOCKED")

func (s *PostService) EnsureCanInteract(ctx context.Context, userID, postID string) error {
	authorID, err := s.repo.GetPostAuthorID(ctx, postID)
	if err != nil {
		return err
	}
	return s.EnsureCanInteractWithUser(ctx, userID, authorID)
}

func (s *PostService) EnsureCanInteractWithUser(ctx context.Context, userID, targetUserID string) error {
	blocked, err := s.blockedWithFresh(ctx, userID)
	if err != nil {
		return err
	}
	for _, blockedID := range blocked {
		if blockedID == targetUserID {
			return ErrBlocked
		}
	}
	return nil
}

func (s *PostService) SavePost(ctx context.Context, userID, postID string) error {
	if err := s.EnsureCanInteract(ctx, userID, postID); err != nil {
		return err
	}
	return s.repo.SavePost(ctx, userID, postID)
}

func (s *PostService) UnsavePost(ctx context.Context, userID, postID string) error {
	if _, err := s.repo.GetPostAuthorID(ctx, postID); err != nil {
		return err
	}
	return s.repo.UnsavePost(ctx, userID, postID)
}

func (s *PostService) GetSavedPosts(ctx context.Context, userID string, limit, offset int) ([]repositories.Post, bool, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	blocked, err := s.blockedWith(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	posts, err := s.repo.GetSavedPosts(ctx, userID, blocked, limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(posts) > limit
	if hasMore {
		posts = posts[:limit]
	}
	return posts, hasMore, nil
}

func (s *PostService) SharePost(ctx context.Context, userID, postID string) error {
	return s.EnsureCanInteract(ctx, userID, postID)
}

func (s *PostService) blockedWith(ctx context.Context, userID string) ([]string, error) {
	if s.blockedUsers == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	return s.blockedUsers.BlockedWith(ctx, userID)
}

func (s *PostService) blockedWithFresh(ctx context.Context, userID string) ([]string, error) {
	if s.blockedUsers == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	if provider, ok := s.blockedUsers.(FreshBlockedUsersProvider); ok {
		return provider.BlockedWithFresh(ctx, userID)
	}
	return s.blockedUsers.BlockedWith(ctx, userID)
}

// RF-20: Quitar Me gusta
func (s *PostService) RemoveLike(ctx context.Context, postID string, userID string) error {
	return s.repo.RemoveLike(ctx, postID, userID)
}
