# moderation-service

Servicio HTTP de lectura para la cola y el detalle de reportes de moderación. Requiere aplicar la migración `20261128010000_moderation_report_read_model.sql` y configurar `DATABASE_URL`, `AUTH_SERVICE_URL` y, opcionalmente, `PORT` (por defecto `8089`).

Los endpoints requieren una sesión válida con rol `moderador` o `admin`, verificada contra `auth-service`.

- `GET /v1/moderation/reports`: filtros opcionales `status`, `target_type` y `reason`; paginación con `limit` (20 por defecto, máximo 100) y `cursor`; orden `due_at` ascendente por defecto mediante `sort=due_asc`.
- `GET /v1/moderation/reports/{id}`: snapshot, datos públicos del reportante, cantidad de reportes del mismo contenido e historiales de sanciones y de estado.

Los reportes nuevos deben indicar `tipo_objetivo` (`post` o `comment`) y guardar el contenido en `snapshot` al crearse para conservar la versión denunciada. Moderadores no reciben reportes cuyo contenido les pertenece; los administradores sí.
