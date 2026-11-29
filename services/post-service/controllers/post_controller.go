package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/minio/minio-go/v7"
)

type PostController struct {
	postService *services.PostService
	minioClient *minio.Client
}

func (ctrl *PostController) SetMinIOClient(client *minio.Client) { ctrl.minioClient = client }

func NewPostController(postService *services.PostService) *PostController {
	return &PostController{postService: postService}
}

// Estructura para recibir los datos de la nueva publicación
type CreatePostRequest struct {
	Content         string                  `json:"content" binding:"required"`
	MediaURLs       []string                `json:"media_urls"` // Opcional, si manejas imágenes
	MusicID         string                  `json:"music_id"`   // Agregado para usar el nuevo campo
	MusicReferences []models.MusicReference `json:"music_references"`
}

// Estructura para recibir el nuevo contenido en formato JSON (Edición)
type UpdatePostRequest struct {
	Content string `json:"content" binding:"required"`
}

// CreatePost maneja la petición POST para crear una publicación y guardarla en BD
func (ctrl *PostController) CreatePost(c *gin.Context) {
	// 1. Obtener el ID del autor desde el token/contexto
	authorID := c.GetString("userID")
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	var req CreatePostRequest
	var uploadFile *multipart.FileHeader
	if strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		req.Content = c.PostForm("content")
		req.MusicID = strings.TrimSpace(c.PostForm("music_id"))
		for _, id := range c.PostFormArray("music_ids") {
			req.MusicReferences = append(req.MusicReferences, models.MusicReference{Provider: "spotify", ReferenceID: id, ReferenceType: models.TrackReference})
		}
		if raw := c.PostForm("music_references"); raw != "" {
			var references []models.MusicReference
			if err := json.Unmarshal([]byte(raw), &references); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_MUSIC_REFERENCE", "message": "Referencias musicales inválidas"})
				return
			}
			req.MusicReferences = append(req.MusicReferences, references...)
		}
		if file, err := c.FormFile("file"); err == nil {
			uploadFile = file
		}
	} else if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}

	// 3. ENVIAR A GUARDAR
	req.MusicID = strings.TrimSpace(req.MusicID)
	var trackIDs []string
	if id := strings.TrimSpace(req.MusicID); id != "" {
		trackIDs = append(trackIDs, id)
	}
	for _, ref := range req.MusicReferences {
		provider := strings.ToLower(strings.TrimSpace(ref.Provider))
		kind := strings.ToLower(strings.TrimSpace(string(ref.ReferenceType)))
		id := strings.TrimSpace(ref.ReferenceID)
		if provider != "spotify" || kind != string(models.TrackReference) || id == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_MUSIC_REFERENCE", "message": "Solo se admiten referencias Spotify de tipo track con ID"})
			return
		}
		trackIDs = append(trackIDs, id)
	}
	if uploadFile == nil && len(req.MediaURLs) > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "ATOMIC_MEDIA_REQUIRED", "message": "Envía el archivo junto con la publicación; media_urls ya no se acepta"})
		return
	}
	if err := ctrl.postService.ValidateMusicTracks(c.Request.Context(), trackIDs); err != nil {
		writeMusicValidationError(c, err)
		return
	}
	var uploadedKey string
	if uploadFile != nil {
		url, key, err := services.UploadMediaWithKey(c.Request.Context(), ctrl.minioClient, uploadFile)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
		req.MediaURLs = append(req.MediaURLs, url)
		uploadedKey = key
	}
	if req.MusicID == "" && len(trackIDs) > 0 {
		req.MusicID = trackIDs[0]
	}
	post, err := ctrl.postService.CreatePostWithValidatedMusic(c.Request.Context(), authorID, req.Content, req.MusicID, req.MediaURLs, trackIDs)
	if err != nil {
		if uploadedKey != "" {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if cleanupErr := services.DeleteUploadedMedia(cleanupCtx, ctrl.minioClient, uploadedKey); cleanupErr != nil {
				log.Printf("No se pudo limpiar el objeto multimedia %s tras fallar la publicación: %v", uploadedKey, cleanupErr)
			}
			cancel()
		}
		if errors.Is(err, services.ErrMusicNotFound) || errors.Is(err, services.ErrMusicUnavailable) {
			writeMusicValidationError(c, err)
			return
		}
		if errors.Is(err, repositories.ErrPostingRestricted) {
			c.JSON(http.StatusForbidden, gin.H{"error": "cuenta temporalmente restringida para publicar"})
			return
		}
		println("ERROR AL GUARDAR POST:", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo guardar la publicación en la base de datos"})
		return
	}

	// 4. PUBLICAR EVENTO ASÍNCRONAMENTE (RNF-05, RF-16)
	go func() {
		// Nota: Si tu struct de base de datos usa otro nombre para el ID (ej: IdPublicacion),
		// cambia post.ID por el nombre correcto.
		err := messaging.PublishPostCreated(authorID, post.ID)
		if err != nil {
			log.Printf("[Alerta] El post %s fue creado, pero falló la publicación en RabbitMQ: %v", post.ID, err)
		}
	}()

	// 5. Responder 201 Created con el objeto ya guardado
	c.JSON(http.StatusCreated, post)
}

func writeMusicValidationError(c *gin.Context, err error) {
	if errors.Is(err, services.ErrMusicNotFound) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"code": "MUSIC_NOT_FOUND", "message": "La canción no existe en Spotify"})
		return
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{"code": "MUSIC_UNAVAILABLE", "message": "Spotify no está disponible"})
}

// UpdatePost maneja la petición PUT/PATCH para editar contenido (RF-17)
func (ctrl *PostController) UpdatePost(c *gin.Context) {
	postID := c.Param("id")

	// IMPORTANTE: Obtenemos el ID del usuario directamente del contexto de Gin
	authorID := c.GetString("userID")
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	var req UpdatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}

	err := ctrl.postService.EditPost(c.Request.Context(), postID, authorID, req.Content)
	if err != nil {
		if errors.Is(err, repositories.ErrPostNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, repositories.ErrUnauthorized) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error interno al actualizar"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "publicación actualizada correctamente"})
}

// DeletePost maneja la petición DELETE para eliminar la publicación (RF-18)
func (ctrl *PostController) DeletePost(c *gin.Context) {
	postID := c.Param("id")

	// Validación de seguridad obligatoria
	authorID := c.GetString("userID")
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	err := ctrl.postService.DeletePost(c.Request.Context(), postID, authorID)
	if err != nil {
		if errors.Is(err, repositories.ErrPostNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, repositories.ErrUnauthorized) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error interno al eliminar"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "publicación eliminada correctamente"})
}

// helper para extraer limit y offset de la URL de forma segura
func getPaginationParams(c *gin.Context) (int, int) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	return limit, offset
}

// GetPostByID devuelve un único post validando bloqueos
func (ctrl *PostController) GetPostByID(c *gin.Context) {
	postID := c.Param("id")
	requesterID := c.GetString("userID")

	post, err := ctrl.postService.GetPost(c.Request.Context(), postID, requesterID)
	if err != nil {
		if errors.Is(err, repositories.ErrPostNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo cargar la publicación"})
		return
	}

	c.JSON(http.StatusOK, post)
}

// GetPostsByAuthor devuelve los posts de un usuario específico (paginado)
func (ctrl *PostController) GetPostsByAuthor(c *gin.Context) {
	authorID := c.Param("authorId")
	requesterID := c.GetString("userID")
	limit, offset := getPaginationParams(c)

	posts, err := ctrl.postService.GetAuthorPosts(c.Request.Context(), authorID, requesterID, limit, offset)
	if err != nil {
		println("ERROR REAL DE BD (GetPostsByAuthor):", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, posts)
}

// Search busca posts por texto (paginado)
func (ctrl *PostController) Search(c *gin.Context) {
	query := c.Query("q")
	requesterID := c.GetString("userID")
	limit, offset := getPaginationParams(c)

	posts, err := ctrl.postService.SearchPosts(c.Request.Context(), query, requesterID, limit, offset)
	if err != nil {
		println("ERROR REAL DE BD (Search):", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, posts)
}

// LikePost maneja la petición POST para dar me gusta a una publicación y emite un evento (RF-20)
func (ctrl *PostController) LikePost(c *gin.Context) {
	postID := c.Param("id")
	userID := c.GetString("userID")

	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	err := ctrl.postService.AddLike(c.Request.Context(), postID, userID)
	if err != nil {
		if errors.Is(err, services.ErrBlocked) {
			writeBlockedError(c)
			return
		}
		if err.Error() == "el usuario ya dio me gusta a esta publicación" {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()}) // 409 Conflict si ya existe
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error interno al registrar el like"})
		return
	}

	// Emitir evento a RabbitMQ de forma asíncrona
	go func(uID, pID string) {
		if pubErr := messaging.PublishPostLiked(uID, pID); pubErr != nil {
			println("ERROR: No se pudo publicar el evento de Like en RabbitMQ:", pubErr.Error())
		}
	}(userID, postID)

	c.JSON(http.StatusOK, gin.H{"message": "like registrado correctamente"})
}

// UnlikePost maneja la petición DELETE para quitar el me gusta de una publicación y emite un evento (RF-20)
func (ctrl *PostController) UnlikePost(c *gin.Context) {
	postID := c.Param("id")
	userID := c.GetString("userID")

	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	err := ctrl.postService.RemoveLike(c.Request.Context(), postID, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error interno al eliminar el like"})
		return
	}

	// Emitir evento a RabbitMQ de forma asíncrona
	go func(uID, pID string) {
		if pubErr := messaging.PublishPostUnliked(uID, pID); pubErr != nil {
			println("ERROR: No se pudo publicar el evento de Unlike en RabbitMQ:", pubErr.Error())
		}
	}(userID, postID)

	c.JSON(http.StatusOK, gin.H{"message": "like eliminado correctamente"})
}
