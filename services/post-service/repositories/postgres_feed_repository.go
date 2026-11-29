package repositories

import (
	"fmt"
	"strings"

	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

type FeedRepository interface {
	GetMainFeed(userID string, limit, offset int) ([]models.FeedPost, error)
}

type PostgresFeedRepository struct {
	db *gorm.DB
}

func NewPostgresFeedRepository(db *gorm.DB) *PostgresFeedRepository {
	return &PostgresFeedRepository{db: db}
}

func (r *PostgresFeedRepository) GetMainFeed(userID string, limit, offset int) ([]models.FeedPost, error) {
	return r.GetMainFeedWithMode(userID, "recent", limit, offset)
}

func (r *PostgresFeedRepository) GetMainFeedWithMode(userID, mode string, limit, offset int) ([]models.FeedPost, error) {
	var feed []models.FeedPost

	orderBy := "p.fecha_creacion DESC, p.id_publicacion DESC"
	if strings.EqualFold(strings.TrimSpace(mode), "popular") {
		orderBy = "(COALESCE(l.likes_count, 0) + COALESCE(c.comments_count, 0)) DESC, p.fecha_creacion DESC, p.id_publicacion DESC"
	}

	query := fmt.Sprintf(`
		SELECT DISTINCT ON (p.fecha_creacion, p.id_publicacion)
			p.id_publicacion AS id,
			p.texto AS content,
			COALESCE(p.url_multimedia, '') AS media_url,
			p.fecha_creacion AS created_at,
			u.id_usuario AS author_id,
			u.username AS author_username,
			'' AS author_avatar,
			COALESCE(l.likes_count, 0) AS likes_count,
			EXISTS (
				SELECT 1 FROM interaccion il
				WHERE il.id_publicacion = p.id_publicacion
					AND il.id_usuario = ?
					AND LOWER(il.tipo) = 'like'
			) AS is_liked,
			COALESCE(c.comments_count, 0) AS comments_count
		FROM publicacion p
		JOIN usuario u ON p.id_usuario = u.id_usuario
		LEFT JOIN configuracion_privacidad privacy
			ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE LOWER(tipo) = 'like'
			GROUP BY id_publicacion
		) l ON p.id_publicacion = l.id_publicacion
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_comentario) AS comments_count
			FROM comentario
			GROUP BY id_publicacion
		) c ON p.id_publicacion = c.id_publicacion
		WHERE (
			p.id_usuario = ?
			OR (
				p.id_usuario IN (
					SELECT id_usuario_2 FROM amistad
					WHERE id_usuario_1 = ?
						AND UPPER(estado) = 'ACEPTADA'
					UNION
					SELECT id_usuario_1 FROM amistad
					WHERE id_usuario_2 = ?
						AND UPPER(estado) = 'ACEPTADA'
				)
				AND UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'AMIGOS'
			)
			OR UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'PUBLICO'
		)
		AND NOT EXISTS (
			SELECT 1 FROM bloqueo b
			WHERE (
				b.id_usuario_bloqueador = ?
				AND b.id_usuario_bloqueado = p.id_usuario
			) OR (
				b.id_usuario_bloqueado = ?
				AND b.id_usuario_bloqueador = p.id_usuario
			)
		)
		ORDER BY %s
		LIMIT ? OFFSET ?
	`, orderBy)

	err := r.db.Raw(
		query,
		userID,
		userID,
		userID,
		userID,
		userID,
		userID,
		limit,
		offset,
	).Scan(&feed).Error
	if err != nil {
		return nil, err
	}

	return feed, nil
}
