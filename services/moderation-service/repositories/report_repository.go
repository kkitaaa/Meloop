package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/moderation-service/models"
)

var ErrReportNotFound = errors.New("report not found")
var ErrInvalidTransition = errors.New("invalid report status transition")
var ErrAlreadyAssigned = errors.New("report was already assigned")
var ErrReportStatusConflict = errors.New("report status changed concurrently")
var ErrNotAssignedModerator = errors.New("report is not assigned to moderator")
var ErrConflictOfInterest = errors.New("moderator owns reported content")
var ErrResolutionRequired = errors.New("resolution and note are required")
var ErrInvalidResolution = errors.New("invalid report resolution")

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
		SELECT r.id_reporte, COALESCE(r.motivo, ''), r.tipo_objetivo, LOWER(COALESCE(r.estado, '')),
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
			LOWER(COALESCE(r.estado, '')), r.resolution, r.tipo_objetivo,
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
		&report.ID, &report.Reason, &reporterDetails, &report.Status, &report.Resolution, &report.TargetType,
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
		SELECT from_status, to_status, actor_id, COALESCE(note, ''), created_at
		FROM report_history
		WHERE report_id = $1
		ORDER BY created_at ASC, id ASC
	`, reportID)
	if err != nil {
		return nil, fmt.Errorf("list report status history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry models.StatusChange
		if err := rows.Scan(&entry.PreviousStatus, &entry.Status, &entry.ModeratorID, &entry.Note, &entry.ChangedAt); err != nil {
			return nil, fmt.Errorf("scan report status history: %w", err)
		}
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate report status history: %w", err)
	}
	return result, nil
}

func (r *ReportRepository) UpdateStatus(
	ctx context.Context,
	reportID, actorID, targetStatus, note, resolution string,
) (models.ReportStatusResult, error) {
	if r.pool == nil {
		return models.ReportStatusResult{}, errors.New("database pool is not initialized")
	}

	targetStatus = strings.ToLower(strings.TrimSpace(targetStatus))
	note = strings.TrimSpace(note)
	resolution = strings.ToLower(strings.TrimSpace(resolution))
	dbStatus, ok := map[string]string{
		"pendiente":   "PENDIENTE",
		"en_revision": "EN_REVISION",
		"resuelto":    "RESUELTO",
		"escalado":    "ESCALADO",
	}[targetStatus]
	if !ok {
		return models.ReportStatusResult{}, ErrInvalidTransition
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.ReportStatusResult{}, fmt.Errorf("begin report status update: %w", err)
	}
	defer tx.Rollback(ctx)

	var currentStatus string
	var version int
	var assignedModeratorID, reportedUserID *string
	err = tx.QueryRow(ctx, `
		SELECT r.estado, r.version, r.id_moderador_asignado,
			COALESCE(p.id_usuario, c.id_usuario)
		FROM reporte r
		LEFT JOIN publicacion p
			ON LOWER(r.tipo_objetivo) IN ('post', 'publicacion')
			AND p.id_publicacion::TEXT = r.id_objetivo
		LEFT JOIN comentario c
			ON LOWER(r.tipo_objetivo) IN ('comment', 'comentario')
			AND c.id_comentario::TEXT = r.id_objetivo
		WHERE r.id_reporte = $1
	`, reportID).Scan(&currentStatus, &version, &assignedModeratorID, &reportedUserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ReportStatusResult{}, ErrReportNotFound
	}
	if err != nil {
		return models.ReportStatusResult{}, fmt.Errorf("read report before status update: %w", err)
	}

	fromStatus := strings.ToLower(currentStatus)
	if err := validateStatusChange(fromStatus, targetStatus, actorID, assignedModeratorID, reportedUserID, note, resolution); err != nil {
		return models.ReportStatusResult{}, err
	}
	var resultResolution *string
	if targetStatus == "resuelto" {
		resultResolution = &resolution
	}

	command, err := tx.Exec(ctx, `
		UPDATE reporte
		SET estado = $3,
			id_moderador_asignado = CASE
				WHEN $3 = 'EN_REVISION' THEN $4
				WHEN $3 = 'PENDIENTE' THEN NULL
				ELSE id_moderador_asignado
			END,
			resolution = CASE WHEN $3 = 'RESUELTO' THEN $6 ELSE resolution END,
			version = version + 1
		WHERE id_reporte = $1
			AND version = $2
			AND UPPER(estado) = $5
			AND ($3 <> 'EN_REVISION' OR id_moderador_asignado IS NULL)
	`, reportID, version, dbStatus, actorID, strings.ToUpper(fromStatus), resultResolution)
	if err != nil {
		return models.ReportStatusResult{}, fmt.Errorf("update report status: %w", err)
	}
	if command.RowsAffected() == 0 {
		if targetStatus == "en_revision" {
			return models.ReportStatusResult{}, ErrAlreadyAssigned
		}
		return models.ReportStatusResult{}, ErrReportStatusConflict
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO report_history (report_id, actor_id, from_status, to_status, note)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''))
	`, reportID, actorID, fromStatus, targetStatus, note)
	if err != nil {
		return models.ReportStatusResult{}, fmt.Errorf("record report status history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return models.ReportStatusResult{}, fmt.Errorf("commit report status update: %w", err)
	}
	return models.ReportStatusResult{ID: reportID, Status: targetStatus, Resolution: resultResolution}, nil
}

func validStatusTransition(fromStatus, toStatus string) bool {
	switch toStatus {
	case "en_revision":
		return fromStatus == "pendiente"
	case "pendiente", "resuelto":
		return fromStatus == "en_revision"
	case "escalado":
		return fromStatus == "pendiente" || fromStatus == "en_revision"
	default:
		return false
	}
}

func validateStatusChange(
	fromStatus, toStatus, actorID string,
	assignedModeratorID, reportedUserID *string,
	note, resolution string,
) error {
	if toStatus == "en_revision" && (fromStatus == "en_revision" || assignedModeratorID != nil) {
		return ErrAlreadyAssigned
	}
	if !validStatusTransition(fromStatus, toStatus) {
		return ErrInvalidTransition
	}
	if (toStatus == "en_revision" || toStatus == "resuelto") &&
		reportedUserID != nil && *reportedUserID == actorID {
		return ErrConflictOfInterest
	}
	if toStatus == "pendiente" || toStatus == "resuelto" {
		if assignedModeratorID == nil || *assignedModeratorID != actorID {
			return ErrNotAssignedModerator
		}
	}
	if toStatus == "resuelto" {
		if resolution != "accion_aplicada" && resolution != "descartado" {
			return ErrInvalidResolution
		}
		if note == "" {
			return ErrResolutionRequired
		}
	}
	return nil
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
