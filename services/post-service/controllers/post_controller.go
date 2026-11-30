package controllers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
)

type PostController struct {
	postService *services.PostService
}

func NewPostController(postService *services.PostService) *PostController {
	return &PostController{postService: postService}
}

// CreatePostRequest recibe los datos de la nueva publicación (PST-01)
type CreatePostRequest struct {
	Content         string                  `json:"content" binding:"required"`
	MediaURLs       []string                `json:"media_urls"`
	MusicID         string                  `json:"music_id"`
	MusicReferences []models.MusicReference `json:"music_references"`
}

// UpdatePostRequest recibe el nuevo contenido en formato JSON (Edición PST-09)
type UpdatePostRequest struct {
	Content string `json:"content" binding:"required"`
}

// CreatePost maneja la petición POST para crear una publicación y guardarla en BD
func (ctrl *PostController) CreatePost(c *gin.Context) {
	authorID := c.GetString("userID")
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	var req CreatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}

	post, err := ctrl.postService.CreatePostWithOptions(
		c.Request.Context(),
		authorID,
		req.Content,
		req.MediaURLs,
		req.MusicID,
		req.MusicReferences,
	)
	if err != nil {
		if errors.Is(err, services.ErrInvalidMusic) || errors.Is(err, services.ErrInvalidPostContent) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo guardar la publicación en la base de datos"})
		return
	}

	c.JSON(http.StatusCreated, post)
}

// UpdatePost maneja la petición PUT para editar contenido (PST-09 / RF-17 / RN-03 / RN-17)
func (ctrl *PostController) UpdatePost(c *gin.Context) {
	postID := c.Param("id")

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
		if errors.Is(err, repositories.ErrPostNotOwned) ||
			errors.Is(err, repositories.ErrPostNotFoundOrUnauthorized) ||
			errors.Is(err, repositories.ErrEditWindowExpired) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, services.ErrInvalidPostContent) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
		if errors.Is(err, repositories.ErrPostNotOwned) || errors.Is(err, repositories.ErrPostNotFoundOrUnauthorized) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error interno al eliminar"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "publicación eliminada correctamente"})
}

func getPaginationParams(c *gin.Context) (int, int) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	return limit, offset
}

// GetPostByID devuelve un único post
func (ctrl *PostController) GetPostByID(c *gin.Context) {
	postID := c.Param("id")
	requesterID := c.GetString("userID")

	post, err := ctrl.postService.GetPost(c.Request.Context(), postID, requesterID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, posts)
}

// Search busca posts por texto, canción o categoría (paginado)
func (ctrl *PostController) Search(c *gin.Context) {
	query := c.Query("q")
	category := c.Query("category")
	if category == "" {
		category = c.Query("type")
	}
	musicID := c.Query("music_id")
	if musicID == "" {
		musicID = c.Query("song_id")
	}
	authorID := c.Query("author_id")
	requesterID := c.GetString("userID")
	limit, offset := getPaginationParams(c)

	posts, err := ctrl.postService.SearchPostsWithFilters(c.Request.Context(), repositories.PostSearchFilters{
		Query:       query,
		Category:    category,
		MusicID:     musicID,
		AuthorID:    authorID,
		RequesterID: requesterID,
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		if errors.Is(err, services.ErrInvalidSearchCategory) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		println("ERROR REAL DE BD (Search):", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, posts)
}
