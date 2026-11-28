package repositories

import (
	"context"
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
		t.Skip("set TEST_DATABASE_URL to run feed integration tests against migrated Supabase PostgreSQL")
	}

	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test PostgreSQL connection: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get test PostgreSQL connection: %v", err)
	}
	defer sqlDB.Close()

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin feed integration transaction: %v", tx.Error)
	}
	defer tx.Rollback()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	repository := NewPostgresFeedRepository(tx, 3*time.Second)
	userID := uuid.NewString()
	publicAuthorID := uuid.NewString()
	friendAuthorID := uuid.NewString()
	privateAuthorID := uuid.NewString()
	blockedAuthorID := uuid.NewString()
	suspendedAuthorID := uuid.NewString()

	insertUser := func(id string, createdAt time.Time, suspended bool) {
		t.Helper()
		if err := tx.WithContext(ctx).Exec(`
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash, fecha_creacion, suspendido)
			VALUES (?, ?, ?, 'integration-test-hash', ?, ?)
		`, id, "feed-test-"+id, id+"@feed-test.invalid", createdAt, suspended).Error; err != nil {
			t.Fatalf("insert feed integration user: %v", err)
		}
	}
	now := time.Now().UTC()
	for _, user := range []struct {
		id        string
		createdAt time.Time
		suspended bool
	}{
		{userID, now, false},
		{publicAuthorID, now.Add(-time.Hour), false},
		{friendAuthorID, now.Add(-time.Hour), false},
		{privateAuthorID, now.Add(-time.Hour), false},
		{blockedAuthorID, now.Add(-time.Hour), false},
		{suspendedAuthorID, now.Add(-time.Hour), true},
	} {
		insertUser(user.id, user.createdAt, user.suspended)
	}

	insertPrivacy := func(authorID, visibility string) {
		t.Helper()
		if err := tx.WithContext(ctx).Exec(`
			INSERT INTO configuracion_privacidad (id_privacidad, id_usuario, visibilidad_publicaciones)
			VALUES (?, ?, ?)
		`, uuid.NewString(), authorID, visibility).Error; err != nil {
			t.Fatalf("insert feed integration privacy: %v", err)
		}
	}
	insertPrivacy(friendAuthorID, "AMIGOS")
	insertPrivacy(privateAuthorID, "PRIVADO")

	if err := tx.WithContext(ctx).Exec(`
		INSERT INTO amistad (id_amistad, id_usuario_1, id_usuario_2, estado)
		VALUES (?, ?, ?, 'ACEPTADA')
	`, uuid.NewString(), userID, friendAuthorID).Error; err != nil {
		t.Fatalf("insert accepted feed integration friendship: %v", err)
	}
	if err := tx.WithContext(ctx).Exec(`
		INSERT INTO bloqueo (id_bloqueo, id_usuario_bloqueador, id_usuario_bloqueado)
		VALUES (?, ?, ?)
	`, uuid.NewString(), userID, blockedAuthorID).Error; err != nil {
		t.Fatalf("insert feed integration block: %v", err)
	}

	postIDs := map[string]string{
		"public":    uuid.NewString(),
		"friend":    uuid.NewString(),
		"private":   uuid.NewString(),
		"blocked":   uuid.NewString(),
		"suspended": uuid.NewString(),
		"old":       uuid.NewString(),
	}
	insertPost := func(postID, authorID string, createdAt time.Time) {
		t.Helper()
		if err := tx.WithContext(ctx).Exec(`
			INSERT INTO publicacion (id_publicacion, id_usuario, texto, fecha_creacion)
			VALUES (?, ?, ?, ?)
		`, postID, authorID, "feed integration "+postID, createdAt).Error; err != nil {
			t.Fatalf("insert feed integration post: %v", err)
		}
	}
	insertPost(postIDs["public"], publicAuthorID, now.Add(-time.Hour))
	insertPost(postIDs["friend"], friendAuthorID, now.Add(-2*time.Hour))
	insertPost(postIDs["private"], privateAuthorID, now.Add(-3*time.Hour))
	insertPost(postIDs["blocked"], blockedAuthorID, now.Add(-4*time.Hour))
	insertPost(postIDs["suspended"], suspendedAuthorID, now.Add(-5*time.Hour))
	insertPost(postIDs["old"], publicAuthorID, now.Add(-8*24*time.Hour))

	candidates, err := repository.ListCandidates(ctx, userID, []string{postIDs["private"]})
	if err != nil {
		t.Fatalf("query feed candidates: %v", err)
	}
	candidateIDs := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		candidateIDs[candidate.ID] = struct{}{}
	}
	for _, id := range []string{postIDs["public"], postIDs["friend"], postIDs["blocked"]} {
		if _, exists := candidateIDs[id]; !exists {
			t.Errorf("candidate set omits expected post %s", id)
		}
	}
	for _, id := range []string{postIDs["private"], postIDs["suspended"], postIDs["old"]} {
		if _, exists := candidateIDs[id]; exists {
			t.Errorf("candidate set includes filtered post %s", id)
		}
	}

	authors, err := repository.ExcludeBlockedAuthors(ctx, userID, []string{publicAuthorID, friendAuthorID, blockedAuthorID})
	if err != nil {
		t.Fatalf("query blocked feed authors: %v", err)
	}
	allowedAuthors := make(map[string]struct{}, len(authors))
	for _, authorID := range authors {
		allowedAuthors[authorID] = struct{}{}
	}
	for _, authorID := range []string{publicAuthorID, friendAuthorID} {
		if _, exists := allowedAuthors[authorID]; !exists {
			t.Errorf("block filter omitted allowed author %s", authorID)
		}
	}
	if _, exists := allowedAuthors[blockedAuthorID]; exists {
		t.Errorf("block filter retained blocked author %s", blockedAuthorID)
	}

	details, err := repository.GetPostsByIDs(ctx, userID, []string{postIDs["private"], postIDs["public"]})
	if err != nil {
		t.Fatalf("query feed post details: %v", err)
	}
	if len(details) != 1 || details[0].ID != postIDs["public"] {
		t.Fatalf("visible post details = %#v, want only public post %s", details, postIDs["public"])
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
