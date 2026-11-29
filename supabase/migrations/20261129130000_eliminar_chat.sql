-- Chat was retired. The initial schema remains unchanged for installations that
-- already applied it; this migration removes its schema objects from every DB.
-- The chat table has no dependent tables. Its message history is intentionally
-- discarded as part of the complete backend module removal.
DROP TABLE IF EXISTS public.mensaje_chat;
ALTER TABLE IF EXISTS public.configuracion_privacidad
    DROP COLUMN IF EXISTS permitir_mensajes;
