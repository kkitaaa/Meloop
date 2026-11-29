ALTER TABLE usuario
    ADD COLUMN IF NOT EXISTS posting_restricted_until TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS sanctions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id VARCHAR(64) NOT NULL REFERENCES usuario(id_usuario) ON DELETE CASCADE,
    level VARCHAR(30) NOT NULL CHECK (level IN ('warning', 'temp_restriction', 'suspension')),
    report_id VARCHAR(64) REFERENCES reporte(id_reporte) ON DELETE SET NULL,
    issued_by VARCHAR(64) NOT NULL REFERENCES usuario(id_usuario),
    reason TEXT NOT NULL,
    starts_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ends_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((level = 'temp_restriction' AND ends_at IS NOT NULL) OR level <> 'temp_restriction')
);

CREATE INDEX IF NOT EXISTS idx_sanctions_user_created
    ON sanctions (user_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_sanctions_expiring
    ON sanctions (ends_at) WHERE level = 'temp_restriction';
