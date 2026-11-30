package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrPostNotFound               = errors.New("publicación no encontrada")
	ErrPostNotOwned               = errors.New("no tienes permisos de autor sobre esta publicación")
	ErrPostNotFoundOrUnauthorized = errors.New("publicación no encontrada o no tienes permisos de autor")
	ErrAlreadyLiked               = errors.New("el usuario ya dio me gusta a esta publicación")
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
	AuthorUsername string       `json:"author_username,omitempty"`
	Content        string       `json:"content"`
	MusicID        *string      `json:"music_id,omitempty"`
	Music          *SongSummary `json:"music,omitempty"`
	UrlMultimedia  *string      `json:"url_multimedia,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	LikesCount     int          `json:"likes_count"`
	CommentsCount  int          `json:"comments_count"`
	IsLiked        bool         `json:"is_liked"`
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

// SQLPostRepository maneja la persistencia de las publicaciones
type SQLPostRepository struct {
	db *sql.DB
}

// NewPostRepository crea una nueva instancia del repositorio
func NewPostRepository(db *sql.DB) *SQLPostRepository {
	return &SQLPostRepository{db: db}
}

func escapeLikePattern(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

// UpdatePost modifica el contenido de una publicación usando el esquema real del MER
func (r *SQLPostRepository) UpdatePost(ctx context.Context, postID string, authorID string, newContent string) error {
	query := `
		UPDATE publicacion
		SET texto = $1
		WHERE id_publicacion = $2 AND id_usuario = $3
	`

	result, err := r.db.ExecContext(ctx, query, newContent, postID, authorID)
	if err != nil {
		return fmt.Errorf("error al verificar la autoría de la publicación: %w", err)
	}
	if ownerID != authorID {
		return ErrUnauthorized
	}

	if rowsAffected == 0 {
		return r.classifyPostMutation(ctx, postID)
	}

	return nil
}

// UpdatePost modifica el contenido de una publicación de forma transaccional (RF-17).
func (r *SQLPostRepository) UpdatePost(ctx context.Context, postID, authorID, newContent string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("error al iniciar la actualización de la publicación: %w", err)
	}
	defer tx.Rollback()
	if err := r.verifyOwnership(ctx, tx, postID, authorID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE publicacion
		SET texto = $1, edited_at = NOW()
		WHERE id_publicacion = $2 AND id_usuario = $3 AND deleted_at IS NULL
	`, newContent, postID, authorID)
	if err != nil {
		return fmt.Errorf("error al actualizar la publicación: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error al verificar filas actualizadas: %w", err)
	}
	if rowsAffected == 0 {
		return ErrPostNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("error al confirmar la actualización de la publicación: %w", err)
	}
	return nil
}

// DeletePost elimina una publicación después de verificar su autoría bajo bloqueo (RF-18).
func (r *SQLPostRepository) DeletePost(ctx context.Context, postID, authorID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("error al iniciar la eliminación de la publicación: %w", err)
	}
	defer tx.Rollback()
	if err := r.verifyOwnership(ctx, tx, postID, authorID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE publicacion
		SET deleted_at = NOW()
		WHERE id_publicacion = $1 AND id_usuario = $2 AND deleted_at IS NULL
	`, postID, authorID)
	if err != nil {
		return fmt.Errorf("error al eliminar la publicación: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error al verificar filas eliminadas: %w", err)
	}
	if rowsAffected == 0 {
		return r.classifyPostMutation(ctx, postID)
	}
	return nil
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
		LEFT JOIN (
			SELECT id_publicacion, COUNT(id_interaccion) AS likes_count
			FROM interaccion
			WHERE tipo = 'like'
			GROUP BY id_publicacion
		) l ON p.id_publicacion = l.id_publicacion
		WHERE p.id_publicacion = $1
			AND p.deleted_at IS NULL
			AND p.id_usuario::text <> ALL($3::text[])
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
		if err == sql.ErrNoRows {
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
			AND p.deleted_at IS NULL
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

func (r *SQLPostRepository) ListUserIDs(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id_usuario FROM usuario`)
	if err != nil {
		return nil, fmt.Errorf("list user IDs: %w", err)
	}
	defer rows.Close()
	userIDs := []string{}
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			return nil, fmt.Errorf("scan user ID: %w", err)
		}
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user IDs: %w", err)
	}
	return userIDs, nil
}

func (r *SQLPostRepository) GetPostAuthorID(ctx context.Context, postID string) (string, error) {
	var authorID string
	err := r.db.QueryRowContext(ctx, `SELECT id_usuario FROM publicacion WHERE id_publicacion = $1 AND deleted_at IS NULL`, postID).Scan(&authorID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", sql.ErrNoRows
	}
	if err != nil {
		return "", fmt.Errorf("get post author: %w", err)
	}
	return authorID, nil
}

func (r *SQLPostRepository) SavePost(ctx context.Context, userID, postID string) error {
	_, err := r.db.ExecContext(ctx, `
		WITH save_request AS (
			SELECT $1::varchar AS interaction_id, $2::varchar AS user_id, $3::varchar AS post_id
		)
		INSERT INTO interaccion (id_interaccion, id_usuario, id_publicacion, tipo, fecha_creacion)
		SELECT save_request.interaction_id, save_request.user_id, save_request.post_id, 'save', NOW()
		FROM save_request
		WHERE NOT EXISTS (
			SELECT 1 FROM interaccion
			WHERE id_usuario = save_request.user_id
				AND id_publicacion = save_request.post_id
				AND LOWER(tipo) = 'save'
		)
	`, "save-"+uuid.NewString(), userID, postID)
	if err != nil {
		return fmt.Errorf("save post: %w", err)
	}
	return nil
}

func (r *SQLPostRepository) UnsavePost(ctx context.Context, userID, postID string) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM interaccion
		WHERE id_usuario = $1 AND id_publicacion = $2 AND LOWER(tipo) = 'save'
	`, userID, postID)
	if err != nil {
		return fmt.Errorf("unsave post: %w", err)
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
		FROM interaccion saved
		JOIN publicacion p ON p.id_publicacion = saved.id_publicacion
		LEFT JOIN (
			SELECT id_publicacion, COUNT(*) AS likes_count
			FROM interaccion
			WHERE LOWER(tipo) = 'like'
			GROUP BY id_publicacion
		) l ON l.id_publicacion = p.id_publicacion
		WHERE saved.id_usuario = $1
			AND LOWER(saved.tipo) = 'save'
			AND p.deleted_at IS NULL
			AND p.id_usuario::text <> ALL($2::text[])
		ORDER BY saved.fecha_creacion DESC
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

// CreatePost inserta una nueva publicación en la base de datos
func (r *SQLPostRepository) CreatePost(ctx context.Context, authorID, content string, musicID, urlMultimedia *string) (*Post, error) {
	newID := uuid.NewString()

	query := `
		INSERT INTO publicacion (id_publicacion, id_usuario, texto, id_cancion, url_multimedia, fecha_creacion)
		VALUES ($1, $2, $3, $4, $5, NOW())
		RETURNING id_publicacion, id_usuario, texto, id_cancion, url_multimedia, fecha_creacion
	`
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin post transaction: %w", err)
	}
	defer tx.Rollback()
	var post Post
	err = tx.QueryRowContext(ctx, query, newID, authorID, content, musicID, urlMultimedia).Scan(
		&post.ID, &post.AuthorID, &post.Content, &post.MusicID, &post.UrlMultimedia, &post.CreatedAt,
	)

	if err != nil {
		return nil, fmt.Errorf("error insertando publicación: %w", err)
	}
	eventID := uuid.NewString()
	body, err := json.Marshal(struct {
		EventID   string `json:"event_id"`
		UserID    string `json:"user_id"`
		PostID    string `json:"post_id"`
		CreatedAt string `json:"fecha"`
	}{eventID, authorID, post.ID, post.CreatedAt.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil, fmt.Errorf("marshal post.created outbox event: %w", err)
	}
	if err := insertSQLOutbox(ctx, tx, "post.created", eventID, body); err != nil {
		return nil, fmt.Errorf("insert post.created outbox event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit post and outbox event: %w", err)
	}

	return &post, nil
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

	_, err := r.db.ExecContext(ctx, query, postID, userID)
	if err != nil {
		return fmt.Errorf("error al eliminar el like: %w", err)
	}

	return nil
}
