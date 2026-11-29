package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AutomaticReportService struct {
	db       *pgxpool.Pool
	detector Detector
}

func NewAutomaticReportService(db *pgxpool.Pool, detector Detector) *AutomaticReportService {
	return &AutomaticReportService{db: db, detector: detector}
}

func (s *AutomaticReportService) Process(ctx context.Context, targetType, targetID string) error {
	var text string
	query := `SELECT texto FROM publicacion WHERE id_publicacion::text=$1`
	if targetType == "comment" {
		query = `SELECT texto FROM comentario WHERE id_comentario::text=$1`
	}
	if err := s.db.QueryRow(ctx, query, targetID).Scan(&text); err != nil {
		return fmt.Errorf("load %s content: %w", targetType, err)
	}
	flagged, category := s.detector.Analyze(text)
	if !flagged {
		return nil
	}
	snapshot, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, targetType, targetID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO reporte (id_reporte,id_usuario,id_objetivo,motivo,tipo_objetivo,detalle,snapshot,estado,fecha_creacion,fecha_limite)
		SELECT gen_random_uuid()::text,NULL,$1,'auto_detected',$2,$3,$4::jsonb,'PENDIENTE',NOW(),NOW()+INTERVAL '24 hours'
		WHERE NOT EXISTS (SELECT 1 FROM reporte WHERE id_objetivo=$1 AND LOWER(tipo_objetivo)=LOWER($2) AND LOWER(estado) IN ('pendiente','en_revision','escalado'))`, targetID, targetType, category, string(snapshot))
	if err != nil {
		return fmt.Errorf("create automatic moderation report: %w", err)
	}
	return tx.Commit(ctx)
}

var ErrInvalidContentEvent = errors.New("invalid content event")
