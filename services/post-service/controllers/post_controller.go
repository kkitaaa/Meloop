package controllers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/services"
)

type PostController struct {
	postService       *services.PostService
	restrictionClient *services.PostingRestrictionChecker
}

func NewPostController(postService *services.PostService, restrictionClient ...*services.PostingRestrictionChecker) *PostController {
	var checker *services.PostingRestrictionChecker
	if len(restrictionClient) > 0 {
		checker = restrictionClient[0]
	}
	return &PostController{
		postService:       postService,
		restrictionClient: checker,
	}
}

func enforcePostingAllowed(c *gin.Context, checker *services.PostingRestrictionChecker, userID string) bool {
	if checker == nil || userID == "" {
		return true
	}
	status, err := checker.CheckPostingAllowed(c.Request.Context(), userID)
	if err == nil && status != nil && status.Restricted {
		untilStr := ""
		if status.Until != nil {
			untilStr = status.Until.UTC().Format(time.RFC3339)
		} else if status.UntilRaw != "" {
			untilStr = status.UntilRaw
		}
		c.JSON(http.StatusForbidden, gin.H{
			"error": "POSTING_RESTRICTED",
			"until": untilStr,
		})
		return false
	}
	return true
}

// Estructura para recibir los datos de la nueva publicación
type CreatePostRequest struct {
	Content   string   `json:"content" binding:"required"`
	MediaURLs []string `json:"media_urls"`
	MusicID   string   `json:"music_id"`
}

// Estructura para recibir el nuevo contenido en formato JSON (Edición)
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

	if !enforcePostingAllowed(c, ctrl.restrictionClient, authorID) {
		return
	}

	var req CreatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "datos inválidos o incompletos"})
		return
	}

	post, err := ctrl.postService.CreatePost(c.Request.Context(), authorID, req.Content, req.MediaURLs)
	if err != nil {
		println("ERROR AL GUARDAR POST:", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo guardar la publicación en la base de datos"})
		return
	}

	c.JSON(http.StatusCreated, post)
}

// UpdatePost maneja la petición PUT/PATCH para editar contenido (RF-17)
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
		if err.Error() == "publicación no encontrada o no tienes permisos de autor" {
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

	authorID := c.GetString("userID")
	if authorID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario no autenticado"})
		return
	}

	err := ctrl.postService.DeletePost(c.Request.Context(), postID, authorID)
	if err != nil {
		if err.Error() == "publicación no encontrada o no tienes permisos de autor" {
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

// GetPostByID devuelve un único post validando bloqueos
func (ctrl *PostController) GetPostByID(c *gin.Context) {
	postID := c.Param("id")
	requesterID := c.GetString("userID")

	post, err := ctrl.postService.GetPost(c.Request.Context(), postID, requesterID)
	if err != nil {
		println("ERROR REAL DE BD (GetPostByID):", err.Error())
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
