-- If duplicates exist, this fails without changing or deleting song references.
-- Reconcile them with the backend team before retrying.
CREATE UNIQUE INDEX IF NOT EXISTS idx_cancion_spotify_id_unique
  ON CANCION (spotify_id);
