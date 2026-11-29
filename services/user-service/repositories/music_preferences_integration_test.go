package repositories

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/user-service/models"
)

func TestMusicPreferencesPostgresDuplicatesAndLimit(t *testing.T) {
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
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	schema := "music_pref_test_" + hex.EncodeToString(random)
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
		t.Fatal("could not initialize test schema")
	}
	defer db.Close()
	if _, err := db.Exec(ctx, `
		CREATE TABLE PREFERENCIA_MUSICAL (
		  id_preferencia VARCHAR(64) PRIMARY KEY,
		  id_usuario VARCHAR(64) NOT NULL,
		  tipo VARCHAR(30), spotify_id VARCHAR(50), nombre TEXT,
		  artwork_url TEXT, fecha_creacion TIMESTAMPTZ DEFAULT NOW()
		)
	`); err != nil {
		t.Fatalf("create test table: %v", err)
	}
	repo := NewMusicPreferencesRepository(db)
	t.Run("concurrent duplicates", func(t *testing.T) {
		request := &models.AddMusicPreferenceRequest{Type: "artist", ItemID: "artist-1", Name: "Artist"}
		results := make(chan error, 3)
		var wg sync.WaitGroup
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := repo.AddMusicPreference(ctx, "duplicate-user", request, nil, models.MusicPreferenceLimit)
				results <- err
			}()
		}
		wg.Wait()
		close(results)
		successes, duplicates := 0, 0
		for err := range results {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrMusicPreferenceExists):
				duplicates++
			default:
				t.Errorf("unexpected insert error: %v", err)
			}
		}
		if successes != 1 || duplicates != 2 {
			t.Fatalf("successes = %d, duplicates = %d", successes, duplicates)
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM PREFERENCIA_MUSICAL WHERE id_usuario = $1 AND spotify_id = $2`, "duplicate-user", request.ItemID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("stored duplicates = %d, want 1", count)
		}
	})
	t.Run("category limit", func(t *testing.T) {
		for i := 0; i < models.MusicPreferenceLimit; i++ {
			request := &models.AddMusicPreferenceRequest{Type: "artist", ItemID: fmt.Sprintf("artist-%d", i), Name: "Artist"}
			if _, err := repo.AddMusicPreference(ctx, "limit-user", request, nil, models.MusicPreferenceLimit); err != nil {
				t.Fatalf("add artist %d: %v", i, err)
			}
		}
		request := &models.AddMusicPreferenceRequest{Type: "artist", ItemID: "one-too-many", Name: "Artist"}
		if _, err := repo.AddMusicPreference(ctx, "limit-user", request, nil, models.MusicPreferenceLimit); !errors.Is(err, ErrMusicPreferenceLimit) {
			t.Fatalf("limit error = %v", err)
		}
		preferences, err := repo.GetMusicPreferences(ctx, "limit-user")
		if err != nil {
			t.Fatal(err)
		}
		if len(preferences.Preferences.Artists) != models.MusicPreferenceLimit {
			t.Fatalf("artists = %d, want %d", len(preferences.Preferences.Artists), models.MusicPreferenceLimit)
		}
		genre := &models.AddMusicPreferenceRequest{Type: "genre", ItemID: "rock", Name: "Rock"}
		if _, err := repo.AddMusicPreference(ctx, "limit-user", genre, nil, models.MusicPreferenceLimit); err != nil {
			t.Fatalf("limit must not affect other categories: %v", err)
		}
	})
}
