package repositories_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type integrationBlockedUsers struct{ ids []string }

func (p integrationBlockedUsers) BlockedWith(context.Context, string, []string) ([]string, error) {
	return p.ids, nil
}

func TestPostgresFeedCursorReturnsExpectedPages(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		if os.Getenv("REQUIRE_TEST_DATABASE_URL") == "1" {
			t.Fatal("TEST_DATABASE_URL is required for PostgreSQL integration tests")
		}
		t.Skip("set TEST_DATABASE_URL to run feed integration tests against migrated Supabase PostgreSQL")
	}

	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test PostgreSQL connection: %v", err)
	}
	if err := db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{}); err != nil {
		t.Fatalf("prepare post-service runtime schema: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get test PostgreSQL connection: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close test PostgreSQL connection: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	viewerID, authorID := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM usuario WHERE id_usuario IN ?`, []string{viewerID, authorID}).Error; err != nil {
			t.Errorf("delete feed cursor test users: %v", err)
		}
	})
	for _, id := range []string{viewerID, authorID} {
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
			VALUES (?, ?, ?, ?)
		`, id, "cursor-test-"+id[:8], id+"@example.test", "integration-test").Error; err != nil {
			t.Fatalf("insert feed cursor test user %s: %v", id, err)
		}
	}

	newerID, olderID := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM publicacion WHERE id_publicacion IN ?`, []string{newerID, olderID}).Error; err != nil {
			t.Errorf("delete feed cursor test posts: %v", err)
		}
	})
	for _, post := range []struct {
		id        string
		content   string
		createdAt time.Time
	}{
		{id: newerID, content: "newer cursor post", createdAt: time.Now().Add(time.Hour)},
		{id: olderID, content: "older cursor post", createdAt: time.Now().Add(30 * time.Minute)},
	} {
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO publicacion (id_publicacion, id_usuario, texto, fecha_creacion)
			VALUES (?, ?, ?, ?)
		`, post.id, authorID, post.content, post.createdAt).Error; err != nil {
			t.Fatalf("insert feed cursor post %s: %v", post.content, err)
		}
	}
	var unrelatedAuthorIDs []string
	if err := db.WithContext(ctx).Raw(`
		SELECT DISTINCT id_usuario::text
		FROM publicacion
		WHERE id_usuario::text <> ?
	`, authorID).Scan(&unrelatedAuthorIDs).Error; err != nil {
		t.Fatalf("list unrelated feed authors: %v", err)
	}

	repository := repositories.NewPostgresFeedRepository(db, 2*time.Second)
	service := services.NewFeedService(repository, nil, integrationBlockedUsers{ids: unrelatedAuthorIDs}, nil)
	firstPage, err := service.GetFeed(ctx, viewerID, 1, "")
	if err != nil {
		t.Fatalf("get first feed page: %v", err)
	}
	if len(firstPage.Posts) != 1 || firstPage.Posts[0].ID != newerID {
		t.Fatalf("first page = %+v, want only newer post %s", firstPage.Posts, newerID)
	}
	if firstPage.NextCursor == "" {
		t.Fatal("expected a cursor for the second page")
	}

	secondPage, err := service.GetFeed(ctx, viewerID, 1, firstPage.NextCursor)
	if err != nil {
		t.Fatalf("get second feed page: %v", err)
	}
	if len(secondPage.Posts) != 1 || secondPage.Posts[0].ID != olderID {
		t.Fatalf("second page = %+v, want only older post %s", secondPage.Posts, olderID)
	}
	if secondPage.NextCursor != "" {
		t.Fatalf("last page cursor = %q, want empty", secondPage.NextCursor)
	}
}
