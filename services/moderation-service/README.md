# moderation-service

Servicio HTTP para la cola, el detalle y la gestión de estados de reportes de moderación. Requiere aplicar las migraciones `20261128010000_moderation_report_read_model.sql` y `20261128020000_moderation_report_status_workflow.sql`, y configurar `DATABASE_URL`, `AUTH_SERVICE_URL` y, opcionalmente, `PORT` (por defecto `8089`).

Los endpoints requieren una sesión válida con rol `moderador` o `admin`, verificada contra `auth-service`.

- `GET /v1/moderation/reports`: filtros opcionales `status`, `target_type` y `reason`; paginación con `limit` (20 por defecto, máximo 100) y `cursor`; orden `due_at` ascendente por defecto mediante `sort=due_asc`.
- `GET /v1/moderation/reports/{id}`: snapshot, datos públicos del reportante, cantidad de reportes del mismo contenido e historiales de sanciones y de estado.
- `PATCH /v1/moderation/reports/{id}/status`: actualiza el estado usando `{"status":"...","note":"...","resolution":"..."}`. Solo permite `pendiente -> en_revision`, `en_revision -> pendiente|resuelto` y `pendiente|en_revision -> escalado`; un reporte resuelto es terminal. Para resolver, `resolution` debe ser `accion_aplicada` o `descartado` y `note` no puede estar vacía. Tomar y resolver reportes propios responde `403 CONFLICT_OF_INTEREST`; las asignaciones concurrentes responden `409 ALREADY_ASSIGNED`.

Los reportes nuevos deben indicar `tipo_objetivo` (`post` o `comment`) y guardar el contenido en `snapshot` al crearse para conservar la versión denunciada. Moderadores no reciben reportes cuyo contenido les pertenece; los administradores sí.
