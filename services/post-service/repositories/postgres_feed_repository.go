package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"gorm.io/gorm"
)

const socialAffinityWindow = 30 * 24 * time.Hour

type FeedRepository interface {
	GetMainFeed(userID string, limit, offset int) ([]models.FeedPost, error)
	GetCandidatePosts(ctx context.Context, userID string, candidateLimit int) ([]models.FeedPost, error)
	GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, error)
	GetAuthorInteractionScores(ctx context.Context, userID string, authorIDs []string) (map[string]float64, error)
}

type PostgresFeedRepository struct {
	db              *gorm.DB
	musicServiceURL string
	httpClient      *http.Client
}

func NewPostgresFeedRepository(db *gorm.DB) *PostgresFeedRepository {
	return &PostgresFeedRepository{
		db: db,
		httpClient: &http.Client{
			Timeout: 300 * time.Millisecond,
		},
	}
}

func (r *PostgresFeedRepository) SetMusicServiceURL(baseURL string) {
	r.musicServiceURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

const baseFeedSelectSQL = `
	SELECT DISTINCT ON (p.fecha_creacion, p.id_publicacion)
		p.id_publicacion AS id,
		COALESCE(p.texto, '') AS content,
		COALESCE(p.url_multimedia, '') AS media_url,
		p.id_cancion AS music_id,
		COALESCE(c.titulo, '') AS song_title,
		COALESCE(c.artista_nombre, '') AS song_artist,
		'' AS song_genre,
		COALESCE(c.spotify_id, '') AS song_spotify_id,
		p.fecha_creacion AS created_at,
		u.id_usuario AS author_id,
		u.username AS author_username,
		'' AS author_avatar,
		COALESCE(l.likes_count, 0) AS likes_count,
		EXISTS (
			SELECT 1 FROM INTERACCION il
			WHERE il.id_publicacion = p.id_publicacion
				AND il.id_usuario = ?
				AND LOWER(il.tipo) = 'like'
		) AS is_liked,
		COALESCE(cm.comments_count, 0) AS comments_count
	FROM PUBLICACION p
	JOIN USUARIO u ON p.id_usuario = u.id_usuario
	LEFT JOIN CANCION c ON p.id_cancion = c.id_cancion
	LEFT JOIN CONFIGURACION_PRIVACIDAD privacy
		ON privacy.id_usuario = p.id_usuario
	LEFT JOIN (
		SELECT id_publicacion, COUNT(*) AS likes_count
		FROM INTERACCION
		WHERE LOWER(tipo) = 'like'
		GROUP BY id_publicacion
	) l ON p.id_publicacion = l.id_publicacion
	LEFT JOIN (
		SELECT id_publicacion, COUNT(*) AS comments_count
		FROM COMENTARIO
		GROUP BY id_publicacion
	) cm ON p.id_publicacion = cm.id_publicacion
	WHERE (
		p.id_usuario = ?
		OR (
			p.id_usuario IN (
				SELECT id_usuario_2 FROM AMISTAD
				WHERE id_usuario_1 = ?
					AND UPPER(estado) = 'ACEPTADA'
				UNION
				SELECT id_usuario_1 FROM AMISTAD
				WHERE id_usuario_2 = ?
					AND UPPER(estado) = 'ACEPTADA'
			)
			AND UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'AMIGOS'
		)
		OR UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'PUBLICO'
	)
	AND NOT EXISTS (
		SELECT 1 FROM BLOQUEO b
		WHERE (
			b.id_usuario_bloqueador = ?
			AND b.id_usuario_bloqueado = p.id_usuario
		) OR (
			b.id_usuario_bloqueado = ?
			AND b.id_usuario_bloqueador = p.id_usuario
		)
	)
	ORDER BY p.fecha_creacion DESC, p.id_publicacion DESC
	LIMIT ? OFFSET ?
`

// GetMainFeed retorna el feed paginado en orden puramente cronológico (?mode=recent).
func (r *PostgresFeedRepository) GetMainFeed(userID string, limit, offset int) ([]models.FeedPost, error) {
	var feed []models.FeedPost

	err := r.db.Raw(
		baseFeedSelectSQL,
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

// GetCandidatePosts obtiene el lote de publicaciones candidatas visibles para calcular el ranking RF-26.
func (r *PostgresFeedRepository) GetCandidatePosts(ctx context.Context, userID string, candidateLimit int) ([]models.FeedPost, error) {
	if candidateLimit <= 0 {
		candidateLimit = 200
	}

	var candidates []models.FeedPost
	err := r.db.WithContext(ctx).Raw(
		baseFeedSelectSQL,
		userID,
		userID,
		userID,
		userID,
		userID,
		userID,
		candidateLimit,
		0,
	).Scan(&candidates).Error
	if err != nil {
		return nil, err
	}

	return candidates, nil
}

// GetUserMusicPreferences consulta preferencias musicales desde music-service con respaldo en Supabase (PREFERENCIA_MUSICAL).
func (r *PostgresFeedRepository) GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, error) {
	if r.musicServiceURL != "" && r.httpClient != nil {
		if prefs, ok := r.fetchPreferencesFromMusicService(ctx, userID); ok {
			return prefs, nil
		}
	}

	type prefRow struct {
		Tipo      string `gorm:"column:tipo"`
		SpotifyID string `gorm:"column:spotify_id"`
	}

	var rows []prefRow
	err := r.db.WithContext(ctx).Raw(`
		SELECT UPPER(TRIM(COALESCE(tipo, ''))) AS tipo,
		       TRIM(COALESCE(spotify_id, '')) AS spotify_id
		FROM PREFERENCIA_MUSICAL
		WHERE id_usuario = ?
		  AND spotify_id IS NOT NULL
		  AND TRIM(spotify_id) <> ''
	`, userID).Scan(&rows).Error
	if err != nil {
		return models.UserMusicPreferences{}, fmt.Errorf("consultar preferencias musicales en Supabase: %w", err)
	}

	var prefs models.UserMusicPreferences
	for _, row := range rows {
		switch row.Tipo {
		case "GENERO", "GENRE":
			prefs.Genres = append(prefs.Genres, row.SpotifyID)
		case "ARTISTA", "ARTIST":
			prefs.Artists = append(prefs.Artists, row.SpotifyID)
		case "CANCION", "SONG", "TRACK":
			prefs.Songs = append(prefs.Songs, row.SpotifyID)
		}
	}

	return prefs, nil
}

func (r *PostgresFeedRepository) fetchPreferencesFromMusicService(ctx context.Context, userID string) (models.UserMusicPreferences, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()

	endpoint := fmt.Sprintf("%s/api/v1/users/%s/preferences", r.musicServiceURL, userID)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return models.UserMusicPreferences{}, false
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return models.UserMusicPreferences{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return models.UserMusicPreferences{}, false
	}

	var prefs models.UserMusicPreferences
	if err := json.NewDecoder(resp.Body).Decode(&prefs); err != nil {
		return models.UserMusicPreferences{}, false
	}
	return prefs, true
}

// GetAuthorInteractionScores mide cuánto interactúa el usuario con cada autor candidato (likes + 2*comentarios recientes).
func (r *PostgresFeedRepository) GetAuthorInteractionScores(ctx context.Context, userID string, authorIDs []string) (map[string]float64, error) {
	scores := make(map[string]float64, len(authorIDs))
	if len(authorIDs) == 0 {
		return scores, nil
	}

	cutoff := time.Now().UTC().Add(-socialAffinityWindow)

	type authorCountRow struct {
		AuthorID string  `gorm:"column:author_id"`
		Weight   float64 `gorm:"column:weight"`
	}

	var likeRows []authorCountRow
	err := r.db.WithContext(ctx).Raw(`
		SELECT p.id_usuario AS author_id, COUNT(*)::float8 AS weight
		FROM INTERACCION i
		JOIN PUBLICACION p ON p.id_publicacion = i.id_publicacion
		WHERE i.id_usuario = ?
		  AND LOWER(i.tipo) = 'like'
		  AND i.fecha_creacion >= ?
		  AND p.id_usuario IN ?
		  AND p.id_usuario <> ?
		GROUP BY p.id_usuario
	`, userID, cutoff, authorIDs, userID).Scan(&likeRows).Error
	if err != nil {
		return nil, fmt.Errorf("consultar afinidad social de likes: %w", err)
	}
	for _, row := range likeRows {
		scores[row.AuthorID] += row.Weight
	}

	if r.db.Migrator().HasTable("comentario") {
		var commentRows []authorCountRow
		err = r.db.WithContext(ctx).Raw(`
			SELECT p.id_usuario AS author_id, (COUNT(*) * 2.0)::float8 AS weight
			FROM COMENTARIO c
			JOIN PUBLICACION p ON p.id_publicacion = c.id_publicacion
			WHERE c.id_usuario = ?
			  AND c.fecha_creacion >= ?
			  AND p.id_usuario IN ?
			  AND p.id_usuario <> ?
			GROUP BY p.id_usuario
		`, userID, cutoff, authorIDs, userID).Scan(&commentRows).Error
		if err != nil {
			return nil, fmt.Errorf("consultar afinidad social de comentarios: %w", err)
		}
		for _, row := range commentRows {
			scores[row.AuthorID] += row.Weight
		}
	}

	return scores, nil
}
