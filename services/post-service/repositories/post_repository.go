package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

var (
	ErrAlreadyLiked               = errors.New("el usuario ya dio me gusta a esta publicación")
	ErrPostNotFound               = errors.New("publicación no encontrada")
	ErrUnauthorized               = errors.New("no tienes permisos para modificar esta publicación")
	ErrPostNotOwned               = ErrUnauthorized
	ErrPostNotFoundOrUnauthorized = errors.New("publicaci?n no encontrada o no tienes permisos de autor")
	ErrSavedPostNotFound          = errors.New("publicaci?n no encontrada en guardados")
)

// Post representa una publicación basada estrictamente en el MER
type Post struct {
	ID            string    `json:"id"`
	AuthorID      string    `json:"author_id"`
	AuthorName    string    `json:"author_name"`
	Content       string    `json:"content"`
	MusicID       *string   `json:"music_id,omitempty"`
	UrlMultimedia *string   `json:"url_multimedia,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	LikesCount    int       `json:"likes_count"`
	IsLiked       bool      `json:"is_liked"`
	CommentsCount int       `json:"comments_count"`
}

// SQLPostRepository maneja la persistencia de las publicaciones
type SQLPostRepository struct {
	db *sql.DB
}

// NewPostRepository crea una nueva instancia del repositorio
func NewPostRepository(db *sql.DB) *SQLPostRepository {
	return &SQLPostRepository{db: db}
}

func (r *SQLPostRepository) verifyOwnership(ctx context.Context, tx *sql.Tx, postID, authorID string) error {
	var ownerID string
	err := tx.QueryRowContext(ctx, `
		SELECT id_usuario
		FROM publicacion
		WHERE id_publicacion = $1
		FOR UPDATE
	`, postID).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPostNotFound
	}
	if err != nil {
		return fmt.Errorf("error al verificar la autoría de la publicación: %w", err)
	}
	if ownerID != authorID {
		return ErrUnauthorized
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
		SET texto = $1
		WHERE id_publicacion = $2 AND id_usuario = $3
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
		DELETE FROM publicacion
		WHERE id_publicacion = $1 AND id_usuario = $2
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
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("error al confirmar la eliminaci?n de la publicaci?n: %w", err)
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

// SearchPosts busca posts por texto o canción
func (r *SQLPostRepository) SearchPosts(ctx context.Context, searchTerm string, requesterID string, limit int, offset int) ([]Post, error) {
	return r.SearchPostsExcluding(ctx, searchTerm, requesterID, limit, offset, nil)
}

func (r *SQLPostRepository) SearchPostsExcluding(ctx context.Context, searchTerm, requesterID string, limit, offset int, excludedAuthorIDs []string) ([]Post, error) {
	searchPattern := "%" + searchTerm + "%"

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
		WHERE (p.texto ILIKE $1 OR p.id_cancion ILIKE $1)
			AND p.id_usuario::text <> ALL($5::text[])
		ORDER BY p.fecha_creacion DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.db.QueryContext(ctx, query, searchPattern, requesterID, limit, offset, postgresTextArray(excludedAuthorIDs))
	if err != nil {
		return nil, fmt.Errorf("error al buscar posts: %w", err)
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
		FROM interaccion saved
		JOIN publicacion p ON p.id_publicacion = saved.id_publicacion
		WHERE saved.id_usuario = $1 AND LOWER(saved.tipo) = 'save'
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

// CreatePost inserta una nueva publicación en la base de datos
func (r *SQLPostRepository) CreatePost(ctx context.Context, authorID string, content string, urlMultimedia *string) (*Post, error) {
	// Generamos un ID simple basado en el timestamp actual (puedes cambiarlo a UUID si tu BD lo usa)
	newID := uuid.NewString()

	query := `
		INSERT INTO publicacion (id_publicacion, id_usuario, texto, url_multimedia, fecha_creacion)
		VALUES ($1, $2, $3, $4, NOW())
		RETURNING id_publicacion, id_usuario, texto, url_multimedia, fecha_creacion
	`
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin post transaction: %w", err)
	}
	defer tx.Rollback()
	var post Post
	err = tx.QueryRowContext(ctx, query, newID, authorID, content, urlMultimedia).Scan(
		&post.ID, &post.AuthorID, &post.Content, &post.UrlMultimedia, &post.CreatedAt,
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
	// 1. Verificamos si ya existe para evitar duplicados
	checkQuery := `SELECT COUNT(1) FROM interaccion WHERE id_usuario = $1 AND id_publicacion = $2 AND tipo = 'like'`
	var count int
	if err := tx.QueryRowContext(ctx, checkQuery, userID, postID).Scan(&count); err != nil {
		return fmt.Errorf("error al verificar el estado del like: %w", err)
	}

	if count > 0 {
		return ErrAlreadyLiked
	}

	// 2. Generamos un ID simple para la interacción y la insertamos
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
