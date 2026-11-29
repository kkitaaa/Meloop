ALTER TABLE reporte
    ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS resolution VARCHAR(50);

CREATE TABLE IF NOT EXISTS report_history (
    id BIGSERIAL PRIMARY KEY,
    report_id VARCHAR(64) NOT NULL REFERENCES reporte(id_reporte) ON DELETE CASCADE,
    actor_id VARCHAR(64),
    from_status VARCHAR(50),
    to_status VARCHAR(50) NOT NULL,
    note TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_report_history_report_created
    ON report_history (report_id, created_at, id);

INSERT INTO report_history (report_id, actor_id, from_status, to_status, created_at)
SELECT h.id_reporte, h.id_moderador, LOWER(h.estado_anterior), LOWER(h.estado_nuevo), h.fecha_creacion
FROM historial_estado_reporte h
WHERE NOT EXISTS (
    SELECT 1
    FROM report_history rh
    WHERE rh.report_id = h.id_reporte
        AND rh.created_at = h.fecha_creacion
        AND rh.from_status IS NOT DISTINCT FROM LOWER(h.estado_anterior)
        AND rh.to_status = LOWER(h.estado_nuevo)
);
