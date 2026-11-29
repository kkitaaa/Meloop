package controllers

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func InternalModerationRequired(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		got, ok := strings.CutPrefix(strings.TrimSpace(c.GetHeader("Authorization")), "Bearer ")
		if token == "" || !ok || len(got) != len(token) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid service credentials"})
			return
		}
		c.Next()
	}
}
func ModerationRestriction(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Level        string `json:"level"`
			Reason       string `json:"reason"`
			DurationDays int    `json:"duration_days"`
		}
		if c.ShouldBindJSON(&req) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		id := c.Param("id")
		if req.Level == "warning" {
			var exists bool
			err := pool.QueryRow(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM usuario WHERE id_usuario=$1)`, id).Scan(&exists)
			if err != nil {
				c.JSON(500, gin.H{"error": "database error"})
				return
			}
			if !exists {
				c.JSON(404, gin.H{"error": "user not found"})
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		if req.Level != "temporary" || req.DurationDays <= 0 {
			c.JSON(400, gin.H{"error": "invalid restriction"})
			return
		}
		until := time.Now().UTC().Add(time.Duration(req.DurationDays) * 24 * time.Hour)
		tag, err := pool.Exec(c.Request.Context(), `UPDATE usuario SET posting_restricted_until=$2 WHERE id_usuario=$1`, id, until)
		if err != nil {
			c.JSON(500, gin.H{"error": "could not restrict user"})
			return
		}
		if tag.RowsAffected() == 0 {
			c.JSON(404, gin.H{"error": "user not found"})
			return
		}
		c.Status(http.StatusNoContent)
	}
}
