package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/services/common/musictrack"
)

func TestEnsureTrackConcurrentPostgres(t *testing.T) {
	databaseURL := os.Getenv("MUSIC_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MUSIC_TEST_DATABASE_URL to run PostgreSQL integration test")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal("invalid MUSIC_TEST_DATABASE_URL")
	}
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("could not initialize test database")
	}
	defer admin.Close()
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		t.Fatal(err)
	}
	schema := "music_test_" + hex.EncodeToString(bytes)
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()
	testConfig := config.Copy()
	testConfig.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, testConfig)
	if err != nil {
		t.Fatalf("initialize test schema: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(ctx, `
		CREATE TABLE CANCION (id_cancion VARCHAR(64) PRIMARY KEY,
		  spotify_id VARCHAR(50), titulo VARCHAR(150), artista_nombre VARCHAR(150));
		CREATE TABLE PUBLICACION (id_cancion VARCHAR(64) REFERENCES CANCION(id_cancion))
	`); err != nil {
		t.Fatalf("create test tables: %v", err)
	}
	migration, err := os.ReadFile(filepath.Join("..", "..", "..", "supabase", "migrations", "20261128160000_unique_song_spotify_id.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(migration)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	const id = "1234567890123456789012"
	track := musictrack.Track{SpotifyID: id, Title: "Title", Artist: "Artist"}
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := db.Begin(ctx)
			if err != nil {
				errs <- err
				return
			}
			defer func() { _ = tx.Rollback(ctx) }()
			err = musictrack.EnsureTrack(ctx, func(ctx context.Context, query string, args ...any) error {
				_, err := tx.Exec(ctx, query, args...)
				return err
			}, track)
			if err == nil {
				err = tx.Commit(ctx)
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent insert: %v", err)
		}
	}
	var count int
	var title, artist string
	if err := db.QueryRow(ctx, `SELECT COUNT(*), MAX(titulo), MAX(artista_nombre) FROM CANCION WHERE spotify_id = $1`, id).Scan(&count, &title, &artist); err != nil {
		t.Fatal(err)
	}
	if count != 1 || title != track.Title || artist != track.Artist {
		t.Fatalf("count = %d, title = %q, artist = %q", count, title, artist)
	}
}
