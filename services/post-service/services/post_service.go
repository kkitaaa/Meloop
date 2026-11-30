package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/minio/minio-go/v7"
)

var (
	ErrInvalidPostInput     = errors.New("datos de publicación inválidos")
	ErrInternalPostCreation = errors.New("no se pudo guardar la publicación")
	ErrPostMediaNotOwned    = errors.New("el adjunto no pertenece al autor")
	ErrPostMediaInvalid     = errors.New("el adjunto no se pudo validar")
)

const (
	compensationMaxAttempts = 3
	compensationAttemptTTL  = 5 * time.Second
	compensationRetryDelay  = 150 * time.Millisecond
)

var ErrInvalidSearchCategory = errors.New("categoría de búsqueda inválida; valores permitidos: all, music, media, text")

// spotifyIDRegex valida que el ID sea alfanumérico y de exactamente 22 caracteres
var spotifyIDRegex = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)

// ValidateMusicReferences encapsula la lógica de negocio para validar los metadatos musicales (RN-04, MU-07)
func ValidateMusicReferences(refs []models.MusicReference) error {
	for _, ref := range refs {
		if ref.ReferenceType != models.TrackReference &&
			ref.ReferenceType != models.ArtistReference &&
			ref.ReferenceType != models.AlbumReference {
			return fmt.Errorf("tipo de referencia inválido: %s", ref.ReferenceType)
		}

		if ref.Provider != "spotify" && ref.Provider != "youtube" {
			return fmt.Errorf("proveedor no soportado: %s", ref.Provider)
		}

		if strings.TrimSpace(ref.ReferenceID) == "" {
			return errors.New("el reference_id no puede estar vacío")
		}

		if ref.Provider == "spotify" {
			if !spotifyIDRegex.MatchString(ref.ReferenceID) {
				return fmt.Errorf("formato de spotify_id inválido: %s", ref.ReferenceID)
			}
		}
	}
	return nil
}

type PostRepository interface {
	CreatePost(context.Context, repositories.CreatePostParams) (*repositories.Post, error)
	UpdatePost(context.Context, string, string, string) error
	DeletePost(context.Context, string, string) (string, error)
	GetPostByIDExcluding(context.Context, string, string, []string) (*repositories.Post, error)
	GetPostAuthorID(context.Context, string) (string, error)
	GetPostsByAuthorExcluding(context.Context, string, string, int, int, []string) ([]repositories.Post, error)
	SearchPostsWithFilters(context.Context, repositories.PostSearchFilters) ([]repositories.Post, error)
	SavePost(context.Context, string, string) error
	UnsavePost(context.Context, string, string) error
	ListSavedPostAuthorIDs(context.Context, string) ([]string, error)
	GetSavedPosts(context.Context, string, []string, int, int) ([]repositories.Post, error)
	CanAccessMedia(context.Context, string, string, string, []string) (bool, error)
	AddLike(context.Context, string, string) error
	RemoveLike(context.Context, string, string) error
}

type PostService struct {
	repo                PostRepository
	storage             MediaStorage
	blockedUsers        BlockedUsersProvider
	friendshipValidator FriendshipValidator
	postShareSender     PostShareSender
	mediaVerifier       PostMediaVerifier
}

func NewPostService(repo PostRepository, minioClients ...*minio.Client) *PostService {
	var storage MediaStorage
	if len(minioClients) > 0 && minioClients[0] != nil {
		storage = NewMinioMediaStorage(minioClients[0])
	}
	return &PostService{repo: repo, storage: storage}
}

func (s *PostService) SetBlockedUsersProvider(provider BlockedUsersProvider) {
	s.blockedUsers = provider
}

func (s *PostService) SetSharingDependencies(validator FriendshipValidator, sender PostShareSender) {
	s.friendshipValidator = validator
	s.postShareSender = sender
}

func NewPostServiceWithStorage(repo PostRepository, storage MediaStorage) *PostService {
	return &PostService{
		repo:    repo,
		storage: storage,
	}
}

func NewPostServiceWithSharing(
	repo PostRepository,
	blockedUsers BlockedUsersProvider,
	friendshipValidator FriendshipValidator,
	postShareSender PostShareSender,
) *PostService {
	service := NewPostService(repo)
	service.blockedUsers = blockedUsers
	service.friendshipValidator = friendshipValidator
	service.postShareSender = postShareSender
	return service
}

// ValidateClientMediaURL valida URLs enviadas en JSON: permite enlaces externos o claves propias de MinIO
func ValidateClientMediaURL(rawURL string, authorID string, minioHost string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", fmt.Errorf("%w: la URL multimedia no es válida", ErrInvalidPostInput)
	}

	cleanHost := strings.TrimSpace(minioHost)
	if cleanHost != "" && strings.EqualFold(parsed.Host, cleanHost) {
		if _, ok := ExtractOwnedMinioObjectKey(trimmed, authorID, cleanHost); !ok {
			return "", fmt.Errorf("%w: %v", ErrInvalidPostInput, ErrUnauthorizedMediaAccess)
		}
		return trimmed, nil
	}

	if cleanHost == "" && strings.Contains(parsed.Path, "/"+bucketName+"/") {
		return "", fmt.Errorf("%w: %v", ErrInvalidPostInput, ErrUnauthorizedMediaAccess)
	}

	return trimmed, nil
}

// CreatePostInput representa la entrada validada desde el controlador
type CreatePostInput struct {
	AuthorID       string
	Content        string
	MediaFile      *multipart.FileHeader
	MediaURLs      []string
	MusicReference *models.MusicReference
}

// compensateUploadedMedia elimina de MinIO el objeto recién subido usando un contexto independiente y acotado
// con reintentos, para que una cancelación del cliente HTTP no deje archivos huérfanos.
func (s *PostService) compensateUploadedMedia(ownerID, mediaURL string) {
	if mediaURL == "" || s.storage == nil {
		return
	}

	var lastErr error
	for attempt := 1; attempt <= compensationMaxAttempts; attempt++ {
		compCtx, cancel := context.WithTimeout(context.Background(), compensationAttemptTTL)
		err := s.storage.Delete(compCtx, ownerID, mediaURL)
		cancel()
		if err == nil {
			return
		}
		lastErr = err
		if attempt < compensationMaxAttempts {
			time.Sleep(time.Duration(attempt) * compensationRetryDelay)
		}
	}

	log.Printf("[CreatePost] Error en compensación MinIO tras %d intentos (%s): %v", compensationMaxAttempts, mediaURL, lastErr)
}

func (s *PostService) validatePostMediaURL(ctx context.Context, authorID, rawMediaURL, minioHost string) (*string, error) {
	mediaURL := strings.TrimSpace(rawMediaURL)
	if mediaURL == "" {
		return nil, nil
	}

	if strings.Contains(mediaURL, "://") {
		validatedURL, err := ValidateClientMediaURL(mediaURL, authorID, minioHost)
		if err != nil {
			return nil, err
		}
		parsedURL, err := url.Parse(validatedURL)
		if err != nil {
			return nil, fmt.Errorf("%w: la URL multimedia no es válida", ErrInvalidPostInput)
		}
		if minioHost != "" && strings.EqualFold(parsedURL.Host, minioHost) {
			key, ok := ExtractOwnedMinioObjectKey(validatedURL, authorID, minioHost)
			if !ok {
				return nil, fmt.Errorf("%w: %v", ErrInvalidPostInput, ErrUnauthorizedMediaAccess)
			}
			if err := s.verifyPostMedia(ctx, key); err != nil {
				return nil, err
			}
		}
		return &validatedURL, nil
	}

	parts := strings.Split(mediaURL, "/")
	if len(parts) != 3 || parts[0] != "posts" || parts[1] != authorID || parts[2] == "" ||
		strings.Contains(mediaURL, "\\") || path.Clean(mediaURL) != mediaURL {
		return nil, ErrPostMediaNotOwned
	}
	if err := s.verifyPostMedia(ctx, mediaURL); err != nil {
		return nil, err
	}
	return &mediaURL, nil
}

func (s *PostService) verifyPostMedia(ctx context.Context, objectKey string) error {
	if s.mediaVerifier == nil {
		return fmt.Errorf("%w: media-service no está disponible para verificar el adjunto", ErrPostMediaInvalid)
	}
	if err := s.mediaVerifier.VerifyMedia(ctx, objectKey); err != nil {
		return fmt.Errorf("%w: %v", ErrPostMediaInvalid, err)
	}
	return nil
}

// CreatePost ejecuta: validar -> validar música -> subir a MinIO -> insertar en transacción -> compensar si falla (RF-16)
func (s *PostService) CreatePost(ctx context.Context, input CreatePostInput) (*repositories.Post, error) {
	// 1. Validar contenido / adjuntos
	content := strings.TrimSpace(input.Content)
	hasMediaURL := len(input.MediaURLs) > 0 && strings.TrimSpace(input.MediaURLs[0]) != ""
	hasMediaFile := input.MediaFile != nil
	hasMusic := input.MusicReference != nil && strings.TrimSpace(input.MusicReference.ReferenceID) != ""

	if content == "" && !hasMediaURL && !hasMediaFile && !hasMusic {
		return nil, fmt.Errorf("%w: la publicación debe contener texto, multimedia o una referencia musical", ErrInvalidPostInput)
	}

	// 2. Validar referencia musical (RN-04, MU-07) antes de subir archivos o abrir transacción
	if input.MusicReference != nil {
		if err := ValidateMusicReferences([]models.MusicReference{*input.MusicReference}); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidPostInput, err)
		}
	}

	// 3. Subir archivo a MinIO si viene en la petición o validar URL enviada por el cliente
	var finalMediaURL *string
	var uploadedInThisRequest string

	if hasMediaFile {
		if s.storage == nil {
			log.Printf("[CreatePost] Almacenamiento multimedia no configurado")
			return nil, ErrInternalPostCreation
		}
		uploadedURL, err := s.storage.Upload(ctx, input.AuthorID, input.MediaFile)
		if err != nil {
			errMsg := err.Error()
			if strings.Contains(errMsg, "formato no soportado") || strings.Contains(errMsg, "supera el tamaño") {
				return nil, fmt.Errorf("%w: %v", ErrInvalidPostInput, err)
			}
			log.Printf("[CreatePost] Error subiendo archivo a MinIO: %v", err)
			return nil, ErrInternalPostCreation
		}
		uploadedInThisRequest = uploadedURL
		finalMediaURL = &uploadedURL
	} else if hasMediaURL {
		minioHost := ""
		if s.storage != nil {
			minioHost = s.storage.EndpointHost()
		}
		validatedURL, err := s.validatePostMediaURL(ctx, input.AuthorID, input.MediaURLs[0], minioHost)
		if err != nil {
			return nil, err
		}
		finalMediaURL = validatedURL
	}

	// 4. Insertar en PostgreSQL dentro de una transacción
	post, err := s.repo.CreatePost(ctx, repositories.CreatePostParams{
		AuthorID:      input.AuthorID,
		Content:       content,
		UrlMultimedia: finalMediaURL,
		Music:         input.MusicReference,
	})
	if err != nil {
		log.Printf("[CreatePost] Falló inserción transaccional en PostgreSQL: %v", err)

		// 5. Compensación con contexto independiente y reintentos para no dejar huérfanos en MinIO
		if uploadedInThisRequest != "" {
			s.compensateUploadedMedia(input.AuthorID, uploadedInThisRequest)
		}

		return nil, ErrInternalPostCreation
	}

	return post, nil
}

// EditPost valida los datos antes de enviarlos a la base de datos (RF-17)
func (s *PostService) EditPost(ctx context.Context, postID string, authorID string, newContent string) error {
	if strings.TrimSpace(newContent) == "" {
		return errors.New("el contenido de la publicación no puede estar vacío")
	}
	return s.repo.UpdatePost(ctx, postID, authorID, newContent)
}

// DeletePost elimina la publicación y limpia su archivo en MinIO solo si pertenece al autor (RF-18)
func (s *PostService) DeletePost(ctx context.Context, postID string, authorID string) error {
	_, err := s.repo.DeletePost(ctx, postID, authorID)
	if err != nil {
		return err
	}
	return nil
}

func (s *PostService) GetPost(ctx context.Context, postID string, requesterID string) (*repositories.Post, error) {
	authorID, err := s.repo.GetPostAuthorID(ctx, postID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, repositories.ErrPostNotFound
	}
	if err != nil {
		return nil, err
	}
	blocked, err := s.blockedWith(ctx, requesterID, []string{authorID})
	if err != nil {
		return nil, err
	}
	return s.repo.GetPostByIDExcluding(ctx, postID, requesterID, blocked)
}

func (s *PostService) CanAccessMedia(ctx context.Context, requesterID, objectKey string) (bool, error) {
	requesterID = strings.TrimSpace(requesterID)
	parts := strings.Split(objectKey, "/")
	if requesterID == "" || len(parts) != 3 || parts[0] != "posts" || parts[1] == "" ||
		parts[2] == "" || path.Clean(objectKey) != objectKey {
		return false, nil
	}

	blocked, err := s.blockedWithFresh(ctx, requesterID)
	if err != nil {
		return false, err
	}
	return s.repo.CanAccessMedia(ctx, requesterID, parts[1], objectKey, blocked)
}

func (s *PostService) GetAuthorPosts(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]repositories.Post, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}
	blocked, err := s.blockedWith(ctx, requesterID, []string{authorID})
	if err != nil {
		return nil, err
	}
	return s.repo.GetPostsByAuthorExcluding(ctx, authorID, requesterID, limit, offset, blocked)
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
	if err := s.EnsureCanInteract(ctx, userID, postID); err != nil {
		return err
	}
	return s.repo.AddLike(ctx, postID, userID)
}

var ErrBlocked = errors.New("BLOCKED")
var ErrNotFriend = errors.New("recipient is not a friend")
var ErrSharingUnavailable = errors.New("sharing dependency is unavailable")

type FriendshipValidator interface {
	ValidateFriendship(context.Context, string, string, string) error
}

type PostShareSender interface {
	SendPostShare(context.Context, string, string, string) (string, error)
}

func (s *PostService) EnsureCanInteract(ctx context.Context, userID, postID string) error {
	authorID, err := s.repo.GetPostAuthorID(ctx, postID)
	if err != nil {
		return err
	}
	if err := s.EnsureCanInteractWithUser(ctx, userID, authorID); err != nil {
		return err
	}
	post, err := s.repo.GetPostByIDExcluding(ctx, postID, userID, nil)
	if err != nil {
		return err
	}
	if post == nil {
		return repositories.ErrPostNotFound
	}
	return nil
}

func (s *PostService) EnsureCanInteractWithUser(ctx context.Context, userID, targetUserID string) error {
	blocked, err := s.blockedWith(ctx, userID, []string{targetUserID})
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
	candidateAuthors, err := s.repo.ListSavedPostAuthorIDs(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	blocked, err := s.blockedWith(ctx, userID, candidateAuthors)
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

func (s *PostService) SharePost(ctx context.Context, userID, postID, friendID, authorization string) (string, error) {
	userID = strings.TrimSpace(userID)
	friendID = strings.TrimSpace(friendID)
	if userID == "" || friendID == "" || friendID == userID {
		return "", ErrNotFriend
	}
	if err := s.EnsureCanInteract(ctx, userID, postID); err != nil {
		return "", err
	}
	if err := s.EnsureCanInteractWithUser(ctx, userID, friendID); err != nil {
		return "", err
	}
	if s.friendshipValidator == nil || s.postShareSender == nil {
		return "", ErrSharingUnavailable
	}
	if err := s.friendshipValidator.ValidateFriendship(ctx, userID, friendID, authorization); err != nil {
		return "", err
	}
	messageID, err := s.postShareSender.SendPostShare(ctx, userID, friendID, postID)
	if err != nil {
		return "", err
	}
	return messageID, nil
}

func (s *PostService) blockedWith(ctx context.Context, userID string, candidateIDs []string) ([]string, error) {
	if s.blockedUsers == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	return s.blockedUsers.BlockedWith(ctx, userID, candidateIDs)
}

func (s *PostService) blockedWithFresh(ctx context.Context, userID string) ([]string, error) {
	if s.blockedUsers == nil {
		return nil, errors.New("blocked users provider is not configured")
	}
	if provider, ok := s.blockedUsers.(interface {
		BlockedWithFresh(context.Context, string) ([]string, error)
	}); ok {
		return provider.BlockedWithFresh(ctx, userID)
	}
	return s.blockedUsers.BlockedWith(ctx, userID, nil)
}

// RF-20: Quitar Me gusta
func (s *PostService) RemoveLike(ctx context.Context, postID string, userID string) error {
	return s.repo.RemoveLike(ctx, postID, userID)
}
