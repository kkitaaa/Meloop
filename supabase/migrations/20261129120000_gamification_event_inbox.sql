CREATE TABLE IF NOT EXISTS gamification_event_inbox (
    id_evento TEXT PRIMARY KEY,
    id_usuario VARCHAR(64) NOT NULL,
    procesado_en TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_gamification_event_inbox_user
    ON gamification_event_inbox (id_usuario, procesado_en);