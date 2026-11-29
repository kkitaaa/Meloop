package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrCommentNotFound = errors.New("comentario no encontrado")

type RecentActivity struct {
	ID     string
	UserID string
	PostID string
	Type   string
}

type RecentActivityRepository interface {
	RecordRecentActivity(ctx context.Context, activity RecentActivity) error
	ResolveCommentPostID(ctx context.Context, commentID string) (string, error)
}

type postgresRecentActivityRepository struct {
	pool *pgxpool.Pool
}

func NewRecentActivityRepository(pool *pgxpool.Pool) RecentActivityRepository {
	return &postgresRecentActivityRepository{pool: pool}
}

func (repository *postgresRecentActivityRepository) ResolveCommentPostID(
	ctx context.Context,
	commentID string,
) (string, error) {
	if repository.pool == nil {
		return "", errors.New("database connection pool is not initialized")
	}

	var postID string

	err := repository.pool.QueryRow(ctx, `
		SELECT id_publicacion::text
		FROM comentario
		WHERE id_comentario::text = $1
		LIMIT 1
	`, commentID).Scan(&postID)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: %s", ErrCommentNotFound, commentID)
	}

	if err != nil {
		return "", fmt.Errorf("resolve parent publication for comment: %w", err)
	}

	if postID == "" {
		return "", fmt.Errorf("%w: publicación padre no encontrada", ErrCommentNotFound)
	}

	return postID, nil
}

func (repository *postgresRecentActivityRepository) RecordRecentActivity(
	ctx context.Context,
	activity RecentActivity,
) error {
	if repository.pool == nil {
		return errors.New("database connection pool is not initialized")
	}

	_, err := repository.pool.Exec(ctx, `
		INSERT INTO INTERACCION (
			id_interaccion,
			id_usuario,
			id_publicacion,
			tipo
		)
		SELECT
			$1::varchar(64),
			$2::varchar(64),
			$3::varchar(64),
			$4::varchar(50)
		WHERE NOT EXISTS (
			SELECT 1
			FROM CONFIGURACION_PRIVACIDAD privacy
			WHERE privacy.id_usuario = $2::varchar(64)
			  AND UPPER(TRIM(COALESCE(
				  privacy.visibilidad_interacciones,
				  'PUBLICO'
			  ))) = 'PRIVADO'
		)
		ON CONFLICT (id_interaccion) DO NOTHING`,
		activity.ID,
		activity.UserID,
		activity.PostID,
		activity.Type,
	)

	if err != nil {
		return fmt.Errorf("insert recent user activity: %w", err)
	}

	return nil
}
