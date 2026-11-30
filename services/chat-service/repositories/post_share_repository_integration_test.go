package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

func openChatTestPostgres(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("CHAT_TEST_DATABASE_URL")
	if databaseURL == "" {
		if os.Getenv("REQUIRE_CHAT_TEST_DATABASE_URL") == "1" {
			t.Fatal("CHAT_TEST_DATABASE_URL is required for PostgreSQL integration tests")
		}
		t.Skip("set CHAT_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	db, err := sql.Open("pgx", databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, db.PingContext(ctx))
	return db
}

func TestCreatePostShareMatchesMessageChatSchema(t *testing.T) {
	db := openChatTestPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	senderID, recipientID, postID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{senderID, recipientID} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
			VALUES ($1, $2, $3, $4)
		`, id, "chat-test-"+id[:8], id+"@example.test", "integration-test")
		require.NoError(t, err)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO publicacion (id_publicacion, id_usuario, texto)
		VALUES ($1, $2, 'shared post')
	`, postID, senderID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := db.Exec(`DELETE FROM usuario WHERE id_usuario IN ($1, $2)`, senderID, recipientID)
		require.NoError(t, err)
	})

	repository := NewSQLPostShareRepository(db)
	exists, err := repository.PostExists(ctx, postID)
	require.NoError(t, err)
	require.True(t, exists)

	messageID, err := repository.CreatePostShare(ctx, senderID, recipientID, postID)
	require.NoError(t, err)

	var storedSenderID, storedRecipientID, storedContent, storedState string
	var sentAt time.Time
	err = db.QueryRowContext(ctx, `
		SELECT id_emisor, id_receptor, contenido, fecha_envio, estado
		FROM mensaje_chat
		WHERE id_mensaje = $1
	`, messageID).Scan(&storedSenderID, &storedRecipientID, &storedContent, &sentAt, &storedState)
	require.NoError(t, err)
	require.Equal(t, senderID, storedSenderID)
	require.Equal(t, recipientID, storedRecipientID)
	require.Equal(t, "ENVIADO", storedState)
	require.False(t, sentAt.IsZero())

	var content struct {
		Type   string `json:"type"`
		PostID string `json:"post_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(storedContent), &content))
	require.Equal(t, "post_share", content.Type)
	require.Equal(t, postID, content.PostID)

	missingPostID := uuid.NewString()
	exists, err = repository.PostExists(ctx, missingPostID)
	require.NoError(t, err)
	require.False(t, exists)
	_, err = repository.CreatePostShare(ctx, senderID, recipientID, missingPostID)
	require.ErrorIs(t, err, ErrPostNotFound)
}
