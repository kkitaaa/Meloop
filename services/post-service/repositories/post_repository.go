package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"github.com/meloop/services/common/outbox"
)

var (
	ErrPostNotFound               = errors.New("publicación no encontrada")
	ErrUnauthorized               = errors.New("no tienes permisos para modificar esta publicación")
	ErrPostNotOwned               = ErrUnauthorized
	ErrPostNotFoundOrUnauthorized = errors.New("publicación no encontrada o no tienes permisos de autor")
	ErrAlreadyLiked               = errors.New("el usuario ya dio me gusta a esta publicación")
	ErrSavedPostNotFound          = errors.New("publicación no encontrada en guardados")
	ErrEditWindowExpired          = errors.New("el plazo de 24 horas para editar la publicación expiró")
)

// SongSummary representa los metadatos musicales asociados a una publicación (CU-10)
type SongSummary struct {
	ID         string  `json:"id"`
	SpotifyID  *string `json:"spotify_id,omitempty"`
	Title      *string `json:"title,omitempty"`
	ArtistName *string `json:"artist_name,omitempty"`
}

// Post representa una publicación basada estrictamente en el MER
type Post struct {
	ID             string       `json:"id"`
	AuthorID       string       `json:"author_id"`
	AuthorName     string       `json:"author_name"`
	AuthorUsername string       `json:"author_username,omitempty"`
	Content        string       `json:"content"`
	MusicID        *string      `json:"music_id,omitempty"`
	Music          *SongSummary `json:"music,omitempty"`
	SongTitle      string       `json:"song,omitempty"`
	SongSpotifyID  string       `json:"spotify_track_id,omitempty"`
	SongArtist     string       `json:"artist,omitempty"`
	UrlMultimedia  *string      `json:"url_multimedia,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	LikesCount     int          `json:"likes_count"`
	IsLiked        bool         `json:"is_liked"`
	CommentsCount  int          `json:"comments_count"`
}

// PostSearchFilters encapsula los criterios de búsqueda de publicaciones y música (RF-50, CU-10)
type PostSearchFilters struct {
	Query       string
	Category    string
	MusicID     string
	AuthorID    string
	RequesterID string
	Limit       int
	Offset      int
}

// CreatePostParams agrupa los datos validados para insertar en una transacción
type CreatePostParams struct {
	AuthorID      string
	Content       string
	UrlMultimedia *string
	Music         *models.MusicReference
}

// PostRepository define el contrato de persistencia de publicaciones
type PostRepository interface {
	CreatePost(ctx context.Context, params CreatePostParams) (*Post, error)
	UpdatePost(ctx context.Context, postID string, authorID string, newContent string) error
	DeletePost(ctx context.Context, postID string, authorID string) (string, error)
	GetPostByID(ctx context.Context, postID string, requesterID string) (*Post, error)
	GetPostByIDExcluding(ctx context.Context, postID, requesterID string, excludedAuthorIDs []string) (*Post, error)
	GetPostAuthorID(ctx context.Context, postID string) (string, error)
	GetPostsByAuthor(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]Post, error)
	GetPostsByAuthorExcluding(ctx context.Context, authorID, requesterID string, limit, offset int, excludedAuthorIDs []string) ([]Post, error)
	SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]Post, error)
	SearchPostsWithFilters(ctx context.Context, filters PostSearchFilters) ([]Post, error)
	SavePost(ctx context.Context, userID, postID string) error
	UnsavePost(ctx context.Context, userID, postID string) error
	ListSavedPostAuthorIDs(ctx context.Context, userID string) ([]string, error)
	GetSavedPosts(ctx context.Context, userID string, excludedAuthorIDs []string, limit, offset int) ([]Post, error)
	AddLike(ctx context.Context, postID string, userID string) error
	RemoveLike(ctx context.Context, postID string, userID string) error
}

// SQLPostRepository maneja la persistencia de las publicaciones
type SQLPostRepository struct {
	db *sql.DB
}

// NewPostRepository crea una nueva instancia del repositorio y asegura la restricción única en cancion(spotify_id)
func NewPostRepository(db *sql.DB) *SQLPostRepository {
	repo := &SQLPostRepository{db: db}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := repo.ensureUniqueMusicIndex(ctx); err != nil {
			log.Printf("Advertencia: no se pudo asegurar índice único en cancion(spotify_id): %v", err)
		}
	}
	return repo
}

func (r *SQLPostRepository) ensureUniqueMusicIndex(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `
		CREATE UNIQUE INDEX IF NOT EXISTS ux_cancion_spotify_id
		ON cancion (spotify_id)
		WHERE spotify_id IS NOT NULL
	`)
	return err
}

// resolveOrInsertSong resuelve de forma atómica y concurrente una referencia musical usando ON CONFLICT (spotify_id)
func resolveOrInsertSong(ctx context.Context, tx *sql.Tx, music *models.MusicReference) (string, error) {
	refID := strings.TrimSpace(music.ReferenceID)

	// Si el cliente envió directamente un id_cancion ya existente, reutilizarlo
	var existingByPK string
	err := tx.QueryRowContext(ctx, `SELECT id_cancion FROM cancion WHERE id_cancion = $1`, refID).Scan(&existingByPK)
	if err == nil {
		return existingByPK, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("error consultando canción por id: %w", err)
	}

	newCancionID := uuid.NewString()
	titulo := strings.TrimSpace(music.Title)
	if titulo == "" {
		titulo = refID
	}
	artista := "Artista Meloop"

	var resolvedID string
	upsertSongQuery := `
		INSERT INTO cancion (id_cancion, spotify_id, titulo, artista_nombre)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (spotify_id) WHERE spotify_id IS NOT NULL
		DO UPDATE SET spotify_id = EXCLUDED.spotify_id
		RETURNING id_cancion
	`
	if err := tx.QueryRowContext(ctx, upsertSongQuery, newCancionID, refID, titulo, artista).Scan(&resolvedID); err != nil {
		return "", fmt.Errorf("error registrando referencia musical: %w", err)
	}

	return resolvedID, nil
}

// CreatePost inserta la publicación (y su referencia en cancion si aplica) dentro de una transacción SQL (RF-16)
func (r *SQLPostRepository) CreatePost(ctx context.Context, params CreatePostParams) (*Post, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("error iniciando transacción: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	var resolvedCancionID *string
	if params.Music != nil && strings.TrimSpace(params.Music.ReferenceID) != "" {
		songID, err := resolveOrInsertSong(ctx, tx, params.Music)
		if err != nil {
			return nil, err
		}
		resolvedCancionID = &songID
	}

	newPostID := uuid.NewString()
	insertPostQuery := `
		INSERT INTO publicacion (id_publicacion, id_usuario, id_cancion, texto, url_multimedia, fecha_creacion)
		VALUES ($1, $2, $3, $4, $5, NOW())
		RETURNING id_publicacion, id_usuario, id_cancion, texto, url_multimedia, fecha_creacion
	`

	var post Post
	err = tx.QueryRowContext(
		ctx,
		insertPostQuery,
		newPostID,
		params.AuthorID,
		resolvedCancionID,
		params.Content,
		params.UrlMultimedia,
	).Scan(
		&post.ID,
		&post.AuthorID,
		&post.MusicID,
		&post.Content,
		&post.UrlMultimedia,
		&post.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("error insertando publicación: %w", err)
	}

	eventID := uuid.NewString()
	payload, err := json.Marshal(struct {
		EventID   string `json:"event_id"`
		UserID    string `json:"user_id"`
		PostID    string `json:"post_id"`
		CreatedAt string `json:"fecha"`
	}{eventID, params.AuthorID, post.ID, post.CreatedAt.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil, fmt.Errorf("marshal post.created outbox event: %w", err)
	}
	if err := insertSQLOutbox(ctx, tx, "post.created", eventID, payload); err != nil {
		return nil, fmt.Errorf("insert post.created outbox event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("error confirmando transacción: %w", err)
	}
	tx = nil

	return &post, nil
}

// classifyOwnershipFailure determina si 0 filas afectadas se debe a post inexistente (404) o sin permisos (403)
func (r *SQLPostRepository) classifyOwnershipFailure(ctx context.Context, postID string) error {
	var ownerID string
	query := `SELECT id_usuario FROM publicacion WHERE id_publicacion = $1`

	err := r.db.QueryRowContext(ctx, query, postID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPostNotFound
		}
		return fmt.Errorf("error al verificar publicación: %w", err)
	}

	return ErrUnauthorized
}

// UpdatePost modifica el contenido de una publicación de forma atómica (RF-17)
func (r *SQLPostRepository) UpdatePost(ctx context.Context, postID string, authorID string, newContent string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar actualización de publicación: %w", err)
	}
	defer tx.Rollback()

	var ownerID string
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT id_usuario, fecha_creacion FROM publicacion WHERE id_publicacion = $1 FOR UPDATE`, postID).Scan(&ownerID, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPostNotFound
	}
	if err != nil {
		return fmt.Errorf("consultar publicación para actualizar: %w", err)
	}
	if ownerID != authorID {
		return ErrUnauthorized
	}
	if time.Since(createdAt) > 24*time.Hour {
		return ErrEditWindowExpired
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publicacion SET texto = $1 WHERE id_publicacion = $2`, newContent, postID); err != nil {
		return fmt.Errorf("error al actualizar la publicación: %w", err)
	}
	return tx.Commit()
}

// DeletePost elimina atómicamente una publicación y retorna su url_multimedia para limpieza en MinIO (RF-18)
func (r *SQLPostRepository) DeletePost(ctx context.Context, postID string, authorID string) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("iniciar eliminación de publicación: %w", err)
	}
	defer tx.Rollback()

	query := `
		DELETE FROM publicacion 
		WHERE id_publicacion = $1 AND id_usuario = $2
		RETURNING COALESCE(url_multimedia, '')
	`

	var mediaURL string
	err = tx.QueryRowContext(ctx, query, postID, authorID).Scan(&mediaURL)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = tx.Rollback()
			return "", r.classifyOwnershipFailure(ctx, postID)
		}
		return "", fmt.Errorf("error al eliminar la publicación: %w", err)
	}
	if mediaURL != "" {
		payload, marshalErr := json.Marshal(struct {
			PostID   string `json:"post_id"`
			OwnerID  string `json:"owner_id"`
			MediaURL string `json:"media_url"`
		}{PostID: postID, OwnerID: authorID, MediaURL: mediaURL})
		if marshalErr != nil {
			return "", fmt.Errorf("serializar tarea de limpieza multimedia: %w", marshalErr)
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO event_outbox (id_evento, productor, routing_key, payload, proximo_intento)
			VALUES ($1, 'post-media-cleanup', 'post.media.cleanup', $2::jsonb, NOW())`, uuid.NewString(), payload); err != nil {
			return "", fmt.Errorf("encolar limpieza multimedia: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("confirmar eliminación de publicación: %w", err)
	}

	return mediaURL, nil
}

func (r *SQLPostRepository) ListPendingMediaCleanup(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id_evento, routing_key, payload, fecha_creacion, intentos, proximo_intento, COALESCE(ultimo_error, '')
		FROM event_outbox
		WHERE productor = 'post-media-cleanup' AND fecha_publicacion IS NULL AND proximo_intento <= NOW()
		ORDER BY fecha_creacion ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]models.OutboxEvent, 0)
	for rows.Next() {
		var event models.OutboxEvent
		if err := rows.Scan(&event.EventID, &event.RoutingKey, &event.Payload, &event.CreatedAt, &event.Attempts, &event.NextAttemptAt, &event.LastError); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *SQLPostRepository) MarkMediaCleanupComplete(ctx context.Context, eventID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE event_outbox SET fecha_publicacion = NOW(), ultimo_error = ''
		WHERE productor = 'post-media-cleanup' AND id_evento = $1 AND fecha_publicacion IS NULL`, eventID)
	return err
}

func (r *SQLPostRepository) MarkMediaCleanupRejected(ctx context.Context, eventID string, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	_, err := r.db.ExecContext(ctx, `UPDATE event_outbox SET fecha_publicacion = NOW(), ultimo_error = $1
		WHERE productor = 'post-media-cleanup' AND id_evento = $2 AND fecha_publicacion IS NULL`, message, eventID)
	return err
}

func (r *SQLPostRepository) RecordMediaCleanupFailure(ctx context.Context, eventID string, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT intentos FROM event_outbox
		WHERE productor = 'post-media-cleanup' AND id_evento = $1 AND fecha_publicacion IS NULL FOR UPDATE`, eventID).Scan(&attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE event_outbox SET intentos = $1, proximo_intento = $2, ultimo_error = $3
		WHERE productor = 'post-media-cleanup' AND id_evento = $4`, attempts+1, time.Now().UTC().Add(outbox.RetryDelay(attempts)), message, eventID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLPostRepository) classifyPostMutation(ctx context.Context, postID string) error {
	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM publicacion WHERE id_publicacion = $1)`, postID).Scan(&exists); err != nil {
		return fmt.Errorf("error al verificar la publicación: %w", err)
	}
	if !exists {
		return ErrPostNotFound
	}
	return ErrPostNotOwned
}

// GetPostByID obtiene un post por su ID
func (r *SQLPostRepository) GetPostByID(ctx context.Context, postID string, requesterID string) (*Post, error) {
	return r.GetPostByIDExcluding(ctx, postID, requesterID, nil)
}

func (r *SQLPostRepository) GetPostByIDExcluding(ctx context.Context, postID, requesterID string, excludedAuthorIDs []string) (*Post, error) {
	query := `
		SELECT p.id_publicacion, p.id_usuario, p.texto, p.id_cancion, p.url_multimedia, p.fecha_creacion,
			COALESCE(l.likes_count, 0),
			EXISTS (
				SELECT 1 FROM interaccion i
				WHERE i.id_publicacion = p.id_publicacion
					AND i.id_usuario = $2
					AND i.tipo = 'like'
			)
		FROM publicacion p
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE tipo = 'like'
			GROUP BY id_publicacion
		) l ON p.id_publicacion = l.id_publicacion
		WHERE p.id_publicacion = $1
			AND p.id_usuario::text <> ALL($3::text[])
			AND (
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
	`
	row := r.db.QueryRowContext(ctx, query, postID, requesterID, postgresTextArray(excludedAuthorIDs))

	var post Post
	err := row.Scan(
		&post.ID,
		&post.AuthorID,
		&post.Content,
		&post.MusicID,
		&post.UrlMultimedia,
		&post.CreatedAt,
		&post.LikesCount,
		&post.IsLiked,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPostNotFound
		}
		return nil, fmt.Errorf("error al obtener post: %w", err)
	}

	return &post, nil
}

// GetPostsByAuthor obtiene los posts de un perfil con paginación
func (r *SQLPostRepository) GetPostsByAuthor(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]Post, error) {
	return r.GetPostsByAuthorExcluding(ctx, authorID, requesterID, limit, offset, nil)
}

func (r *SQLPostRepository) GetPostsByAuthorExcluding(ctx context.Context, authorID, requesterID string, limit, offset int, excludedAuthorIDs []string) ([]Post, error) {
	query := `
		SELECT p.id_publicacion, p.id_usuario, p.texto, p.id_cancion, p.url_multimedia, p.fecha_creacion,
			COALESCE(l.likes_count, 0),
			EXISTS (
				SELECT 1 FROM interaccion i
				WHERE i.id_publicacion = p.id_publicacion
					AND i.id_usuario = $2
					AND i.tipo = 'like'
			)
		FROM publicacion p
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE tipo = 'like'
			GROUP BY id_publicacion
		) l ON p.id_publicacion = l.id_publicacion
		WHERE p.id_usuario = $1
			AND p.id_usuario::text <> ALL($5::text[])
		ORDER BY p.fecha_creacion DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.db.QueryContext(ctx, query, authorID, requesterID, limit, offset, postgresTextArray(excludedAuthorIDs))
	if err != nil {
		return nil, fmt.Errorf("error al consultar posts por autor: %w", err)
	}
	defer rows.Close()

	var posts []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(
			&p.ID,
			&p.AuthorID,
			&p.Content,
			&p.MusicID,
			&p.UrlMultimedia,
			&p.CreatedAt,
			&p.LikesCount,
			&p.IsLiked,
		); err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}

	if posts == nil {
		posts = []Post{}
	}
	return posts, nil
}

// SearchPosts busca posts por texto o canción respetando bloqueos y privacidad
func (r *SQLPostRepository) SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]Post, error) {
	return r.SearchPostsWithFilters(ctx, PostSearchFilters{
		Query:       searchTerm,
		RequesterID: requesterID,
		Limit:       limit,
		Offset:      offset,
	})
}

// SearchPostsWithFilters busca publicaciones por texto, canción, categoría o autor
// filtrando por privacidad del autor y bloqueos bidireccionales (RF-50, CU-10, RF-13, RF-52).
func escapeLikePattern(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	return strings.ReplaceAll(value, `_`, `\_`)
}

func (r *SQLPostRepository) SearchPostsWithFilters(ctx context.Context, filters PostSearchFilters) ([]Post, error) {
	trimmedQuery := strings.TrimSpace(filters.Query)
	category := strings.ToLower(strings.TrimSpace(filters.Category))
	musicID := strings.TrimSpace(filters.MusicID)
	authorID := strings.TrimSpace(filters.AuthorID)
	requesterID := strings.TrimSpace(filters.RequesterID)

	if trimmedQuery == "" && (category == "" || category == "all") && musicID == "" && authorID == "" {
		return []Post{}, nil
	}

	args := []any{requesterID}
	nextArg := func(val any) string {
		args = append(args, val)
		return fmt.Sprintf("$%d", len(args))
	}

	var conditions []string

	if trimmedQuery != "" {
		patternArg := nextArg("%" + escapeLikePattern(trimmedQuery) + "%")
		conditions = append(conditions, fmt.Sprintf(`(
			p.texto ILIKE %s ESCAPE '\'
			OR COALESCE(c.titulo, '') ILIKE %s ESCAPE '\'
			OR COALESCE(c.artista_nombre, '') ILIKE %s ESCAPE '\'
			OR COALESCE(c.spotify_id, '') ILIKE %s ESCAPE '\'
			OR COALESCE(p.id_cancion, '') ILIKE %s ESCAPE '\'
			OR u.username ILIKE %s ESCAPE '\'
		)`, patternArg, patternArg, patternArg, patternArg, patternArg, patternArg))
	}

	switch category {
	case "music", "musica":
		conditions = append(conditions, "p.id_cancion IS NOT NULL AND p.id_cancion <> ''")
	case "media", "multimedia", "image", "video":
		conditions = append(conditions, "p.url_multimedia IS NOT NULL AND p.url_multimedia <> ''")
	case "text", "texto":
		conditions = append(conditions, "(p.url_multimedia IS NULL OR p.url_multimedia = '') AND (p.id_cancion IS NULL OR p.id_cancion = '')")
	}

	if musicID != "" {
		musicArg := nextArg(musicID)
		conditions = append(conditions, fmt.Sprintf("(p.id_cancion = %s OR c.spotify_id = %s)", musicArg, musicArg))
	}

	if authorID != "" {
		authorArg := nextArg(authorID)
		conditions = append(conditions, fmt.Sprintf("p.id_usuario = %s", authorArg))
	}

	// Visibilidad según CONFIGURACION_PRIVACIDAD y AMISTAD
	conditions = append(conditions, `(
		($1 <> '' AND p.id_usuario = $1)
		OR UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'PUBLICO'
		OR (
			$1 <> ''
			AND UPPER(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO')) = 'AMIGOS'
			AND p.id_usuario IN (
				SELECT id_usuario_2 FROM amistad
				WHERE id_usuario_1 = $1 AND UPPER(estado) = 'ACEPTADA'
				UNION
				SELECT id_usuario_1 FROM amistad
				WHERE id_usuario_2 = $1 AND UPPER(estado) = 'ACEPTADA'
			)
		)
	)`)

	// Exclusión de bloqueos bidireccionales (RF-13, RF-52)
	conditions = append(conditions, `(
		$1 = ''
		OR NOT EXISTS (
			SELECT 1 FROM bloqueo b
			WHERE (b.id_usuario_bloqueador = $1 AND b.id_usuario_bloqueado = p.id_usuario)
			   OR (b.id_usuario_bloqueado = $1 AND b.id_usuario_bloqueador = p.id_usuario)
		)
	)`)

	limitArg := nextArg(filters.Limit)
	offsetArg := nextArg(filters.Offset)

	query := fmt.Sprintf(`
		SELECT
			p.id_publicacion,
			p.id_usuario,
			u.username,
			COALESCE(p.texto, ''),
			p.id_cancion,
			c.id_cancion,
			c.spotify_id,
			c.titulo,
			c.artista_nombre,
			p.url_multimedia,
			p.fecha_creacion,
			COALESCE(l.likes_count, 0),
			COALESCE(cm.comments_count, 0),
			CASE WHEN $1 = '' THEN FALSE ELSE EXISTS (
				SELECT 1 FROM interaccion i
				WHERE i.id_publicacion = p.id_publicacion
					AND i.id_usuario = $1
					AND LOWER(i.tipo) = 'like'
			) END
		FROM publicacion p
		JOIN usuario u ON p.id_usuario = u.id_usuario
		LEFT JOIN cancion c ON p.id_cancion = c.id_cancion
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE LOWER(tipo) = 'like'
			GROUP BY id_publicacion
		) l ON p.id_publicacion = l.id_publicacion
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS comments_count
			FROM interaccion
			WHERE LOWER(tipo) = 'comentario'
			GROUP BY id_publicacion
		) cm ON p.id_publicacion = cm.id_publicacion
		WHERE %s
		ORDER BY p.fecha_creacion DESC
		LIMIT %s OFFSET %s
	`, strings.Join(conditions, " AND "), limitArg, offsetArg)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("error al buscar posts: %w", err)
	}
	defer rows.Close()

	var posts []Post
	for rows.Next() {
		var p Post
		var songID, songSpotifyID, songTitle, songArtist sql.NullString
		if err := rows.Scan(
			&p.ID,
			&p.AuthorID,
			&p.AuthorUsername,
			&p.Content,
			&p.MusicID,
			&songID,
			&songSpotifyID,
			&songTitle,
			&songArtist,
			&p.UrlMultimedia,
			&p.CreatedAt,
			&p.LikesCount,
			&p.CommentsCount,
			&p.IsLiked,
		); err != nil {
			return nil, err
		}

		if songID.Valid {
			summary := &SongSummary{ID: songID.String}
			if songSpotifyID.Valid {
				v := songSpotifyID.String
				summary.SpotifyID = &v
			}
			if songTitle.Valid {
				v := songTitle.String
				summary.Title = &v
			}
			if songArtist.Valid {
				v := songArtist.String
				summary.ArtistName = &v
			}
			p.Music = summary
		}

		posts = append(posts, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterando resultados de búsqueda: %w", err)
	}

	if posts == nil {
		posts = []Post{}
	}
	return posts, nil
}

func (r *SQLPostRepository) ListSearchPostAuthorIDs(ctx context.Context, searchTerm string) ([]string, error) {
	searchPattern := "%" + searchTerm + "%"
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT id_usuario::text
		FROM publicacion
		WHERE texto ILIKE $1 OR id_cancion ILIKE $1
	`, searchPattern)
	if err != nil {
		return nil, fmt.Errorf("list search post authors: %w", err)
	}
	defer rows.Close()
	authorIDs := []string{}
	for rows.Next() {
		var authorID string
		if err := rows.Scan(&authorID); err != nil {
			return nil, fmt.Errorf("scan search post author: %w", err)
		}
		authorIDs = append(authorIDs, authorID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search post authors: %w", err)
	}
	return authorIDs, nil
}

func (r *SQLPostRepository) ListSavedPostAuthorIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT p.id_usuario::text
		FROM saved_posts saved
		JOIN publicacion p ON p.id_publicacion = saved.post_id
		WHERE saved.user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list saved post authors: %w", err)
	}
	defer rows.Close()
	authorIDs := []string{}
	for rows.Next() {
		var authorID string
		if err := rows.Scan(&authorID); err != nil {
			return nil, fmt.Errorf("scan saved post author: %w", err)
		}
		authorIDs = append(authorIDs, authorID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate saved post authors: %w", err)
	}
	return authorIDs, nil
}

func (r *SQLPostRepository) GetPostAuthorID(ctx context.Context, postID string) (string, error) {
	var authorID string
	err := r.db.QueryRowContext(ctx, `SELECT id_usuario FROM publicacion WHERE id_publicacion = $1`, postID).Scan(&authorID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", sql.ErrNoRows
	}
	if err != nil {
		return "", fmt.Errorf("get post author: %w", err)
	}
	return authorID, nil
}

func (r *SQLPostRepository) CanAccessMedia(ctx context.Context, requesterID, authorID, objectKey string, excludedAuthorIDs []string) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM publicacion p
			JOIN usuario u ON u.id_usuario = p.id_usuario
			LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
			WHERE p.url_multimedia = $1
				AND p.id_usuario::text = $2
				AND p.id_usuario::text <> ALL($3::text[])
				AND COALESCE(u.suspendido, FALSE) = FALSE
				AND (
					p.id_usuario::text = $4
					OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
					OR (
						UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
						AND EXISTS (
							SELECT 1 FROM amistad a
							WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
								AND (
									(a.id_usuario_1::text = $4 AND a.id_usuario_2 = p.id_usuario)
									OR (a.id_usuario_2::text = $4 AND a.id_usuario_1 = p.id_usuario)
								)
						)
					)
				)
		)
	`
	var allowed bool
	if err := r.db.QueryRowContext(ctx, query, objectKey, authorID, postgresTextArray(excludedAuthorIDs), requesterID).Scan(&allowed); err != nil {
		return false, fmt.Errorf("check post media access: %w", err)
	}
	return allowed, nil
}

func (r *SQLPostRepository) SavePost(ctx context.Context, userID, postID string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO saved_posts (user_id, post_id, saved_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (user_id, post_id) DO NOTHING
	`, userID, postID)
	if err != nil {
		return fmt.Errorf("save post: %w", err)
	}
	return nil
}

func (r *SQLPostRepository) UnsavePost(ctx context.Context, userID, postID string) error {
	result, err := r.db.ExecContext(ctx, `
		DELETE FROM saved_posts
		WHERE user_id = $1 AND post_id = $2
	`, userID, postID)
	if err != nil {
		return fmt.Errorf("unsave post: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check unsaved post rows: %w", err)
	}
	if rowsAffected == 0 {
		var exists bool
		if err := r.db.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM publicacion WHERE id_publicacion = $1)
		`, postID).Scan(&exists); err != nil {
			return fmt.Errorf("check post before unsaving: %w", err)
		}
		if !exists {
			return ErrPostNotFound
		}
		return ErrSavedPostNotFound
	}
	return nil
}

func (r *SQLPostRepository) GetSavedPosts(ctx context.Context, userID string, excludedAuthorIDs []string, limit, offset int) ([]Post, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.id_publicacion, p.id_usuario, p.texto, p.id_cancion, p.url_multimedia, p.fecha_creacion,
			COALESCE(l.likes_count, 0),
			EXISTS (
				SELECT 1 FROM interaccion liked
				WHERE liked.id_publicacion = p.id_publicacion
					AND liked.id_usuario = $1
					AND LOWER(liked.tipo) = 'like'
			)
		FROM saved_posts saved
		JOIN publicacion p ON p.id_publicacion = saved.post_id
		LEFT JOIN configuracion_privacidad privacy ON privacy.id_usuario = p.id_usuario
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS likes_count
			FROM interaccion
			WHERE LOWER(tipo) = 'like'
			GROUP BY id_publicacion
		) l ON l.id_publicacion = p.id_publicacion
		WHERE saved.user_id = $1
			AND p.id_usuario::text <> ALL($2::text[])
			AND (
				p.id_usuario = $1
				OR UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'PUBLICO'
				OR (
					UPPER(TRIM(COALESCE(privacy.visibilidad_publicaciones, 'PUBLICO'))) = 'AMIGOS'
					AND EXISTS (
						SELECT 1 FROM amistad a
						WHERE UPPER(TRIM(a.estado)) = 'ACEPTADA'
							AND (
								(a.id_usuario_1 = $1 AND a.id_usuario_2 = p.id_usuario)
								OR (a.id_usuario_2 = $1 AND a.id_usuario_1 = p.id_usuario)
							)
					)
				)
			)
		ORDER BY saved.saved_at DESC, saved.post_id DESC
		LIMIT $3 OFFSET $4
	`, userID, postgresTextArray(excludedAuthorIDs), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("get saved posts: %w", err)
	}
	defer rows.Close()
	posts := []Post{}
	for rows.Next() {
		var post Post
		if err := rows.Scan(&post.ID, &post.AuthorID, &post.Content, &post.MusicID, &post.UrlMultimedia, &post.CreatedAt, &post.LikesCount, &post.IsLiked); err != nil {
			return nil, fmt.Errorf("scan saved post: %w", err)
		}
		posts = append(posts, post)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate saved posts: %w", err)
	}
	return posts, nil
}

// AddLike inserta una interacción de tipo 'like' validando que no exista previamente (RF-20)
func (r *SQLPostRepository) AddLike(ctx context.Context, postID string, userID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin like transaction: %w", err)
	}
	defer tx.Rollback()
	checkQuery := `SELECT COUNT(1) FROM interaccion WHERE id_usuario = $1 AND id_publicacion = $2 AND tipo = 'like'`
	var count int
	if err := tx.QueryRowContext(ctx, checkQuery, userID, postID).Scan(&count); err != nil {
		return fmt.Errorf("error al verificar el estado del like: %w", err)
	}

	if count > 0 {
		return ErrAlreadyLiked
	}

	interaccionID := uuid.NewString()

	query := `
		INSERT INTO interaccion (id_interaccion, id_usuario, id_publicacion, tipo, fecha_creacion)
		VALUES ($1, $2, $3, 'like', NOW())
	`

	_, err = tx.ExecContext(ctx, query, interaccionID, userID, postID)
	if err != nil {
		return fmt.Errorf("error al registrar el like: %w", err)
	}
	eventID := uuid.NewString()
	body, err := json.Marshal(struct {
		Event   string `json:"event"`
		EventID string `json:"event_id"`
		UserID  string `json:"userId"`
		PostID  string `json:"postId"`
	}{"PostLiked", eventID, userID, postID})
	if err != nil {
		return fmt.Errorf("marshal post.liked outbox event: %w", err)
	}
	if err := insertSQLOutbox(ctx, tx, "post.liked", eventID, body); err != nil {
		return fmt.Errorf("insert post.liked outbox event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit like and outbox event: %w", err)
	}
	return nil
}

// RemoveLike elimina una interacción de tipo 'like' de la base de datos (RF-20)
func (r *SQLPostRepository) RemoveLike(ctx context.Context, postID string, userID string) error {
	query := `
		DELETE FROM interaccion 
		WHERE id_publicacion = $1 AND id_usuario = $2 AND tipo = 'like'
	`
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin unlike transaction: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, postID, userID)
	if err != nil {
		return fmt.Errorf("error al eliminar el like: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error al comprobar el like eliminado: %w", err)
	}
	if rowsAffected > 0 {
		eventID := uuid.NewString()
		body, err := json.Marshal(struct {
			Event   string `json:"event"`
			EventID string `json:"event_id"`
			UserID  string `json:"userId"`
			PostID  string `json:"postId"`
		}{"PostUnliked", eventID, userID, postID})
		if err != nil {
			return fmt.Errorf("marshal post.unliked outbox event: %w", err)
		}
		if err := insertSQLOutbox(ctx, tx, "post.unliked", eventID, body); err != nil {
			return fmt.Errorf("insert post.unliked outbox event: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit unlike and outbox event: %w", err)
	}

	return nil
}
