package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func preferenceTestDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("MUSIC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MUSIC_TEST_DATABASE_URL to an isolated PostgreSQL instance")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(random[:])
	schema := "preference_test_" + id
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		admin.Close()
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Exec(ctx, `CREATE TABLE PREFERENCIA_MUSICAL (id_usuario VARCHAR(64) NOT NULL, tipo TEXT, spotify_id TEXT)`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile(filepath.Join("..", "..", "..", "supabase", "migrations", "20261129170000_music_preference_batch_outbox.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	return db, id
}

func TestPreferenceOutboxPostgres(t *testing.T) {
	db, _ := preferenceTestDatabase(t)
	ctx := context.Background()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO PREFERENCIA_MUSICAL VALUES ('u1','CANCION','song')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM music_preference_outbox`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback outbox count=%d error=%v", count, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO PREFERENCIA_MUSICAL VALUES ('u1','CANCION','song'), ('u1','ARTISTA','artist'), ('u2','GENERO','rock')`); err != nil {
		t.Fatal(err)
	}
	got, err := NewPostgresPreferenceBatchStore(db).GetBatch(ctx, []string{"u1", "u2", "missing"})
	if err != nil || len(got["u1"].Songs) != 1 || len(got["u1"].Artists) != 1 || len(got["u2"].Genres) != 1 || len(got["missing"].Songs) != 0 {
		t.Fatalf("batch=%#v error=%v", got, err)
	}
	if _, err := db.Exec(ctx, `UPDATE PREFERENCIA_MUSICAL SET id_usuario='u2' WHERE id_usuario='u1' AND tipo='ARTISTA'; DELETE FROM PREFERENCIA_MUSICAL WHERE id_usuario='u2' AND tipo='GENERO'`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM music_preference_outbox`).Scan(&count); err != nil || count != 6 {
		t.Fatalf("outbox count=%d error=%v", count, err)
	}
	if err := publishPreferenceOutbox(ctx, db, "amqp://%"); err == nil {
		t.Fatal("expected broker connection failure")
	}
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM music_preference_outbox`).Scan(&count); err != nil || count != 6 {
		t.Fatalf("failed publish lost outbox rows: count=%d error=%v", count, err)
	}
}

func preferenceTestRedis(t *testing.T, id string) *RedisSearchCache {
	t.Helper()
	url := os.Getenv("MUSIC_TEST_REDIS_URL")
	if url == "" {
		t.Skip("set MUSIC_TEST_REDIS_URL to an isolated Redis instance")
	}
	cache, err := NewRedisSearchCache(url)
	if err != nil {
		t.Fatal("invalid test Redis URL")
	}
	t.Cleanup(func() {
		key, version := preferenceCacheKeys(id)
		if err := cache.client.Del(context.Background(), key, version).Err(); err != nil {
			t.Errorf("clean test cache: %v", err)
		}
		_ = cache.Close()
	})
	return cache
}

func TestPreferenceCacheRedis(t *testing.T) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(random[:])
	cache := preferenceTestRedis(t, id)
	ctx := context.Background()
	value := UserPreferences{Songs: []string{"track"}, Artists: []string{}, Genres: []string{}}
	_, versions, err := cache.GetBatch(ctx, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.SetIfUnchanged(ctx, id, versions[id], value); err != nil {
		t.Fatal(err)
	}
	key, _ := preferenceCacheKeys(id)
	ttl, err := cache.client.TTL(ctx, key).Result()
	if err != nil || ttl <= 0 || ttl > 5*time.Minute {
		t.Fatalf("TTL=%v error=%v", ttl, err)
	}
	if err := cache.InvalidatePreferences(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := cache.SetIfUnchanged(ctx, id, versions[id], value); err != nil {
		t.Fatal(err)
	}
	data, versions, err := cache.GetBatch(ctx, []string{id})
	if err != nil || len(data) != 0 {
		t.Fatalf("stale write survived: %#v error=%v", data, err)
	}
	if err := cache.SetIfUnchanged(ctx, id, versions[id], value); err != nil {
		t.Fatal(err)
	}
	data, _, err = cache.GetBatch(ctx, []string{id})
	if err != nil || len(data[id].Songs) != 1 {
		t.Fatalf("fresh cache=%#v error=%v", data, err)
	}
}

func TestPreferenceEventsIntegration(t *testing.T) {
	rabbit := os.Getenv("MUSIC_TEST_RABBITMQ_URL")
	if rabbit == "" || os.Getenv("MUSIC_TEST_REDIS_URL") == "" {
		t.Skip("set isolated MUSIC_TEST_RABBITMQ_URL and MUSIC_TEST_REDIS_URL")
	}
	db, id := preferenceTestDatabase(t)
	cache := preferenceTestRedis(t, id)
	ctx := context.Background()
	service := NewPreferencesBatchService(NewPostgresPreferenceBatchStore(db), cache)
	initial, err := service.Get(ctx, []string{id}, nil)
	if err != nil || len(initial[id].Genres) != 0 {
		t.Fatalf("initial preferences=%#v error=%v", initial, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO PREFERENCIA_MUSICAL VALUES ($1,'GENERO','rock')`, id); err != nil {
		t.Fatal(err)
	}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); RunPreferenceEvents(workerCtx, db, cache, rabbit) }()
	defer func() { cancel(); <-done }()
	waitInvalidated := func(previousVersion string) string {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			data, versions, err := cache.GetBatch(ctx, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM music_preference_outbox`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if len(data) == 0 && versions[id] != "" && versions[id] != previousVersion && count == 0 {
				return versions[id]
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("event was not published and consumed")
		return ""
	}
	version := waitInvalidated("")
	afterInsert, err := service.Get(ctx, []string{id}, []string{"genero"})
	if err != nil || len(afterInsert[id].Genres) != 1 || afterInsert[id].Genres[0] != "rock" {
		t.Fatalf("preferences after insert=%#v error=%v", afterInsert, err)
	}
	if _, err := db.Exec(ctx, `UPDATE PREFERENCIA_MUSICAL SET spotify_id='jazz' WHERE id_usuario=$1`, id); err != nil {
		t.Fatal(err)
	}
	waitInvalidated(version)
	afterUpdate, err := service.Get(ctx, []string{id}, nil)
	if err != nil || len(afterUpdate[id].Genres) != 1 || afterUpdate[id].Genres[0] != "jazz" {
		t.Fatalf("preferences after update=%#v error=%v", afterUpdate, err)
	}
}
