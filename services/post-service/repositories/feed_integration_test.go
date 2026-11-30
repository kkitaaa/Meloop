package repositories

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/models"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresFeedQueriesMatchSupabaseMigrations(t *testing.T) {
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

	repository := NewPostgresFeedRepository(db, 2*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	userID := uuid.NewString()

	if _, err := repository.ListCandidates(ctx, userID, []string{uuid.NewString()}, []string{uuid.NewString()}, maxFeedCandidates); err != nil {
		t.Fatalf("run feed candidate query against migrated schema: %v", err)
	}
	if _, err := repository.GetPostsByIDs(ctx, userID, []string{uuid.NewString()}, []string{uuid.NewString()}); err != nil {
		t.Fatalf("run feed detail query against migrated schema: %v", err)
	}
}

func TestPostgresFeedReturnsOnlyVisibleActiveUnblockedPosts(t *testing.T) {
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
	viewerID := uuid.NewString()
	publicAuthorID := uuid.NewString()
	friendAuthorID := uuid.NewString()
	privateAuthorID := uuid.NewString()
	suspendedAuthorID := uuid.NewString()
	blockedAuthorID := uuid.NewString()
	userFixtures := []struct {
		id         string
		visibility string
		suspended  bool
	}{
		{viewerID, "PRIVADO", false},
		{publicAuthorID, "PUBLICO", false},
		{friendAuthorID, "AMIGOS", false},
		{privateAuthorID, "PRIVADO", false},
		{suspendedAuthorID, "PUBLICO", true},
		{blockedAuthorID, "PUBLICO", false},
	}
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM usuario WHERE id_usuario IN ?`, []string{
			viewerID, publicAuthorID, friendAuthorID, privateAuthorID, suspendedAuthorID, blockedAuthorID,
		}).Error; err != nil {
			t.Errorf("delete feed integration users: %v", err)
		}
	})
	for _, user := range userFixtures {
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash, suspendido)
			VALUES (?, ?, ?, ?, ?)
		`, user.id, "feed-test-"+user.id[:8], user.id+"@example.test", "integration-test", user.suspended).Error; err != nil {
			t.Fatalf("insert feed test user %s: %v", user.id, err)
		}
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO configuracion_privacidad (id_privacidad, id_usuario, visibilidad_publicaciones)
			VALUES (?, ?, ?)
		`, uuid.NewString(), user.id, user.visibility).Error; err != nil {
			t.Fatalf("insert privacy settings for %s: %v", user.id, err)
		}
	}

	if err := db.WithContext(ctx).Exec(`
		INSERT INTO amistad (id_amistad, id_usuario_1, id_usuario_2, estado)
		VALUES (?, ?, ?, 'ACEPTADA')
	`, uuid.NewString(), viewerID, friendAuthorID).Error; err != nil {
		t.Fatalf("insert accepted friendship: %v", err)
	}
	postAuthors := []struct {
		id      string
		author  string
		content string
	}{
		{uuid.NewString(), publicAuthorID, "public post"},
		{uuid.NewString(), friendAuthorID, "friend post"},
		{uuid.NewString(), privateAuthorID, "private post"},
		{uuid.NewString(), suspendedAuthorID, "suspended post"},
		{uuid.NewString(), blockedAuthorID, "blocked post"},
		{uuid.NewString(), viewerID, "own private post"},
	}
	for index, post := range postAuthors {
		createdAt := time.Now().Add(-time.Duration(index) * time.Minute)
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO publicacion (id_publicacion, id_usuario, texto, fecha_creacion)
			VALUES (?, ?, ?, ?)
		`, post.id, post.author, post.content, createdAt).Error; err != nil {
			t.Fatalf("insert feed test post %s: %v", post.content, err)
		}
	}

	repository := NewPostgresFeedRepository(db, 2*time.Second)
	recommendedIDs := []string{
		postAuthors[0].id,
		postAuthors[1].id,
		postAuthors[2].id,
		postAuthors[3].id,
		postAuthors[4].id,
		postAuthors[5].id,
	}
	candidates, err := repository.ListCandidates(ctx, viewerID, recommendedIDs, []string{blockedAuthorID}, 20)
	if err != nil {
		t.Fatalf("list feed candidates: %v", err)
	}
	assertFeedIncludesAndExcludes(
		t,
		candidateIDs(candidates),
		[]string{postAuthors[0].id, postAuthors[1].id, postAuthors[5].id},
		[]string{postAuthors[2].id, postAuthors[3].id, postAuthors[4].id},
	)
	posts, err := repository.GetPostsByIDs(ctx, viewerID, recommendedIDs, []string{blockedAuthorID})
	if err != nil {
		t.Fatalf("load feed post details: %v", err)
	}
	assertFeedPostIDs(t, postIDs(posts), []string{postAuthors[0].id, postAuthors[1].id, postAuthors[5].id})
}

func candidateIDs(candidates []FeedCandidate) []string {
	ids := make([]string, len(candidates))
	for index, candidate := range candidates {
		ids[index] = candidate.ID
	}
	return ids
}

func postIDs(posts []Post) []string {
	ids := make([]string, len(posts))
	for index, post := range posts {
		ids[index] = post.ID
	}
	return ids
}

func assertFeedPostIDs(t *testing.T, got, want []string) {
	t.Helper()
	gotSet := make(map[string]bool, len(got))
	for _, id := range got {
		gotSet[id] = true
	}
	wantSet := make(map[string]bool, len(want))
	for _, id := range want {
		wantSet[id] = true
		if !gotSet[id] {
			t.Errorf("feed missing expected post %s; got %v", id, got)
		}
	}
	for _, id := range got {
		if !wantSet[id] {
			t.Errorf("feed returned unexpected post %s; want only %v", id, want)
		}
	}
}

func assertFeedIncludesAndExcludes(t *testing.T, got, want, excluded []string) {
	t.Helper()
	gotSet := make(map[string]bool, len(got))
	for _, id := range got {
		gotSet[id] = true
	}
	for _, id := range want {
		if !gotSet[id] {
			t.Errorf("feed missing expected post %s; got %v", id, got)
		}
	}
	for _, id := range excluded {
		if gotSet[id] {
			t.Errorf("feed returned post that should be excluded %s; got %v", id, got)
		}
	}
}

func TestRedisFeedSnapshotStoreReportsUnavailableRedis(t *testing.T) {
	client := redis.NewClient(&redis.Options{
		Addr:         "127.0.0.1:0",
		DialTimeout:  20 * time.Millisecond,
		ReadTimeout:  20 * time.Millisecond,
		WriteTimeout: 20 * time.Millisecond,
	})
	defer client.Close()

	store := NewRedisFeedSnapshotStore(client, 20*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := store.Get(ctx, "feed:integration-test"); err == nil {
		t.Fatal("expected Redis read to fail when Redis is unavailable")
	}
	if err := store.Set(ctx, "feed:integration-test", models.FeedSnapshot{ID: uuid.NewString()}, time.Minute); err == nil {
		t.Fatal("expected Redis write to fail when Redis is unavailable")
	}
}

func TestRedisFeedSnapshotStoreRoundTripsAgainstRedis(t *testing.T) {
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL == "" {
		t.Skip("set TEST_REDIS_URL to run feed snapshot integration tests against Redis")
	}

	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatalf("parse TEST_REDIS_URL: %v", err)
	}
	client := redis.NewClient(options)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("connect to test Redis: %v", err)
	}

	snapshot := models.FeedSnapshot{ID: uuid.NewString(), PostIDs: []string{uuid.NewString(), uuid.NewString()}}
	key := fmt.Sprintf("feed:integration-test:%s", snapshot.ID)
	store := NewRedisFeedSnapshotStore(client, time.Second)
	if err := store.Set(ctx, key, snapshot, time.Minute); err != nil {
		t.Fatalf("write feed snapshot to Redis: %v", err)
	}
	t.Cleanup(func() { _ = client.Del(context.Background(), key).Err() })

	got, err := store.Get(ctx, key)
	if err != nil {
		t.Fatalf("read feed snapshot from Redis: %v", err)
	}
	if got.ID != snapshot.ID || len(got.PostIDs) != len(snapshot.PostIDs) || got.PostIDs[0] != snapshot.PostIDs[0] || got.PostIDs[1] != snapshot.PostIDs[1] {
		t.Fatalf("Redis snapshot = %+v, want %+v", got, snapshot)
	}
}
