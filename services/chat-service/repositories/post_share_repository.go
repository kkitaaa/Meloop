package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var ErrPostNotFound = errors.New("shared post not found")

type PostShareRepository interface {
	PostExists(ctx context.Context, postID string) (bool, error)
	CreatePostShare(ctx context.Context, senderID, recipientID, postID string) (string, error)
}

type SQLPostShareRepository struct {
	db *sql.DB
}

func NewSQLPostShareRepository(db *sql.DB) *SQLPostShareRepository {
	return &SQLPostShareRepository{db: db}
}

func (repository *SQLPostShareRepository) PostExists(ctx context.Context, postID string) (bool, error) {
	var exists bool
	if err := repository.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM publicacion WHERE id_publicacion = $1)
	`, postID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check shared post: %w", err)
	}
	return exists, nil
}

func (repository *SQLPostShareRepository) CreatePostShare(ctx context.Context, senderID, recipientID, postID string) (string, error) {
	content, err := json.Marshal(struct {
		Type   string `json:"type"`
		PostID string `json:"post_id"`
	}{Type: "post_share", PostID: postID})
	if err != nil {
		return "", fmt.Errorf("encode post-share message: %w", err)
	}

	tx, err := repository.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin post-share transaction: %w", err)
	}
	defer tx.Rollback()

	var existingPostID string
	if err := tx.QueryRowContext(ctx, `
		SELECT id_publicacion
		FROM publicacion
		WHERE id_publicacion = $1
		FOR KEY SHARE
	`, postID).Scan(&existingPostID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrPostNotFound
		}
		return "", fmt.Errorf("lock shared post: %w", err)
	}

	messageID := uuid.NewString()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO mensaje_chat (
			id_mensaje, id_emisor, id_receptor, contenido, estado
		)
		VALUES ($1, $2, $3, $4, 'ENVIADO')
	`, messageID, senderID, recipientID, string(content))
	if err != nil {
		return "", fmt.Errorf("persist post-share message: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit post-share message: %w", err)
	}
	return messageID, nil
}
