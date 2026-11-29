ALTER TABLE reporte
    ALTER COLUMN id_objetivo TYPE VARCHAR(64) USING id_objetivo::TEXT,
    ADD COLUMN IF NOT EXISTS tipo_objetivo VARCHAR(30),
    ADD COLUMN IF NOT EXISTS detalle TEXT,
    ADD COLUMN IF NOT EXISTS snapshot JSONB NOT NULL DEFAULT '{}'::JSONB,
    ADD COLUMN IF NOT EXISTS fecha_creacion TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN IF NOT EXISTS fecha_limite TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    ADD COLUMN IF NOT EXISTS id_moderador_asignado VARCHAR(64);

UPDATE reporte SET tipo_objetivo = 'unknown' WHERE tipo_objetivo IS NULL;
UPDATE reporte SET estado = 'PENDIENTE' WHERE estado IS NULL;
ALTER TABLE reporte
    ALTER COLUMN tipo_objetivo SET DEFAULT 'unknown',
    ALTER COLUMN tipo_objetivo SET NOT NULL,
    ALTER COLUMN estado SET DEFAULT 'PENDIENTE',
    ALTER COLUMN estado SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_reporte_estado_fecha_limite
    ON reporte (estado, fecha_limite);

CREATE TABLE IF NOT EXISTS historial_estado_reporte (
    id_historial VARCHAR(64) PRIMARY KEY DEFAULT gen_random_uuid()::TEXT,
    id_reporte VARCHAR(64) NOT NULL REFERENCES reporte(id_reporte) ON DELETE CASCADE,
    estado_anterior VARCHAR(50),
    estado_nuevo VARCHAR(50) NOT NULL,
    id_moderador VARCHAR(64),
    fecha_creacion TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_historial_estado_reporte_fecha
    ON historial_estado_reporte (id_reporte, fecha_creacion);

INSERT INTO historial_estado_reporte (id_reporte, estado_anterior, estado_nuevo, fecha_creacion)
SELECT r.id_reporte, NULL, r.estado, r.fecha_creacion
FROM reporte r
WHERE NOT EXISTS (
    SELECT 1 FROM historial_estado_reporte h WHERE h.id_reporte = r.id_reporte
);

CREATE OR REPLACE FUNCTION registrar_cambio_estado_reporte()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO historial_estado_reporte (id_reporte, estado_anterior, estado_nuevo)
        VALUES (NEW.id_reporte, NULL, NEW.estado);
    ELSIF NEW.estado IS DISTINCT FROM OLD.estado THEN
        INSERT INTO historial_estado_reporte (id_reporte, estado_anterior, estado_nuevo)
        VALUES (NEW.id_reporte, OLD.estado, NEW.estado);
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_reporte_historial_estado ON reporte;
CREATE TRIGGER trg_reporte_historial_estado
AFTER INSERT OR UPDATE OF estado ON reporte
FOR EACH ROW
EXECUTE FUNCTION registrar_cambio_estado_reporte();
