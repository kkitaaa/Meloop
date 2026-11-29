package controllers

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type ModerationActionController struct{ db *sql.DB }

func NewModerationActionController(db *sql.DB) *ModerationActionController {
	return &ModerationActionController{db: db}
}
func (ctrl *ModerationActionController) SetPostVisibility(c *gin.Context) {
	var req struct {
		Visibility string `json:"visibility"`
		Reason     string `json:"reason"`
	}
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	var query string
	switch strings.ToLower(req.Visibility) {
	case "hidden":
		query = `UPDATE publicacion SET hidden_at=NOW() WHERE id_publicacion=$1 AND deleted_at IS NULL`
	case "deleted":
		query = `UPDATE publicacion SET deleted_at=NOW() WHERE id_publicacion=$1 AND deleted_at IS NULL`
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid visibility"})
		return
	}
	result, err := ctrl.db.ExecContext(c.Request.Context(), query, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update post"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "post not found"})
		return
	}
	c.Status(http.StatusNoContent)
}
func (ctrl *ModerationActionController) DeleteComment(c *gin.Context) {
	result, err := ctrl.db.ExecContext(c.Request.Context(), `UPDATE comentario SET deleted_at=NOW() WHERE id_comentario=$1 AND deleted_at IS NULL`, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not delete comment"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "comment not found"})
		return
	}
	c.Status(http.StatusNoContent)
}
