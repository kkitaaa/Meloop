package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/minio/minio-go/v7"
)

var (
	ErrInvalidMusic       = errors.New("referencia musical inválida")
	ErrInvalidPostContent = errors.New("el contenido de la publicación no puede estar vacío")
)

var ErrInvalidSearchCategory = errors.New("categoría de búsqueda inválida; valores permitidos: all, music, media, text")

// spotifyIDRegex valida que el ID sea alfanumérico y de exactamente 22 caracteres
var spotifyIDRegex = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)

// MediaCleaner permite revertir archivos subidos cuando falla la persistencia de la publicación (PST-01)
type MediaCleaner interface {
	DeleteByURLs(ctx context.Context, urls []string) error
}

// MinIOMediaCleaner implementa MediaCleaner eliminando objetos en MinIO a partir de sus URLs públicas
type MinIOMediaCleaner struct {
	client *minio.Client
}

func NewMinIOMediaCleaner(client *minio.Client) *MinIOMediaCleaner {
	if client == nil {
		return nil
	}
	return &MinIOMediaCleaner{client: client}
}

func (m *MinIOMediaCleaner) DeleteByURLs(ctx context.Context, urls []string) error {
	if m == nil || m.client == nil {
		return nil
	}
	for _, rawURL := range urls {
		parsed, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil {
			continue
		}
		trimmedPath := strings.TrimPrefix(parsed.Path, "/")
		prefix := bucketName + "/"
		if !strings.HasPrefix(trimmedPath, prefix) {
			continue
		}
		objectName := strings.TrimPrefix(trimmedPath, prefix)
		if objectName == "" {
			continue
		}
		if err := m.client.RemoveObject(ctx, bucketName, objectName, minio.RemoveObjectOptions{}); err != nil {
			return err
		}
	}
	return nil
}

// PostRepository abstrae la persistencia de publicaciones
type PostRepository interface {
	CreatePost(ctx context.Context, authorID string, content string, urlMultimedia *string) (*repositories.Post, error)
	UpdatePost(ctx context.Context, postID string, authorID string, newContent string) error
	DeletePost(ctx context.Context, postID string, authorID string) error
	GetPostByID(ctx context.Context, postID string, requesterID string) (*repositories.Post, error)
	GetPostsByAuthor(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]repositories.Post, error)
	SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]repositories.Post, error)
	SearchPostsWithFilters(ctx context.Context, filters repositories.PostSearchFilters) ([]repositories.Post, error)
	CreatePostWithMusic(ctx context.Context, authorID, content string, urlMultimedia, musicID *string) (*repositories.Post, error)
	AddLike(ctx context.Context, postID string, userID string) error
	RemoveLike(ctx context.Context, postID string, userID string) error
}

// ValidateMusicReferences encapsula la lógica de negocio para validar los metadatos musicales
func ValidateMusicReferences(refs []models.MusicReference) error {
	for _, ref := range refs {
		if ref.ReferenceType != models.TrackReference &&
			ref.ReferenceType != models.ArtistReference &&
			ref.ReferenceType != models.AlbumReference {
			return fmt.Errorf("%w: tipo de referencia inválido: %s", ErrInvalidMusic, ref.ReferenceType)
		}

		if ref.Provider != "spotify" && ref.Provider != "youtube" {
			return fmt.Errorf("%w: proveedor no soportado: %s", ErrInvalidMusic, ref.Provider)
		}

		if strings.TrimSpace(ref.ReferenceID) == "" {
			return fmt.Errorf("%w: el reference_id no puede estar vacío", ErrInvalidMusic)
		}

		if ref.Provider == "spotify" {
			if !spotifyIDRegex.MatchString(ref.ReferenceID) {
				return fmt.Errorf("%w: formato de spotify_id inválido: %s", ErrInvalidMusic, ref.ReferenceID)
			}
		}
	}
	return nil
}

type PostService struct {
	repo         PostRepository
	mediaCleaner MediaCleaner
}

func NewPostService(repo PostRepository) *PostService {
	return &PostService{repo: repo}
}

// SetMediaCleaner configura el limpiador de archivos adjuntos para rollback en fallos de creación (PST-01)
func (s *PostService) SetMediaCleaner(cleaner MediaCleaner) {
	s.mediaCleaner = cleaner
}

// SetNowFunc configura un reloj controlado para pruebas de ventana de edición (PST-09)
func (s *PostService) SetNowFunc(fn func() time.Time) {
	if repo, ok := s.repo.(*repositories.SQLPostRepository); ok && repo != nil {
		repo.SetNowFunc(fn)
	}
}

func (s *PostService) cleanupMedia(ctx context.Context, mediaURLs []string) {
	if s.mediaCleaner == nil || len(mediaURLs) == 0 {
		return
	}
	var nonEmpty []string
	for _, u := range mediaURLs {
		if strings.TrimSpace(u) != "" {
			nonEmpty = append(nonEmpty, strings.TrimSpace(u))
		}
	}
	if len(nonEmpty) > 0 {
		_ = s.mediaCleaner.DeleteByURLs(ctx, nonEmpty)
	}
}

// CreatePost valida y envía la nueva publicación al repositorio
func (s *PostService) CreatePost(ctx context.Context, authorID string, content string, mediaURLs []string) (*repositories.Post, error) {
	return s.CreatePostWithOptions(ctx, authorID, content, mediaURLs, "", nil)
}

// CreatePostWithOptions valida contenido, adjuntos y referencias musicales, eliminando adjuntos si falla la inserción (PST-01)
func (s *PostService) CreatePostWithOptions(
	ctx context.Context,
	authorID string,
	content string,
	mediaURLs []string,
	musicID string,
	musicRefs []models.MusicReference,
) (*repositories.Post, error) {
	if strings.TrimSpace(content) == "" {
		s.cleanupMedia(ctx, mediaURLs)
		return nil, ErrInvalidPostContent
	}

	if len(musicRefs) > 0 {
		if err := ValidateMusicReferences(musicRefs); err != nil {
			s.cleanupMedia(ctx, mediaURLs)
			return nil, err
		}
		if strings.TrimSpace(musicID) == "" {
			musicID = strings.TrimSpace(musicRefs[0].ReferenceID)
		}
	}

	var urlPtr *string
	if len(mediaURLs) > 0 && strings.TrimSpace(mediaURLs[0]) != "" {
		firstURL := strings.TrimSpace(mediaURLs[0])
		urlPtr = &firstURL
	}

	var musicIDPtr *string
	if strings.TrimSpace(musicID) != "" {
		trimmedMusicID := strings.TrimSpace(musicID)
		musicIDPtr = &trimmedMusicID
	}

	post, err := s.repo.CreatePostWithMusic(ctx, authorID, content, urlPtr, musicIDPtr)
	if err != nil {
		s.cleanupMedia(ctx, mediaURLs)
		if errors.Is(err, repositories.ErrInvalidMusicReference) {
			return nil, fmt.Errorf("%w: %v", ErrInvalidMusic, err)
		}
		return nil, err
	}

	return post, nil
}

// EditPost valida los datos antes de enviarlos a la base de datos (PST-09 / RF-17)
func (s *PostService) EditPost(ctx context.Context, postID string, authorID string, newContent string) error {
	if strings.TrimSpace(newContent) == "" {
		return ErrInvalidPostContent
	}

	return s.repo.UpdatePost(ctx, postID, authorID, newContent)
}

// DeletePost procesa la solicitud de eliminación (RF-18)
func (s *PostService) DeletePost(ctx context.Context, postID string, authorID string) error {
	return s.repo.DeletePost(ctx, postID, authorID)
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

	return s.repo.SearchPostsWithFilters(ctx, filters)
}

// RF-20: Agregar Me gusta
func (s *PostService) AddLike(ctx context.Context, postID string, userID string) error {
	return s.repo.AddLike(ctx, postID, userID)
}

// RF-20: Quitar Me gusta
func (s *PostService) RemoveLike(ctx context.Context, postID string, userID string) error {
	return s.repo.RemoveLike(ctx, postID, userID)
}
