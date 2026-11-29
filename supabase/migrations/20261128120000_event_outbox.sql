
-- Tabla compartida para el patrón Transactional Outbox.
-- Cada microservicio identifica sus propios eventos mediante productor.

CREATE TABLE IF NOT EXISTS event_outbox (
    id_evento UUID PRIMARY KEY,
    productor TEXT NOT NULL DEFAULT 'post-service',
    routing_key TEXT NOT NULL,
    payload JSONB NOT NULL,
    fecha_creacion TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    fecha_publicacion TIMESTAMPTZ,
    intentos INTEGER NOT NULL DEFAULT 0,
    proximo_intento TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ultimo_error TEXT
);

-- Garantiza que la columna exista incluso si la tabla fue creada
-- anteriormente por una versión de la migración que no la incluía.
ALTER TABLE event_outbox
    ADD COLUMN IF NOT EXISTS productor TEXT;

-- Completa los registros existentes antes de establecer NOT NULL.
-- Los eventos antiguos se consideran pertenecientes a Post Service.
UPDATE event_outbox
SET productor = 'post-service'
WHERE productor IS NULL;

ALTER TABLE event_outbox
    ALTER COLUMN productor SET DEFAULT 'post-service',
    ALTER COLUMN productor SET NOT NULL;

-- Índice para recuperar eventos pendientes de publicación.
CREATE INDEX IF NOT EXISTS idx_event_outbox_pending
    ON event_outbox (proximo_intento, fecha_creacion)
    WHERE fecha_publicacion IS NULL;

-- Índice para filtrar los eventos pendientes por microservicio.
CREATE INDEX IF NOT EXISTS idx_event_outbox_productor_pending
    ON event_outbox (productor, proximo_intento, fecha_creacion)
    WHERE fecha_publicacion IS NULL;
