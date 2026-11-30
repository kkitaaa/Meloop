package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/meloop/music-service/models"
)

var ErrSongNotFound = errors.New("canción no encontrada")

type MusicRepository interface {
	SearchSongs(ctx context.Context, filters models.SongSearchFilters) (*models.SongSearchPage, error)
	GetSongDetail(ctx context.Context, songIDOrSpotifyID string, requesterID string, postsLimit int) (*models.SongDetail, error)
	UpsertSong(ctx context.Context, req models.CreateSongRequest) (*models.Song, error)
}

type PostgresMusicRepository struct {
	db *sql.DB
}

func NewPostgresMusicRepository(db *sql.DB) *PostgresMusicRepository {
	return &PostgresMusicRepository{db: db}
}

func escapeLikePattern(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

// SearchSongs busca canciones en CANCION por título, artista o spotify_id,
// contabilizando únicamente las publicaciones visibles y no bloqueadas para requesterID.
func (r *PostgresMusicRepository) SearchSongs(ctx context.Context, filters models.SongSearchFilters) (*models.SongSearchPage, error) {
	trimmedQuery := strings.TrimSpace(filters.Query)
	trimmedArtist := strings.TrimSpace(filters.Artist)
	trimmedSpotifyID := strings.TrimSpace(filters.SpotifyID)
	requesterID := strings.TrimSpace(filters.RequesterID)

	if trimmedQuery == "" && trimmedArtist == "" && trimmedSpotifyID == "" {
		return &models.SongSearchPage{
			Items:  []models.Song{},
			Limit:  filters.Limit,
			Offset: filters.Offset,
			Total:  0,
		}, nil
	}

	buildWhere := func(addArg func(any) string) string {
		var conditions []string
		if trimmedQuery != "" {
			qArg := addArg("%" + escapeLikePattern(trimmedQuery) + "%")
			conditions = append(conditions, fmt.Sprintf(`(
				COALESCE(c.titulo, '') ILIKE %s ESCAPE '\'
				OR COALESCE(c.artista_nombre, '') ILIKE %s ESCAPE '\'
				OR COALESCE(c.spotify_id, '') ILIKE %s ESCAPE '\'
				OR c.id_cancion ILIKE %s ESCAPE '\'
			)`, qArg, qArg, qArg, qArg))
		}
		if trimmedArtist != "" {
			artistArg := addArg("%" + escapeLikePattern(trimmedArtist) + "%")
			conditions = append(conditions, fmt.Sprintf("COALESCE(c.artista_nombre, '') ILIKE %s ESCAPE '\\'", artistArg))
		}
		if trimmedSpotifyID != "" {
			spotifyArg := addArg(trimmedSpotifyID)
			conditions = append(conditions, fmt.Sprintf("c.spotify_id = %s", spotifyArg))
		}
		return strings.Join(conditions, " AND ")
	}

	var countArgs []any
	countWhere := buildWhere(func(val any) string {
		countArgs = append(countArgs, val)
		return fmt.Sprintf("$%d", len(countArgs))
	})

	countQuery := fmt.Sprintf(`
		SELECT COUNT(1)
		FROM cancion c
		WHERE %s
	`, countWhere)

	var total int
	if err := r.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, fmt.Errorf("error contando canciones: %w", err)
	}

	args := []any{requesterID}
	nextArg := func(val any) string {
		args = append(args, val)
		return fmt.Sprintf("$%d", len(args))
	}

	whereClause := buildWhere(nextArg)
	limitArg := nextArg(filters.Limit)
	offsetArg := nextArg(filters.Offset)

	query := fmt.Sprintf(`
		SELECT
			c.id_cancion,
			c.spotify_id,
			c.titulo,
			c.artista_nombre,
			COALESCE(vp.posts_count, 0) AS posts_count
		FROM cancion c
		LEFT JOIN (
			SELECT p.id_cancion, COUNT(p.id_publicacion) AS posts_count
			FROM publicacion p
			LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
			WHERE p.id_cancion IS NOT NULL
			  AND (
				($1 <> '' AND p.id_usuario = $1)
				OR UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'PUBLICO'
				OR (
					$1 <> ''
					AND UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'AMIGOS'
					AND p.id_usuario IN (
						SELECT id_usuario_2 FROM amistad WHERE id_usuario_1 = $1 AND UPPER(estado) = 'ACEPTADA'
						UNION
						SELECT id_usuario_1 FROM amistad WHERE id_usuario_2 = $1 AND UPPER(estado) = 'ACEPTADA'
					)
				)
			  )
			  AND (
				$1 = ''
				OR NOT EXISTS (
					SELECT 1 FROM bloqueo b
					WHERE (b.id_usuario_bloqueador = $1 AND b.id_usuario_bloqueado = p.id_usuario)
					   OR (b.id_usuario_bloqueado = $1 AND b.id_usuario_bloqueador = p.id_usuario)
				)
			  )
			GROUP BY p.id_cancion
		) vp ON vp.id_cancion = c.id_cancion
		WHERE %s
		ORDER BY posts_count DESC, COALESCE(c.titulo, '') ASC
		LIMIT %s OFFSET %s
	`, whereClause, limitArg, offsetArg)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("error buscando canciones: %w", err)
	}
	defer rows.Close()

	items := []models.Song{}
	for rows.Next() {
		var s models.Song
		var spotifyID, title, artist sql.NullString
		if err := rows.Scan(&s.ID, &spotifyID, &title, &artist, &s.PostsCount); err != nil {
			return nil, err
		}
		if spotifyID.Valid {
			v := spotifyID.String
			s.SpotifyID = &v
		}
		if title.Valid {
			v := title.String
			s.Title = &v
		}
		if artist.Valid {
			v := artist.String
			s.ArtistName = &v
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &models.SongSearchPage{
		Items:  items,
		Limit:  filters.Limit,
		Offset: filters.Offset,
		Total:  total,
	}, nil
}

// GetSongDetail obtiene una canción por id_cancion o spotify_id junto con sus publicaciones visibles asociadas
func (r *PostgresMusicRepository) GetSongDetail(ctx context.Context, songIDOrSpotifyID string, requesterID string, postsLimit int) (*models.SongDetail, error) {
	songQuery := `
		SELECT id_cancion, spotify_id, titulo, artista_nombre
		FROM cancion
		WHERE id_cancion = $1 OR spotify_id = $1
		LIMIT 1
	`
	var detail models.SongDetail
	var spotifyID, title, artist sql.NullString
	err := r.db.QueryRowContext(ctx, songQuery, songIDOrSpotifyID).Scan(
		&detail.ID,
		&spotifyID,
		&title,
		&artist,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSongNotFound
		}
		return nil, fmt.Errorf("error consultando canción: %w", err)
	}
	if spotifyID.Valid {
		v := spotifyID.String
		detail.SpotifyID = &v
	}
	if title.Valid {
		v := title.String
		detail.Title = &v
	}
	if artist.Valid {
		v := artist.String
		detail.ArtistName = &v
	}

	postsQuery := `
		SELECT
			p.id_publicacion,
			p.id_usuario,
			u.username,
			COALESCE(p.texto, ''),
			p.url_multimedia,
			p.fecha_creacion,
			COALESCE(l.likes_count, 0)
		FROM publicacion p
		JOIN usuario u ON u.id_usuario = p.id_usuario
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE LOWER(tipo) = 'like'
			GROUP BY id_publicacion
		) l ON l.id_publicacion = p.id_publicacion
		WHERE p.id_cancion = $1
		  AND (
			($2 <> '' AND p.id_usuario = $2)
			OR UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'PUBLICO'
			OR (
				$2 <> ''
				AND UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'AMIGOS'
				AND p.id_usuario IN (
					SELECT id_usuario_2 FROM amistad WHERE id_usuario_1 = $2 AND UPPER(estado) = 'ACEPTADA'
					UNION
					SELECT id_usuario_1 FROM amistad WHERE id_usuario_2 = $2 AND UPPER(estado) = 'ACEPTADA'
				)
			)
		  )
		  AND (
			$2 = ''
			OR NOT EXISTS (
				SELECT 1 FROM bloqueo b
				WHERE (b.id_usuario_bloqueador = $2 AND b.id_usuario_bloqueado = p.id_usuario)
				   OR (b.id_usuario_bloqueado = $2 AND b.id_usuario_bloqueador = p.id_usuario)
			)
		  )
		ORDER BY p.fecha_creacion DESC
		LIMIT $3
	`

	rows, err := r.db.QueryContext(ctx, postsQuery, detail.ID, strings.TrimSpace(requesterID), postsLimit)
	if err != nil {
		return nil, fmt.Errorf("error consultando publicaciones asociadas a la canción: %w", err)
	}
	defer rows.Close()

	posts := []models.AssociatedPost{}
	for rows.Next() {
		var p models.AssociatedPost
		var media sql.NullString
		if err := rows.Scan(
			&p.ID,
			&p.AuthorID,
			&p.AuthorUsername,
			&p.Content,
			&media,
			&p.CreatedAt,
			&p.LikesCount,
		); err != nil {
			return nil, err
		}
		if media.Valid {
			v := media.String
			p.UrlMultimedia = &v
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	detail.AssociatedPosts = posts
	detail.PostsCount = len(posts)
	return &detail, nil
}

// UpsertSong registra o actualiza una canción en la tabla CANCION
func (r *PostgresMusicRepository) UpsertSong(ctx context.Context, req models.CreateSongRequest) (*models.Song, error) {
	id := strings.TrimSpace(req.ID)
	spotifyID := strings.TrimSpace(req.SpotifyID)
	title := strings.TrimSpace(req.Title)
	artist := strings.TrimSpace(req.ArtistName)

	if id == "" && spotifyID != "" {
		var existingID string
		err := r.db.QueryRowContext(ctx, `SELECT id_cancion FROM cancion WHERE spotify_id = $1 LIMIT 1`, spotifyID).Scan(&existingID)
		if err == nil && existingID != "" {
			id = existingID
		}
	}
	if id == "" {
		id = uuid.NewString()
	}

	var spotifyVal any
	if spotifyID != "" {
		spotifyVal = spotifyID
	}

	query := `
		INSERT INTO cancion (id_cancion, spotify_id, titulo, artista_nombre)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id_cancion) DO UPDATE
		SET spotify_id = COALESCE(EXCLUDED.spotify_id, cancion.spotify_id),
		    titulo = EXCLUDED.titulo,
		    artista_nombre = EXCLUDED.artista_nombre
		RETURNING id_cancion, spotify_id, titulo, artista_nombre
	`

	var song models.Song
	var outSpotify, outTitle, outArtist sql.NullString
	if err := r.db.QueryRowContext(ctx, query, id, spotifyVal, title, artist).Scan(
		&song.ID, &outSpotify, &outTitle, &outArtist,
	); err != nil {
		return nil, fmt.Errorf("error guardando canción: %w", err)
	}
	if outSpotify.Valid {
		v := outSpotify.String
		song.SpotifyID = &v
	}
	if outTitle.Valid {
		v := outTitle.String
		song.Title = &v
	}
	if outArtist.Valid {
		v := outArtist.String
		song.ArtistName = &v
	}
	return &song, nil
}
