package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/moderation-service/models"
)

var ErrSanctionUserNotFound = errors.New("sanction user not found")
var ErrSanctionTooLow = errors.New("sanction is below the required severity")
var ErrInvalidSanction = errors.New("invalid sanction level")

type SanctionRepository struct{ pool *pgxpool.Pool }

func NewSanctionRepository(pool *pgxpool.Pool) *SanctionRepository {
	return &SanctionRepository{pool: pool}
}

func (r *SanctionRepository) History(ctx context.Context, userID string) ([]models.UserSanction, error) {
	rows, err := r.pool.Query(ctx, `SELECT id::text,user_id,level,report_id,issued_by,reason,starts_at,ends_at,created_at FROM sanctions WHERE user_id=$1 ORDER BY created_at DESC,id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("query sanctions: %w", err)
	}
	defer rows.Close()
	result := make([]models.UserSanction, 0)
	for rows.Next() {
		var item models.UserSanction
		if err := rows.Scan(&item.ID, &item.UserID, &item.Level, &item.ReportID, &item.IssuedBy, &item.Reason, &item.StartsAt, &item.EndsAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *SanctionRepository) Suggested(ctx context.Context, userID string) (string, error) {
	var latest string
	err := r.pool.QueryRow(ctx, `SELECT level FROM sanctions WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, userID).Scan(&latest)
	if errors.Is(err, pgx.ErrNoRows) {
		return "warning", nil
	}
	if err != nil {
		return "", err
	}
	return nextSanction(latest)
}

func nextSanction(level string) (string, error) {
	switch level {
	case "warning":
		return "temp_restriction", nil
	case "temp_restriction", "suspension":
		return "suspension", nil
	default:
		return "", ErrInvalidSanction
	}
}

func severity(level string) int {
	switch level {
	case "warning":
		return 1
	case "temp_restriction":
		return 2
	case "suspension":
		return 3
	default:
		return 0
	}
}

func (r *SanctionRepository) Apply(ctx context.Context, userID, actorID, level, reason string, reportID *string, duration time.Duration) (models.UserSanction, error) {
	var result models.UserSanction
	if severity(level) == 0 {
		return result, ErrInvalidSanction
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	var userExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usuario WHERE id_usuario=$1)`, userID).Scan(&userExists); err != nil {
		return result, err
	}
	if !userExists {
		return result, ErrSanctionUserNotFound
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, userID); err != nil {
		return result, err
	}
	var last string
	err = tx.QueryRow(ctx, `SELECT level FROM sanctions WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, userID).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	minimum := 1
	if last != "" {
		minimum = severity(last)
	}
	if severity(level) < minimum {
		return result, ErrSanctionTooLow
	}
	now := time.Now().UTC()
	var endsAt *time.Time
	if level == "temp_restriction" {
		if duration <= 0 {
			duration = 7 * 24 * time.Hour
		}
		end := now.Add(duration)
		endsAt = &end
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sanctions(user_id,level,report_id,issued_by,reason,starts_at,ends_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, userID, level, reportID, actorID, reason, now, endsAt); err != nil {
		return result, err
	}
	if level == "temp_restriction" {
		if _, err := tx.Exec(ctx, `UPDATE usuario SET posting_restricted_until=$2 WHERE id_usuario=$1`, userID, *endsAt); err != nil {
			return result, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT id::text,user_id,level,report_id,issued_by,reason,starts_at,ends_at,created_at FROM sanctions WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, userID).Scan(&result.ID, &result.UserID, &result.Level, &result.ReportID, &result.IssuedBy, &result.Reason, &result.StartsAt, &result.EndsAt, &result.CreatedAt)
	if err != nil {
		return result, err
	}
	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	return result, nil
}

func (r *SanctionRepository) ClearExpiredRestrictions(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `UPDATE usuario SET posting_restricted_until=NULL WHERE posting_restricted_until IS NOT NULL AND posting_restricted_until<=NOW()`)
	return err
}
