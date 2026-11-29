ALTER TABLE reporte
    ADD COLUMN IF NOT EXISTS escalated_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS previous_moderator_id VARCHAR(64);

CREATE INDEX IF NOT EXISTS idx_reporte_escalado
    ON reporte (fecha_creacion, id_reporte)
    WHERE LOWER(estado) = 'escalado';
