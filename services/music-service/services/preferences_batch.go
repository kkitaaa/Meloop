package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrTooManyUsers = errors.New("too many users")
	ErrInvalidBatch = errors.New("invalid preference batch")
)

type UserPreferences struct {
	Songs   []string `json:"cancion"`
	Artists []string `json:"artista"`
	Genres  []string `json:"genero"`
}

func emptyPreferences() UserPreferences {
	return UserPreferences{Songs: []string{}, Artists: []string{}, Genres: []string{}}
}

type PreferenceBatchStore interface {
	GetBatch(context.Context, []string) (map[string]UserPreferences, error)
}

type PreferenceBatchCache interface {
	GetBatch(context.Context, []string) (map[string]UserPreferences, map[string]string, error)
	SetIfUnchanged(context.Context, string, string, UserPreferences) error
}

type PreferencesBatchService struct {
	store PreferenceBatchStore
	cache PreferenceBatchCache
}

func NewPreferencesBatchService(store PreferenceBatchStore, cache PreferenceBatchCache) *PreferencesBatchService {
	return &PreferencesBatchService{store: store, cache: cache}
}

func (s *PreferencesBatchService) Get(ctx context.Context, ids, types []string) (map[string]UserPreferences, error) {
	if len(ids) > 200 {
		return nil, ErrTooManyUsers
	}
	if ids == nil {
		return nil, ErrInvalidBatch
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || strings.TrimSpace(id) != id || !utf8.ValidString(id) || utf8.RuneCountInString(id) > 64 {
			return nil, ErrInvalidBatch
		}
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	allowed := map[string]bool{}
	for _, kind := range types {
		if kind != "cancion" && kind != "artista" && kind != "genero" {
			return nil, ErrInvalidBatch
		}
		allowed[kind] = true
	}
	if len(unique) == 0 {
		return map[string]UserPreferences{}, nil
	}
	cached := map[string]UserPreferences{}
	versions := map[string]string{}
	cacheUsable := s.cache != nil
	if cacheUsable {
		var err error
		cached, versions, err = s.cache.GetBatch(ctx, unique)
		if err != nil {
			searchLogger.Warn("preference_batch_cache_read_failed", "error", err)
			cacheUsable = false
			cached = map[string]UserPreferences{}
		}
	}
	missing := make([]string, 0, len(unique))
	for _, id := range unique {
		if _, ok := cached[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		if s.store == nil {
			return nil, errors.New("preference database is not configured")
		}
		loaded, err := s.store.GetBatch(ctx, missing)
		if err != nil {
			return nil, fmt.Errorf("read preference batch: %w", err)
		}
		for _, id := range missing {
			value, ok := loaded[id]
			if !ok {
				value = emptyPreferences()
			}
			cached[id] = value
			if cacheUsable {
				if err := s.cache.SetIfUnchanged(ctx, id, versions[id], value); err != nil {
					searchLogger.Warn("preference_batch_cache_write_failed", "error", err)
				}
			}
		}
	}
	result := make(map[string]UserPreferences, len(unique))
	for _, id := range unique {
		value := cached[id]
		if len(allowed) > 0 {
			if !allowed["cancion"] {
				value.Songs = []string{}
			}
			if !allowed["artista"] {
				value.Artists = []string{}
			}
			if !allowed["genero"] {
				value.Genres = []string{}
			}
		}
		result[id] = value
	}
	return result, nil
}

type PostgresPreferenceBatchStore struct {
	pool *pgxpool.Pool
}

func NewPostgresPreferenceBatchStore(pool *pgxpool.Pool) *PostgresPreferenceBatchStore {
	return &PostgresPreferenceBatchStore{pool: pool}
}

func (s *PostgresPreferenceBatchStore) GetBatch(ctx context.Context, ids []string) (map[string]UserPreferences, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id_usuario, UPPER(TRIM(tipo)), TRIM(spotify_id)
		FROM PREFERENCIA_MUSICAL
		WHERE id_usuario = ANY($1::varchar[])
		  AND tipo IS NOT NULL AND spotify_id IS NOT NULL AND TRIM(spotify_id) <> ''
		ORDER BY id_usuario, tipo, spotify_id
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]UserPreferences, len(ids))
	for _, id := range ids {
		result[id] = emptyPreferences()
	}
	for rows.Next() {
		var id, kind, value string
		if err := rows.Scan(&id, &kind, &value); err != nil {
			return nil, err
		}
		preferences := result[id]
		switch kind {
		case "CANCION", "SONG", "TRACK":
			preferences.Songs = append(preferences.Songs, value)
		case "ARTISTA", "ARTIST":
			preferences.Artists = append(preferences.Artists, value)
		case "GENERO", "GENRE":
			preferences.Genres = append(preferences.Genres, value)
		}
		result[id] = preferences
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
