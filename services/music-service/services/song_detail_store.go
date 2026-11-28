package services

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresSongDetailStore struct {
	pool *pgxpool.Pool
}

func NewPostgresSongDetailStore(ctx context.Context, databaseURL string) (*PostgresSongDetailStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("configure song detail database: %w", err)
	}
	return &PostgresSongDetailStore{pool: pool}, nil
}

func (s *PostgresSongDetailStore) Close() {
	s.pool.Close()
}

func (s *PostgresSongDetailStore) ClearExpired(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		UPDATE CANCION
		SET spotify_detail = NULL, spotify_detail_market = NULL, spotify_detail_expires_at = NULL
		WHERE spotify_detail IS NOT NULL AND spotify_detail_expires_at <= NOW()
	`)
	if err != nil {
		return fmt.Errorf("clear expired song details: %w", err)
	}
	return nil
}
