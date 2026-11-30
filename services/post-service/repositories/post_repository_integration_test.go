package repositories

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/meloop/post-service/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostCreationAndLikePersistOutboxEvents(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL no está configurada; se omite la integración PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var databaseName string
	if err := sqlDB.QueryRowContext(context.Background(), `SELECT current_database()`).Scan(&databaseName); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(databaseName), "test") {
		t.Fatal("TEST_DATABASE_URL debe apuntar a una base de datos cuyo nombre incluya test")
	}
	if err := db.AutoMigrate(&models.OutboxEvent{}); err != nil {
		t.Fatal(err)
	}

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	userID := "post-outbox-test-" + runID
	if _, err := sqlDB.ExecContext(context.Background(), `
		INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
		VALUES ($1, $2, $3, $4)`, userID, "poutbox"+runID, userID+"@example.test", "test-password-hash"); err != nil {
		t.Fatal(err)
	}
	var postID string
	t.Cleanup(func() {
		if postID != "" {
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM interaccion WHERE id_publicacion = $1`, postID)
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM event_outbox WHERE payload->>'post_id' = $1 OR payload->>'postId' = $1`, postID)
			_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM publicacion WHERE id_publicacion = $1`, postID)
		}
		_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM event_outbox WHERE payload->>'user_id' = $1 OR payload->>'userId' = $1`, userID)
		_, _ = sqlDB.ExecContext(context.Background(), `DELETE FROM usuario WHERE id_usuario = $1`, userID)
	})

	repository := NewPostRepository(sqlDB)
	mediaURL := "http://minio:9000/meloop-media/posts/test-object.png"
	post, err := repository.CreatePost(context.Background(), userID, "outbox integration", &mediaURL)
	if err != nil {
		t.Fatal(err)
	}
	postID = post.ID
	if err := repository.AddLike(context.Background(), post.ID, userID); err != nil {
		t.Fatal(err)
	}

	for _, route := range []string{"post.created", "post.liked"} {
		var eventID, storedRoute string
		if err := sqlDB.QueryRowContext(context.Background(), `
			SELECT id_evento::text, routing_key FROM event_outbox
			WHERE routing_key = $1 AND (payload->>'post_id' = $2 OR payload->>'postId' = $2)
			ORDER BY fecha_creacion DESC LIMIT 1`, route, post.ID).Scan(&eventID, &storedRoute); err != nil {
			t.Fatalf("find %s outbox event: %v", route, err)
		}
		if eventID == "" || storedRoute != route {
			t.Fatalf("stored outbox event = (%q, %q), want nonempty ID and route %q", eventID, storedRoute, route)
		}
	}

	if _, err := repository.DeletePost(context.Background(), post.ID, userID); err != nil {
		t.Fatal(err)
	}
	var cleanupEvent models.OutboxEvent
	if err := db.Where("productor = ? AND payload->>'post_id' = ?", "post-media-cleanup", post.ID).First(&cleanupEvent).Error; err != nil {
		t.Fatalf("find media cleanup task: %v", err)
	}
	if cleanupEvent.RoutingKey != "post.media.cleanup" || cleanupEvent.PublishedAt != nil {
		t.Fatalf("unexpected media cleanup task state: %+v", cleanupEvent)
	}
}
