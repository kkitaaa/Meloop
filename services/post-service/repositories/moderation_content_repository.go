package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/meloop/post-service/models"
)

type ModerationContentRepository interface {
	GetPostModerationContent(context.Context, string, string) (models.ModerationContent, error)
	GetCommentModerationContent(context.Context, string, string) (models.ModerationContent, error)
}

type PostgresModerationContentRepository struct {
	db *sql.DB
}

func NewPostgresModerationContentRepository(db *sql.DB) *PostgresModerationContentRepository {
	return &PostgresModerationContentRepository{db: db}
}

func (r *PostgresModerationContentRepository) GetPostModerationContent(ctx context.Context, postID, viewerID string) (models.ModerationContent, error) {
	var content models.ModerationContent
	var mediaURL, spotifyID sql.NullString
	var editedAt sql.NullTime
	var visibleByPrivacy bool

	err := r.db.QueryRowContext(ctx, `
		SELECT p.id_usuario, p.texto, p.url_multimedia, song.spotify_id,
			p.fecha_creacion, p.edited_at, (p.deleted_at IS NOT NULL OR p.hidden_at IS NOT NULL),
			(
				p.id_usuario = $2
				OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad a
						WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
							AND (
								(a.id_usuario_1 = $2 AND a.id_usuario_2 = p.id_usuario)
								OR (a.id_usuario_2 = $2 AND a.id_usuario_1 = p.id_usuario)
							)
					)
				)
			)
		FROM publicacion p
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN cancion song ON song.id_cancion = p.id_cancion
		WHERE p.id_publicacion = $1
	`, postID, viewerID).Scan(
		&content.AuthorID,
		&content.Snapshot.Text,
		&mediaURL,
		&spotifyID,
		&content.Snapshot.CreatedAt,
		&editedAt,
		&content.Deleted,
		&visibleByPrivacy,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.ModerationContent{}, sql.ErrNoRows
	}
	if err != nil {
		return models.ModerationContent{}, fmt.Errorf("get post moderation content: %w", err)
	}

	content.Exists = true
	content.VisibleToViewer = visibleByPrivacy && !content.Deleted
	content.Snapshot.MediaURLs = mediaURLs(mediaURL)
	content.Snapshot.EditedAt = nullableTime(editedAt)
	content.Snapshot.MusicRef = musicReference(spotifyID)
	return content, nil
}

func (r *PostgresModerationContentRepository) GetCommentModerationContent(ctx context.Context, commentID, viewerID string) (models.ModerationContent, error) {
	var content models.ModerationContent
	var editedAt sql.NullTime
	var commentDeleted, postDeleted, visibleByPrivacy bool

	err := r.db.QueryRowContext(ctx, `
		SELECT c.id_usuario, p.id_usuario, c.id_publicacion, c.texto, c.fecha_creacion, c.edited_at,
			c.deleted_at IS NOT NULL, p.deleted_at IS NOT NULL,
			(
				p.id_usuario = $2
				OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad a
						WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
							AND (
								(a.id_usuario_1 = $2 AND a.id_usuario_2 = p.id_usuario)
								OR (a.id_usuario_2 = $2 AND a.id_usuario_1 = p.id_usuario)
							)
					)
				)
			)
		FROM comentario c
		JOIN publicacion p ON p.id_publicacion = c.id_publicacion
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		WHERE c.id_comentario = $1
	`, commentID, viewerID).Scan(
		&content.AuthorID,
		&content.ParentAuthorID,
		&content.PostID,
		&content.Snapshot.Text,
		&content.Snapshot.CreatedAt,
		&editedAt,
		&commentDeleted,
		&postDeleted,
		&visibleByPrivacy,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.ModerationContent{}, sql.ErrNoRows
	}
	if err != nil {
		return models.ModerationContent{}, fmt.Errorf("get comment moderation content: %w", err)
	}

	content.Exists = true
	content.Deleted = commentDeleted
	content.VisibleToViewer = visibleByPrivacy && !commentDeleted && !postDeleted
	content.Snapshot.MediaURLs = []string{}
	content.Snapshot.EditedAt = nullableTime(editedAt)
	return content, nil
}

func mediaURLs(mediaURL sql.NullString) []string {
	if !mediaURL.Valid || mediaURL.String == "" {
		return []string{}
	}
	return []string{mediaURL.String}
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

func musicReference(spotifyID sql.NullString) *models.ModerationMusicReference {
	if !spotifyID.Valid || spotifyID.String == "" {
		return nil
	}
	return &models.ModerationMusicReference{Type: "track", SpotifyID: spotifyID.String}
}
