package repositories

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type TrackRepository struct{ db *pgxpool.Pool }

func NewTrackRepository(db *pgxpool.Pool) *TrackRepository { return &TrackRepository{db: db} }

// EnsureTrack crea el registro mínimo que necesita PUBLICACION.id_cancion.
func (r *TrackRepository) EnsureTrack(ctx context.Context, spotifyID string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO CANCION (id_cancion, spotify_id) VALUES ($1, $1) ON CONFLICT (id_cancion) DO UPDATE SET spotify_id = EXCLUDED.spotify_id WHERE CANCION.spotify_id IS DISTINCT FROM EXCLUDED.spotify_id`, spotifyID)
	return err
}
