package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/moderation-service/models"
)

var ErrReportNotFound = errors.New("report not found")

type ReportFilter struct {
	Status     string
	TargetType string
	Reason     string
	Limit      int
	CursorDue  *time.Time
	CursorID   string
}

type ReportRepository struct {
	pool *pgxpool.Pool
}

func NewReportRepository(pool *pgxpool.Pool) *ReportRepository {
	return &ReportRepository{pool: pool}
}

func (r *ReportRepository) List(ctx context.Context, userID, role string, filter ReportFilter) ([]models.ReportListItem, error) {
	if r.pool == nil {
		return nil, errors.New("database pool is not initialized")
	}
	query := `
		SELECT r.id_reporte, COALESCE(r.motivo, ''), r.tipo_objetivo, COALESCE(r.estado, ''),
			COALESCE(NULLIF(r.snapshot, '{}'::jsonb), jsonb_build_object(
				'text', COALESCE(p.texto, c.texto, ''),
				'media_url', p.url_multimedia,
				'created_at', COALESCE(p.fecha_creacion, c.fecha_creacion)
			))::text,
			r.fecha_creacion, r.fecha_limite,
			am.id_usuario, am.username,
			COALESCE(p.id_usuario, c.id_usuario)
		FROM reporte r
		LEFT JOIN publicacion p
			ON LOWER(r.tipo_objetivo) IN ('post', 'publicacion')
			AND p.id_publicacion::TEXT = r.id_objetivo
		LEFT JOIN comentario c
			ON LOWER(r.tipo_objetivo) IN ('comment', 'comentario')
			AND c.id_comentario::TEXT = r.id_objetivo
		LEFT JOIN usuario am ON am.id_usuario = r.id_moderador_asignado
		WHERE ($1 = '' OR UPPER(r.estado) = UPPER($1))
			AND ($2 = '' OR LOWER(r.tipo_objetivo) = LOWER($2))
			AND ($3 = '' OR r.motivo ILIKE '%' || $3 || '%')
			AND ($4::timestamptz IS NULL OR (r.fecha_limite, r.id_reporte) > ($4, $5))
			AND ($6 = 'admin' OR (
				COALESCE(p.id_usuario, c.id_usuario) IS NOT NULL
				AND COALESCE(p.id_usuario, c.id_usuario) <> $7
			))
		ORDER BY r.fecha_limite ASC, r.id_reporte ASC
		LIMIT $8
	`
	rows, err := r.pool.Query(ctx, query,
		filter.Status, filter.TargetType, filter.Reason, filter.CursorDue, filter.CursorID,
		role, userID, filter.Limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list moderation reports: %w", err)
	}
	defer rows.Close()

	reports := make([]models.ReportListItem, 0)
	for rows.Next() {
		var report models.ReportListItem
		var snapshot string
		var assignedID, assignedUsername, reportedUserID *string
		if err := rows.Scan(
			&report.ID, &report.Reason, &report.TargetType, &report.Status, &snapshot,
			&report.CreatedAt, &report.DueAt, &assignedID, &assignedUsername, &reportedUserID,
		); err != nil {
			return nil, fmt.Errorf("scan moderation report: %w", err)
		}
		report.Preview, err = snapshotPreview(snapshot, 140)
		if err != nil {
			return nil, fmt.Errorf("decode moderation report snapshot: %w", err)
		}
		report.Overdue = report.DueAt.Before(time.Now())
		report.CanAct = reportedUserID != nil && *reportedUserID != userID
		if assignedID != nil {
			report.AssignedModerator = &models.ModeratorAssignment{ID: *assignedID, Username: valueOrEmpty(assignedUsername)}
		}
		reports = append(reports, report)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate moderation reports: %w", err)
	}
	return reports, nil
}

func (r *ReportRepository) Detail(ctx context.Context, reportID, userID, role string) (models.ReportDetail, error) {
	if r.pool == nil {
		return models.ReportDetail{}, errors.New("database pool is not initialized")
	}
	var report models.ReportDetail
	var snapshot string
	var reporterDetails *string
	var assignedID, assignedUsername, reportedUserID *string
	err := r.pool.QueryRow(ctx, `
		SELECT r.id_reporte, COALESCE(r.motivo, ''), COALESCE(r.detalle, ''),
			COALESCE(r.estado, ''), r.tipo_objetivo,
			COALESCE(NULLIF(r.snapshot, '{}'::jsonb), jsonb_build_object(
				'text', COALESCE(p.texto, c.texto, ''),
				'media_url', p.url_multimedia,
				'created_at', COALESCE(p.fecha_creacion, c.fecha_creacion)
			))::text,
			r.fecha_creacion, r.fecha_limite,
			rp.id_usuario, rp.username,
			am.id_usuario, am.username,
			COALESCE(p.id_usuario, c.id_usuario),
			(SELECT COUNT(*) FROM reporte other
				WHERE other.id_reporte <> r.id_reporte
					AND LOWER(other.tipo_objetivo) = LOWER(r.tipo_objetivo)
					AND other.id_objetivo = r.id_objetivo)
		FROM reporte r
		JOIN usuario rp ON rp.id_usuario = r.id_usuario
		LEFT JOIN publicacion p
			ON LOWER(r.tipo_objetivo) IN ('post', 'publicacion')
			AND p.id_publicacion::TEXT = r.id_objetivo
		LEFT JOIN comentario c
			ON LOWER(r.tipo_objetivo) IN ('comment', 'comentario')
			AND c.id_comentario::TEXT = r.id_objetivo
		LEFT JOIN usuario am ON am.id_usuario = r.id_moderador_asignado
		WHERE r.id_reporte = $1
			AND ($2 = 'admin' OR (
				COALESCE(p.id_usuario, c.id_usuario) IS NOT NULL
				AND COALESCE(p.id_usuario, c.id_usuario) <> $3
			))
	`, reportID, role, userID).Scan(
		&report.ID, &report.Reason, &reporterDetails, &report.Status, &report.TargetType,
		&snapshot, &report.CreatedAt, &report.DueAt,
		&report.Reporter.ID, &report.Reporter.Username,
		&assignedID, &assignedUsername, &reportedUserID, &report.OtherReportsCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ReportDetail{}, ErrReportNotFound
	}
	if err != nil {
		return models.ReportDetail{}, fmt.Errorf("get moderation report: %w", err)
	}
	report.ReporterDetails = valueOrEmpty(reporterDetails)
	report.Snapshot = json.RawMessage(snapshot)
	if !json.Valid(report.Snapshot) {
		return models.ReportDetail{}, errors.New("moderation report snapshot is invalid JSON")
	}
	if assignedID != nil {
		report.AssignedModerator = &models.ModeratorAssignment{ID: *assignedID, Username: valueOrEmpty(assignedUsername)}
	}
	report.ReportedUserID = reportedUserID
	report.SanctionHistory, err = r.sanctionHistory(ctx, reportedUserID)
	if err != nil {
		return models.ReportDetail{}, err
	}
	report.StatusHistory, err = r.statusHistory(ctx, reportID)
	if err != nil {
		return models.ReportDetail{}, err
	}
	return report, nil
}

func (r *ReportRepository) sanctionHistory(ctx context.Context, userID *string) ([]models.Sanction, error) {
	result := make([]models.Sanction, 0)
	if userID == nil {
		return result, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id_accion, COALESCE(tipo_accion, ''), COALESCE(motivo, ''), fecha_creacion
		FROM accion_moderacion
		WHERE id_usuario_afectado = $1
			AND UPPER(COALESCE(tipo_accion, '')) NOT IN ('REVISION', 'REVIEW')
		ORDER BY fecha_creacion DESC, id_accion DESC
	`, *userID)
	if err != nil {
		return nil, fmt.Errorf("list user sanction history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry models.Sanction
		if err := rows.Scan(&entry.ID, &entry.Type, &entry.Reason, &entry.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan sanction history: %w", err)
		}
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sanction history: %w", err)
	}
	return result, nil
}

func (r *ReportRepository) statusHistory(ctx context.Context, reportID string) ([]models.StatusChange, error) {
	result := make([]models.StatusChange, 0)
	rows, err := r.pool.Query(ctx, `
		SELECT estado_anterior, estado_nuevo, id_moderador, fecha_creacion
		FROM historial_estado_reporte
		WHERE id_reporte = $1
		ORDER BY fecha_creacion ASC, id_historial ASC
	`, reportID)
	if err != nil {
		return nil, fmt.Errorf("list report status history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry models.StatusChange
		if err := rows.Scan(&entry.PreviousStatus, &entry.Status, &entry.ModeratorID, &entry.ChangedAt); err != nil {
			return nil, fmt.Errorf("scan report status history: %w", err)
		}
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate report status history: %w", err)
	}
	return result, nil
}

func snapshotPreview(snapshot string, maxRunes int) (string, error) {
	var content struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(snapshot), &content); err != nil {
		return "", err
	}
	runes := []rune(content.Text)
	if len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	return string(runes), nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
