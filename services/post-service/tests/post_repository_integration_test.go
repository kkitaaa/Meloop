package tests

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/repositories"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func openTestPostgres(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		if os.Getenv("REQUIRE_TEST_DATABASE_URL") == "1" {
			t.Fatal("TEST_DATABASE_URL is required for PostgreSQL integration tests")
		}
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	gormDB, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	require.NoError(t, err)
	db, err := gormDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, db.PingContext(ctx))
	return db
}

func TestPostgresPostLifecyclePersistsPostAndInteractions(t *testing.T) {
	db := openTestPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	authorID, readerID := uuid.NewString(), uuid.NewString()
	for _, id := range []string{authorID, readerID} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
			VALUES ($1, $2, $3, $4)
		`, id, "post-test-"+id[:8], id+"@example.test", "integration-test")
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		_, err := db.Exec(`DELETE FROM usuario WHERE id_usuario IN ($1, $2)`, authorID, readerID)
		require.NoError(t, err)
	})

	repository := repositories.NewPostRepository(db)
	mediaURL := "https://cdn.example.test/post.png"
	post, err := repository.CreatePost(ctx, repositories.CreatePostParams{
		AuthorID: authorID, Content: "persisted post", UrlMultimedia: &mediaURL,
	})
	require.NoError(t, err)
	require.NotEmpty(t, post.ID)
	_, err = uuid.Parse(post.ID)
	require.NoError(t, err)

	var persistedAuthorID, persistedContent, persistedMediaURL string
	err = db.QueryRowContext(ctx, `
		SELECT id_usuario, texto, url_multimedia
		FROM publicacion WHERE id_publicacion = $1
	`, post.ID).Scan(&persistedAuthorID, &persistedContent, &persistedMediaURL)
	require.NoError(t, err)
	require.Equal(t, authorID, persistedAuthorID)
	require.Equal(t, "persisted post", persistedContent)
	require.Equal(t, mediaURL, persistedMediaURL)

	require.ErrorIs(t,
		repository.UpdatePost(ctx, post.ID, readerID, "unauthorized edit"),
		repositories.ErrPostNotOwned,
	)
	err = db.QueryRowContext(ctx, `SELECT texto FROM publicacion WHERE id_publicacion = $1`, post.ID).Scan(&persistedContent)
	require.NoError(t, err)
	require.Equal(t, "persisted post", persistedContent)
	require.ErrorIs(t, repository.DeletePost(ctx, post.ID, readerID), repositories.ErrUnauthorized)
	err = db.QueryRowContext(ctx, `SELECT texto FROM publicacion WHERE id_publicacion = $1`, post.ID).Scan(&persistedContent)
	require.NoError(t, err)
	require.Equal(t, "persisted post", persistedContent)

	missingPostID := uuid.NewString()
	require.ErrorIs(t, repository.UpdatePost(ctx, missingPostID, authorID, "missing edit"), repositories.ErrPostNotFound)
	require.ErrorIs(t, repository.DeletePost(ctx, missingPostID, authorID), repositories.ErrPostNotFound)

	_, err = repository.GetPostByIDExcluding(ctx, post.ID, readerID, []string{authorID})
	require.ErrorIs(t, err, repositories.ErrPostNotFound)

	require.NoError(t, repository.AddLike(ctx, post.ID, readerID))
	require.ErrorIs(t, repository.AddLike(ctx, post.ID, readerID), repositories.ErrAlreadyLiked)
	require.NoError(t, repository.SavePost(ctx, readerID, post.ID))
	require.NoError(t, repository.SavePost(ctx, readerID, post.ID))

	var likeCount, saveCount int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM interaccion
		WHERE id_publicacion = $1 AND id_usuario = $2 AND tipo = 'like'
	`, post.ID, readerID).Scan(&likeCount))
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM saved_posts WHERE post_id = $1 AND user_id = $2
	`, post.ID, readerID).Scan(&saveCount))
	require.Equal(t, 1, likeCount)
	require.Equal(t, 1, saveCount)

	savedPosts, err := repository.GetSavedPosts(ctx, readerID, nil, 10, 0)
	require.NoError(t, err)
	require.Len(t, savedPosts, 1)
	require.Equal(t, post.ID, savedPosts[0].ID)

	privacyID := uuid.NewString()
	_, err = db.ExecContext(ctx, `
		INSERT INTO configuracion_privacidad (id_privacidad, id_usuario, visibilidad_publicaciones)
		VALUES ($1, $2, 'PRIVADO')
	`, privacyID, authorID)
	require.NoError(t, err)
	_, err = repository.GetPostByIDExcluding(ctx, post.ID, readerID, nil)
	require.ErrorIs(t, err, repositories.ErrPostNotFound)
	_, err = repository.GetPostByIDExcluding(ctx, post.ID, authorID, nil)
	require.NoError(t, err)
	savedPosts, err = repository.GetSavedPosts(ctx, readerID, nil, 10, 0)
	require.NoError(t, err)
	require.Empty(t, savedPosts)

	_, err = db.ExecContext(ctx, `UPDATE configuracion_privacidad SET visibilidad_publicaciones = 'AMIGOS' WHERE id_privacidad = $1`, privacyID)
	require.NoError(t, err)
	_, err = repository.GetPostByIDExcluding(ctx, post.ID, readerID, nil)
	require.ErrorIs(t, err, repositories.ErrPostNotFound)
	_, err = db.ExecContext(ctx, `INSERT INTO amistad (id_amistad, id_usuario_1, id_usuario_2, estado) VALUES ($1, $2, $3, 'ACEPTADA')`, uuid.NewString(), authorID, readerID)
	require.NoError(t, err)
	_, err = repository.GetPostByIDExcluding(ctx, post.ID, readerID, nil)
	require.NoError(t, err)
	savedPosts, err = repository.GetSavedPosts(ctx, readerID, nil, 10, 0)
	require.NoError(t, err)
	require.Len(t, savedPosts, 1)

	require.Error(t, repository.AddLike(ctx, missingPostID, readerID))
	require.Error(t, repository.SavePost(ctx, readerID, missingPostID))

	require.NoError(t, repository.UnsavePost(ctx, readerID, post.ID))
	require.ErrorIs(t, repository.UnsavePost(ctx, readerID, post.ID), repositories.ErrSavedPostNotFound)
	require.ErrorIs(t, repository.UnsavePost(ctx, readerID, uuid.NewString()), repositories.ErrPostNotFound)
	savedPosts, err = repository.GetSavedPosts(ctx, readerID, nil, 10, 0)
	require.NoError(t, err)
	require.Empty(t, savedPosts)

	require.NoError(t, repository.UpdatePost(ctx, post.ID, authorID, "edited post"))
	err = db.QueryRowContext(ctx, `SELECT texto FROM publicacion WHERE id_publicacion = $1`, post.ID).Scan(&persistedContent)
	require.NoError(t, err)
	require.Equal(t, "edited post", persistedContent)

	require.NoError(t, repository.DeletePost(ctx, post.ID, authorID))
	var deletedAt sql.NullTime
	err = db.QueryRowContext(ctx, `
		SELECT texto, deleted_at
		FROM publicacion WHERE id_publicacion = $1
	`, post.ID).Scan(&persistedContent, &deletedAt)
	require.NoError(t, err)
	require.Equal(t, "edited post", persistedContent)
	require.True(t, deletedAt.Valid, "deleted post must retain its moderation tombstone")
	_, err = repository.GetPostAuthorID(ctx, post.ID)
	require.ErrorIs(t, err, sql.ErrNoRows, "deleted posts must remain unavailable to normal interactions")
}
