package controllers

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/messaging"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type PostController struct {
	postService *services.PostService
}

func NewPostController(postService *services.PostService) *PostController {
	return &PostController{postService: postService}
}

// Estructura para recibir los datos de la nueva publicación
type CreatePostRequest struct {
	Content   string   `json:"content" binding:"required"`
	MediaURLs []string `json:"media_urls"` // Opcional, si manejas imágenes
	MusicID   string   `json:"music_id"`   // Agregado para usar el nuevo campo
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

	// 2. Validar el cuerpo de la petición (JSON)
	var req CreatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}

	// 3. ENVIAR A GUARDAR
	post, err := ctrl.postService.CreatePost(c.Request.Context(), authorID, req.Content, req.MediaURLs)
	if err != nil {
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
		if err.Error() == "publicación no encontrada o no tienes permisos de autor" {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()}) // 403 Forbidden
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
		if err.Error() == "publicación no encontrada o no tienes permisos de autor" {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()}) // 403 Forbidden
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

func (ctrl *PostController) CanAccessMedia(c *gin.Context) {
	requesterID := c.GetString("userID")
	if requesterID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}
	objectKey := c.Query("key")
	allowed, err := ctrl.postService.CanAccessMedia(c.Request.Context(), requesterID, objectKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudieron verificar los permisos del archivo"})
		return
	}
	if !allowed {
		c.JSON(http.StatusNotFound, gin.H{"error": "archivo multimedia no disponible"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"allowed": true})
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
