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
	ErrPostNotFound               = errors.New("publicación no encontrada")
	ErrPostNotOwned               = errors.New("no tienes permisos de autor sobre esta publicación")
	ErrPostNotFoundOrUnauthorized = errors.New("publicación no encontrada o no tienes permisos de autor")
	ErrAlreadyLiked               = errors.New("el usuario ya dio me gusta a esta publicación")
)

// Post representa una publicación basada estrictamente en el MER
type Post struct {
	ID            string    `json:"id"`
	AuthorID      string    `json:"author_id"`
	Content       string    `json:"content"`
	MusicID       *string   `json:"music_id,omitempty"`
	UrlMultimedia *string   `json:"url_multimedia,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	LikesCount    int       `json:"likes_count"`
	IsLiked       bool      `json:"is_liked"`
}

// SQLPostRepository maneja la persistencia de las publicaciones
type SQLPostRepository struct {
	db *sql.DB
}

// NewPostRepository crea una nueva instancia del repositorio
func NewPostRepository(db *sql.DB) *SQLPostRepository {
	return &SQLPostRepository{db: db}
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
		return fmt.Errorf("error al actualizar la publicación: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error al verificar filas afectadas: %w", err)
	}

	if rowsAffected == 0 {
		return r.classifyPostMutation(ctx, postID)
	}

	return nil
}

// DeletePost elimina una publicación validando la autoría con el MER
func (r *SQLPostRepository) DeletePost(ctx context.Context, postID string, authorID string) error {
	query := `
		DELETE FROM publicacion 
		WHERE id_publicacion = $1 AND id_usuario = $2
	`

	result, err := r.db.ExecContext(ctx, query, postID, authorID)
	if err != nil {
		return fmt.Errorf("error al eliminar la publicación: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error al verificar filas afectadas: %w", err)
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
	`
	row := r.db.QueryRowContext(ctx, query, postID, requesterID)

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
			return nil, errors.New("publicación no encontrada")
		}
		return nil, fmt.Errorf("error al obtener post: %w", err)
	}

	return &post, nil
}

// GetPostsByAuthor obtiene los posts de un perfil con paginación
func (r *SQLPostRepository) GetPostsByAuthor(ctx context.Context, authorID string, requesterID string, limit int, offset int) ([]Post, error) {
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
		ORDER BY p.fecha_creacion DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.db.QueryContext(ctx, query, authorID, requesterID, limit, offset)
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
		ORDER BY p.fecha_creacion DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.db.QueryContext(ctx, query, searchPattern, requesterID, limit, offset)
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
