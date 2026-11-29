package repositories

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/music-service/models"
)

var ErrDuplicate = errors.New("preference already exists")
var ErrLimit = errors.New("preference limit reached")

type PreferenceRepository struct{ db *pgxpool.Pool }

func NewPreferenceRepository(db *pgxpool.Pool) *PreferenceRepository {
	return &PreferenceRepository{db: db}
}

func (r *PreferenceRepository) Add(ctx context.Context, userID, kind, spotifyID string, limit int) (models.Preference, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return models.Preference{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, userID, kind); err != nil {
		return models.Preference{}, err
	}
	var count int
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM PREFERENCIA_MUSICAL WHERE id_usuario=$1 AND tipo=$2 AND spotify_id=$3)`, userID, kind, spotifyID).Scan(&exists); err != nil {
		return models.Preference{}, err
	}
	if exists {
		return models.Preference{}, ErrDuplicate
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM PREFERENCIA_MUSICAL WHERE id_usuario=$1 AND tipo=$2`, userID, kind).Scan(&count); err != nil {
		return models.Preference{}, err
	}
	if count >= limit {
		return models.Preference{}, ErrLimit
	}
	var p models.Preference
	err = tx.QueryRow(ctx, `INSERT INTO PREFERENCIA_MUSICAL (id_usuario,tipo,spotify_id) VALUES ($1,$2,$3) RETURNING id_preferencia,id_usuario,tipo,spotify_id`, userID, kind, spotifyID).Scan(&p.ID, &p.UserID, &p.Type, &p.SpotifyID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return p, ErrDuplicate
	}
	if err != nil {
		return p, err
	}
	return p, tx.Commit(ctx)
}

func (r *PreferenceRepository) List(ctx context.Context, userID, kind string) ([]models.Preference, error) {
	query := `SELECT id_preferencia,id_usuario,tipo,spotify_id FROM PREFERENCIA_MUSICAL WHERE id_usuario=$1`
	args := []any{userID}
	if kind != "" {
		query += ` AND tipo=$2`
		args = append(args, kind)
	}
	query += ` ORDER BY id_preferencia`
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.Preference{}
	for rows.Next() {
		var p models.Preference
		if err := rows.Scan(&p.ID, &p.UserID, &p.Type, &p.SpotifyID); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (r *PreferenceRepository) Count(ctx context.Context, userID, kind string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM PREFERENCIA_MUSICAL WHERE id_usuario=$1 AND tipo=$2`, userID, kind).Scan(&count)
	return count, err
}

func (r *PreferenceRepository) Delete(ctx context.Context, userID string, id int64) (bool, error) {
	command, err := r.db.Exec(ctx, `DELETE FROM PREFERENCIA_MUSICAL WHERE id_preferencia=$1 AND id_usuario=$2`, id, userID)
	if err != nil {
		return false, err
	}
	return command.RowsAffected() > 0, nil
}
