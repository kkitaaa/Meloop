-- Rechazos explícitos de recomendaciones por usuario.
CREATE TABLE IF NOT EXISTS recommendation_feedback (
    id_feedback VARCHAR(64) PRIMARY KEY,
    id_usuario VARCHAR(64) NOT NULL,
    recommendation_type VARCHAR(16) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT fk_recommendation_feedback_user
        FOREIGN KEY (id_usuario) REFERENCES USUARIO(id_usuario) ON DELETE CASCADE,
    CONSTRAINT chk_recommendation_feedback_type
        CHECK (recommendation_type IN ('music', 'user')),
    CONSTRAINT chk_recommendation_feedback_item
        CHECK (length(trim(item_id)) > 0),
    CONSTRAINT chk_recommendation_feedback_expiration
        CHECK (expires_at > created_at),
    CONSTRAINT uq_recommendation_feedback_user_item
        UNIQUE (id_usuario, recommendation_type, item_id)
);

CREATE INDEX IF NOT EXISTS idx_recommendation_feedback_active
    ON recommendation_feedback (id_usuario, recommendation_type, expires_at DESC);
