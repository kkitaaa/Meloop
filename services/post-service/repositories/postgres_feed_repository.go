package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

const maxFeedCandidates = 200
const postgresMaxParameters = 65535

type FeedRepository interface {
	ListCandidates(ctx context.Context, userID string, recommendedIDs []string, limit int) ([]FeedCandidate, error)
	GetPostsByIDs(ctx context.Context, userID string, postIDs []string) ([]Post, error)
	ExcludeBlockedAuthors(ctx context.Context, userID string, authorIDs []string) ([]string, error)
}

type FeedPersonalizationRepository interface {
	GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, error)
	GetAuthorInteractionScores(ctx context.Context, userID string, authorIDs []string) (map[string]float64, error)
}

type FeedCandidate struct {
	Post
	CommentsCount  int
	MusicSpotifyID string
	MusicArtist    string
}

type PostgresFeedRepository struct {
	db      *gorm.DB
	timeout time.Duration
}

func NewPostgresFeedRepository(db *gorm.DB, timeouts ...time.Duration) *PostgresFeedRepository {
	timeout := 220 * time.Millisecond
	if len(timeouts) > 0 && timeouts[0] > 0 {
		timeout = timeouts[0]
	}
	return &PostgresFeedRepository{db: db, timeout: timeout}
}

func (r *PostgresFeedRepository) ListCandidates(ctx context.Context, userID string, recommendedIDs []string, limit int) ([]FeedCandidate, error) {
	if len(recommendedIDs) > maxFeedCandidates {
		recommendedIDs = recommendedIDs[:maxFeedCandidates]
	}
	if limit < 1 || limit > maxFeedCandidates {
		limit = maxFeedCandidates
	}

	query := `
		SELECT p.id_publicacion AS id, p.id_usuario AS author_id, p.texto AS content,
			p.id_cancion AS music_id, p.url_multimedia AS url_multimedia, p.fecha_creacion AS created_at,
			COALESCE(song.spotify_id, '') AS music_spotify_id,
			COALESCE(song.artista_nombre, '') AS music_artist,
			COALESCE(l.likes_count, 0) AS likes_count,
			EXISTS (
				SELECT 1 FROM interaccion il
				WHERE il.id_publicacion = p.id_publicacion
					AND il.id_usuario = ?
					AND LOWER(il.tipo) = 'like'
			) AS is_liked,
			COALESCE(c.comments_count, 0) AS comments_count
		FROM publicacion p
		JOIN usuario u ON u.id_usuario = p.id_usuario
		LEFT JOIN cancion song ON song.id_cancion = p.id_cancion
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS likes_count
			FROM interaccion WHERE LOWER(tipo) = 'like' GROUP BY id_publicacion
		) l ON l.id_publicacion = p.id_publicacion
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS comments_count
			FROM comentario GROUP BY id_publicacion
		) c ON c.id_publicacion = p.id_publicacion
		WHERE p.fecha_creacion >= NOW() - INTERVAL '7 days'
			AND (
				p.id_usuario = ?
				OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad a
						WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
							AND (
								(a.id_usuario_1 = ? AND a.id_usuario_2 = p.id_usuario)
								OR (a.id_usuario_2 = ? AND a.id_usuario_1 = p.id_usuario)
							)
					)
				)
				OR (%s)
			)
			AND COALESCE(u.suspendido, FALSE) = FALSE
			AND NOT EXISTS (
				SELECT 1 FROM accion_moderacion am
				WHERE am.id_usuario_afectado = p.id_usuario
					AND UPPER(TRIM(am.tipo_accion)) IN ('BAN', 'SUSPENSION', 'INACTIVO', 'DESACTIVADO')
			)
			AND (
				(u.fecha_creacion IS NOT NULL AND u.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months')
				OR (u.fecha_ultimo_login IS NOT NULL AND u.fecha_ultimo_login >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months')
				OR EXISTS (
					SELECT 1 FROM publicacion active_post
					WHERE active_post.id_usuario = p.id_usuario
						AND active_post.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months'
				)
				OR EXISTS (
					SELECT 1 FROM interaccion active_interaction
					WHERE active_interaction.id_usuario = p.id_usuario
						AND active_interaction.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months'
				)
				OR (
					u.fecha_creacion IS NULL
					AND u.fecha_ultimo_login IS NULL
					AND NOT EXISTS (SELECT 1 FROM publicacion old_post WHERE old_post.id_usuario = p.id_usuario)
					AND NOT EXISTS (SELECT 1 FROM interaccion old_interaction WHERE old_interaction.id_usuario = p.id_usuario)
				)
			)
		ORDER BY CASE WHEN (%s) THEN 1 ELSE 0 END DESC, p.fecha_creacion DESC, p.id_publicacion
		LIMIT ?
	`

	recommendedClause := "FALSE"
	recommendedOrder := "FALSE"
	args := []any{userID, userID, userID, userID}
	if len(recommendedIDs) > 0 {
		idPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(recommendedIDs)), ",")
		recommendedClause = fmt.Sprintf(`
			p.id_publicacion IN (%s)
			AND (
				UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad recommended_friend
						WHERE UPPER(TRIM(recommended_friend.estado)) = 'ACEPTADA'
							AND (
								(recommended_friend.id_usuario_1 = ? AND recommended_friend.id_usuario_2 = p.id_usuario)
								OR (recommended_friend.id_usuario_2 = ? AND recommended_friend.id_usuario_1 = p.id_usuario)
							)
					)
				)
			)
		`, idPlaceholders)
		args = append(args, stringArgsToAny(recommendedIDs)...)
		args = append(args, userID, userID)
		recommendedOrder = "p.id_publicacion IN (" + idPlaceholders + ")"
		args = append(args, stringArgsToAny(recommendedIDs)...)
	}
	query = fmt.Sprintf(query, recommendedClause, recommendedOrder)
	args = append(args, limit)

	if len(args) > postgresMaxParameters {
		return nil, fmt.Errorf("feed candidate query has %d parameters, maximum is %d", len(args), postgresMaxParameters)
	}
	queryCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	var candidates []FeedCandidate
	if err := r.db.WithContext(queryCtx).Raw(query, args...).Scan(&candidates).Error; err != nil {
		return nil, fmt.Errorf("query feed candidates: %w", err)
	}
	if candidates == nil {
		candidates = []FeedCandidate{}
	}
	return candidates, nil
}

func (r *PostgresFeedRepository) GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, error) {
	type preferenceRow struct {
		Type  string `gorm:"column:tipo"`
		Value string `gorm:"column:spotify_id"`
	}
	var rows []preferenceRow
	queryCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	if err := r.db.WithContext(queryCtx).Raw(`
		SELECT UPPER(TRIM(tipo)) AS tipo, LOWER(TRIM(spotify_id)) AS spotify_id
		FROM preferencia_musical
		WHERE id_usuario = ? AND spotify_id IS NOT NULL AND TRIM(spotify_id) <> ''
	`, userID).Scan(&rows).Error; err != nil {
		return models.UserMusicPreferences{}, fmt.Errorf("query user music preferences: %w", err)
	}
	prefs := models.UserMusicPreferences{}
	for _, row := range rows {
		switch row.Type {
		case "ARTISTA", "ARTIST":
			prefs.Artists = append(prefs.Artists, row.Value)
		case "CANCION", "SONG", "TRACK":
			prefs.Songs = append(prefs.Songs, row.Value)
		case "GENERO", "GENRE":
			prefs.Genres = append(prefs.Genres, row.Value)
		}
	}
	return prefs, nil
}

func (r *PostgresFeedRepository) GetAuthorInteractionScores(ctx context.Context, userID string, authorIDs []string) (map[string]float64, error) {
	authors := uniqueStrings(authorIDs)
	scores := make(map[string]float64, len(authors))
	if len(authors) == 0 {
		return scores, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(authors)), ",")
	query := fmt.Sprintf(`
		SELECT activity.author_id, SUM(activity.score)::float8 AS score
		FROM (
			SELECT p.id_usuario AS author_id, 1.0 AS score
			FROM interaccion i JOIN publicacion p ON p.id_publicacion = i.id_publicacion
			WHERE i.id_usuario = ? AND p.id_usuario IN (%s)
				AND i.fecha_creacion >= NOW() - INTERVAL '30 days' AND LOWER(i.tipo) = 'like'
			UNION ALL
			SELECT p.id_usuario AS author_id, 2.0 AS score
			FROM comentario c JOIN publicacion p ON p.id_publicacion = c.id_publicacion
			WHERE c.id_usuario = ? AND p.id_usuario IN (%s)
				AND c.fecha_creacion >= NOW() - INTERVAL '30 days'
		) activity GROUP BY activity.author_id
	`, placeholders, placeholders)
	args := []any{userID}
	args = append(args, stringArgsToAny(authors)...)
	args = append(args, userID)
	args = append(args, stringArgsToAny(authors)...)
	queryCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var rows []struct {
		AuthorID string  `gorm:"column:author_id"`
		Score    float64 `gorm:"column:score"`
	}
	if err := r.db.WithContext(queryCtx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("query author interaction scores: %w", err)
	}
	for _, row := range rows {
		scores[row.AuthorID] = row.Score
	}
	return scores, nil
}

func (r *PostgresFeedRepository) GetPostsByIDs(ctx context.Context, userID string, postIDs []string) ([]Post, error) {
	if len(postIDs) == 0 {
		return []Post{}, nil
	}
	if len(postIDs) > maxFeedCandidates {
		return nil, fmt.Errorf("feed detail query has %d IDs, maximum is %d", len(postIDs), maxFeedCandidates)
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(postIDs)), ",")
	query := fmt.Sprintf(`
		SELECT p.id_publicacion AS id, p.id_usuario AS author_id, COALESCE(u.username, '') AS author_username, p.texto AS content,
			p.id_cancion AS music_id, p.url_multimedia AS url_multimedia, p.fecha_creacion AS created_at,
			COALESCE(song.titulo, '') AS song,
			COALESCE(song.spotify_id, '') AS spotify_track_id,
			COALESCE(song.artista_nombre, '') AS artist,
			COALESCE(l.likes_count, 0) AS likes_count,
			COALESCE(cm.comments_count, 0) AS comments_count,
			EXISTS (
				SELECT 1 FROM interaccion i
				WHERE i.id_publicacion = p.id_publicacion
					AND i.id_usuario = ?
					AND LOWER(i.tipo) = 'like'
			) AS is_liked
		FROM publicacion p
		JOIN usuario u ON u.id_usuario = p.id_usuario
		LEFT JOIN cancion song ON song.id_cancion = p.id_cancion
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS likes_count
			FROM interaccion WHERE LOWER(tipo) = 'like' GROUP BY id_publicacion
		) l ON l.id_publicacion = p.id_publicacion
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS comments_count
			FROM comentario GROUP BY id_publicacion
		) cm ON cm.id_publicacion = p.id_publicacion
		WHERE p.id_publicacion IN (%s)
			AND (
				p.id_usuario = ?
				OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad a
						WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
							AND (
								(a.id_usuario_1 = ? AND a.id_usuario_2 = p.id_usuario)
								OR (a.id_usuario_2 = ? AND a.id_usuario_1 = p.id_usuario)
							)
					)
				)
			)
			AND COALESCE(u.suspendido, FALSE) = FALSE
			AND NOT EXISTS (
				SELECT 1 FROM accion_moderacion am
				WHERE am.id_usuario_afectado = p.id_usuario
					AND UPPER(TRIM(am.tipo_accion)) IN ('BAN', 'SUSPENSION', 'INACTIVO', 'DESACTIVADO')
			)
			AND (
				(u.fecha_creacion IS NOT NULL AND u.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months')
				OR (u.fecha_ultimo_login IS NOT NULL AND u.fecha_ultimo_login >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months')
				OR EXISTS (
					SELECT 1 FROM publicacion active_post
					WHERE active_post.id_usuario = p.id_usuario
						AND active_post.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months'
				)
				OR EXISTS (
					SELECT 1 FROM interaccion active_interaction
					WHERE active_interaction.id_usuario = p.id_usuario
						AND active_interaction.fecha_creacion >= DATE_TRUNC('day', NOW()) - INTERVAL '6 months'
				)
				OR (
					u.fecha_creacion IS NULL
					AND u.fecha_ultimo_login IS NULL
					AND NOT EXISTS (SELECT 1 FROM publicacion old_post WHERE old_post.id_usuario = p.id_usuario)
					AND NOT EXISTS (SELECT 1 FROM interaccion old_interaction WHERE old_interaction.id_usuario = p.id_usuario)
				)
			)
	`, placeholders)

	args := make([]any, 0, len(postIDs)+4)
	args = append(args, userID)
	for _, postID := range postIDs {
		args = append(args, postID)
	}
	args = append(args, userID, userID, userID)
	if len(args) > postgresMaxParameters {
		return nil, fmt.Errorf("feed detail query has %d parameters, maximum is %d", len(args), postgresMaxParameters)
	}

	var posts []Post
	queryCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	if err := r.db.WithContext(queryCtx).Raw(query, args...).Scan(&posts).Error; err != nil {
		return nil, fmt.Errorf("query feed post details: %w", err)
	}
	if posts == nil {
		posts = []Post{}
	}
	return posts, nil
}

func (r *PostgresFeedRepository) ExcludeBlockedAuthors(ctx context.Context, userID string, authorIDs []string) ([]string, error) {
	uniqueIDs := uniqueStrings(authorIDs)
	if len(uniqueIDs) == 0 {
		return []string{}, nil
	}
	if len(uniqueIDs)*2+2 > postgresMaxParameters {
		return nil, errors.New("block fallback query exceeds PostgreSQL parameter limit")
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(uniqueIDs)), ",")
	query := fmt.Sprintf(`
		SELECT id_usuario_bloqueado AS author_id
		FROM bloqueo
		WHERE id_usuario_bloqueador = ? AND id_usuario_bloqueado IN (%s)
		UNION
		SELECT id_usuario_bloqueador AS author_id
		FROM bloqueo
		WHERE id_usuario_bloqueado = ? AND id_usuario_bloqueador IN (%s)
	`, placeholders, placeholders)
	args := make([]any, 0, len(uniqueIDs)*2+2)
	args = append(args, userID)
	args = append(args, stringArgsToAny(uniqueIDs)...)
	args = append(args, userID)
	args = append(args, stringArgsToAny(uniqueIDs)...)

	queryCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var blockedIDs []string
	if err := r.db.WithContext(queryCtx).Raw(query, args...).Scan(&blockedIDs).Error; err != nil {
		return nil, fmt.Errorf("query blocked feed authors: %w", err)
	}
	blockedSet := make(map[string]struct{}, len(blockedIDs))
	for _, id := range blockedIDs {
		blockedSet[id] = struct{}{}
	}
	allowed := make([]string, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		if _, blocked := blockedSet[id]; !blocked {
			allowed = append(allowed, id)
		}
	}
	return allowed, nil
}

func stringArgsToAny(values []string) []any {
	args := make([]any, len(values))
	for index, value := range values {
		args[index] = value
	}
	return args
}

func uniqueStrings(values []string) []string {
	unique := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}
