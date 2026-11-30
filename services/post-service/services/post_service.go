package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/minio/minio-go/v7"
)

var ErrInvalidSearchCategory = errors.New("categorÃ­a de bÃºsqueda invÃ¡lida; valores permitidos: all, music, media, text")

// spotifyIDRegex valida que el ID sea alfanumÃ©rico y de exactamente 22 caracteres
var spotifyIDRegex = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)

// PostRepository abstrae la persistencia de publicaciones
type PostRepository interface {
	CreatePost(ctx context.Context, authorID string, content string, urlMultimedia *string) (*repositories.Post, error)
	UpdatePost(ctx context.Context, postID string, authorID string, newContent string) error
	GetPostByID(ctx context.Context, postID string, requesterID string) (*repositories.Post, error)
	GetPostsByAuthor(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]repositories.Post, error)
	SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]repositories.Post, error)
	AddLike(ctx context.Context, postID string, userID string) error
	RemoveLike(ctx context.Context, postID string, userID string) error
}

// ValidateMusicReferences encapsula la lÃ³gica de negocio para validar los metadatos musicales
func ValidateMusicReferences(refs []models.MusicReference) error {
	for _, ref := range refs {
		if ref.ReferenceType != models.TrackReference &&
			ref.ReferenceType != models.ArtistReference &&
			ref.ReferenceType != models.AlbumReference {
			return fmt.Errorf("tipo de referencia invÃ¡lido: %s", ref.ReferenceType)
		}

		if ref.Provider != "spotify" && ref.Provider != "youtube" {
			return fmt.Errorf("proveedor no soportado: %s", ref.Provider)
		}

		if ref.ReferenceID == "" {
			return errors.New("el reference_id no puede estar vacÃ­o")
		}

		if ref.Provider == "spotify" {
			if !spotifyIDRegex.MatchString(ref.ReferenceID) {
				return fmt.Errorf("formato de spotify_id invÃ¡lido: %s", ref.ReferenceID)
			}
		}
	}
	return nil
}

type PostService struct {
	repo        PostRepository
	minioClient *minio.Client
}

type postDeleteRepository interface {
	DeletePost(context.Context, string, string) (string, error)
}
type filteredPostSearchRepository interface {
	SearchPostsWithFilters(context.Context, repositories.PostSearchFilters) ([]repositories.Post, error)
}

func NewPostService(repo PostRepository, clients ...*minio.Client) *PostService {
	s := &PostService{repo: repo}
	if len(clients) > 0 {
		s.minioClient = clients[0]
	}
	return s
}

// CreatePost valida y envÃ­a la nueva publicaciÃ³n al repositorio
func (s *PostService) CreatePost(ctx context.Context, authorID string, content string, mediaURLs []string) (*repositories.Post, error) {
	if content == "" {
		return nil, errors.New("el contenido de la publicaciÃ³n no puede estar vacÃ­o")
	}

	var url *string
	if len(mediaURLs) > 0 && mediaURLs[0] != "" {
		url = &mediaURLs[0]
	}

	return s.repo.CreatePost(ctx, authorID, content, url)
}

// EditPost valida los datos antes de enviarlos a la base de datos (RF-17)
func (s *PostService) EditPost(ctx context.Context, postID string, authorID string, newContent string) error {
	if newContent == "" {
		return errors.New("el contenido de la publicaciÃ³n no puede estar vacÃ­o")
	}

	return s.repo.UpdatePost(ctx, postID, authorID, newContent)
}

// DeletePost elimina la publicaciÃ³n en BD y limpia su archivo multimedia en MinIO si existe (RF-18)
func (s *PostService) DeletePost(ctx context.Context, postID string, authorID string) error {
	deleter, ok := s.repo.(postDeleteRepository)
	if !ok {
		return errors.New("el repositorio no admite eliminar publicaciones")
	}
	mediaURL, err := deleter.DeletePost(ctx, postID, authorID)
	if err != nil {
		return err
	}

	if mediaURL != "" && s.minioClient != nil {
		if delErr := DeleteMedia(ctx, s.minioClient, mediaURL); delErr != nil {
			log.Printf("[Alerta] Post %s eliminado de BD, pero fallÃ³ la limpieza en MinIO (%s): %v", postID, mediaURL, delErr)
		}
	}

	return nil
}

func (s *PostService) GetPost(ctx context.Context, postID string, requesterID string) (*repositories.Post, error) {
	return s.repo.GetPostByID(ctx, postID, requesterID)
}

func (s *PostService) GetAuthorPosts(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.GetPostsByAuthor(ctx, authorID, requesterID, limit, offset)
}

func (s *PostService) SearchPosts(ctx context.Context, query string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	return s.SearchPostsWithFilters(ctx, repositories.PostSearchFilters{
		Query:       query,
		RequesterID: requesterID,
		Limit:       limit,
		Offset:      offset,
	})
}

func (s *PostService) SearchPostsWithFilters(ctx context.Context, filters repositories.PostSearchFilters) ([]repositories.Post, error) {
	if filters.Limit <= 0 || filters.Limit > 50 {
		filters.Limit = 10
	}
	if filters.Offset < 0 {
		filters.Offset = 0
	}

	normalizedCategory := strings.ToLower(strings.TrimSpace(filters.Category))
	switch normalizedCategory {
	case "", "all", "music", "musica", "media", "multimedia", "image", "video", "text", "texto":
		filters.Category = normalizedCategory
	default:
		return nil, ErrInvalidSearchCategory
	}

	if filtered, ok := s.repo.(filteredPostSearchRepository); ok {
		return filtered.SearchPostsWithFilters(ctx, filters)
	}
	return s.repo.SearchPosts(ctx, filters.Query, filters.RequesterID, filters.Limit, filters.Offset)
}

// RF-20: Agregar Me gusta
func (s *PostService) AddLike(ctx context.Context, postID string, userID string) error {
	return s.repo.AddLike(ctx, postID, userID)
}

// RF-20: Quitar Me gusta
func (s *PostService) RemoveLike(ctx context.Context, postID string, userID string) error {
	return s.repo.RemoveLike(ctx, postID, userID)
}
