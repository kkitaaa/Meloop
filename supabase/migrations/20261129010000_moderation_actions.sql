CREATE TABLE IF NOT EXISTS moderation_actions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    report_id VARCHAR(64) NOT NULL REFERENCES reporte(id_reporte),
    moderator_id VARCHAR(64) NOT NULL REFERENCES usuario(id_usuario),
    action VARCHAR(40) NOT NULL CHECK (action IN ('hide_post','delete_post','delete_comment','warn_user','restrict_user')),
    target_type VARCHAR(20) NOT NULL,
    target_id VARCHAR(64) NOT NULL,
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_moderation_actions_target_created ON moderation_actions(target_type,target_id,created_at DESC);

CREATE TABLE IF NOT EXISTS moderation_event_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at TIMESTAMPTZ
);
