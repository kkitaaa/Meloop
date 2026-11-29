# moderation-service

Servicio HTTP y consumidor asíncrono de moderación. Requiere aplicar las migraciones `20261128010000_moderation_report_read_model.sql`, `20261128020000_moderation_report_status_workflow.sql` y `20261129020000_moderation_report_escalation.sql`, y configurar `DATABASE_URL`, `AUTH_SERVICE_URL`, `RABBITMQ_URL` y, opcionalmente, `PORT` (por defecto `8089`).

Los endpoints requieren una sesión válida con rol `moderador` o `admin`, verificada contra `auth-service`.

- `GET /v1/moderation/reports`: filtros `status`, `target_type` y `reason`; paginación con `limit` y `cursor`.
- `POST /v1/reports`: recibe `target_type` (`post` o `comment`), `target_id`, `reason` y `detail`; requiere sesión y responde `409 DUPLICATE_REPORT` si ya hay un reporte abierto para el contenido.
- `GET /v1/moderation/reports/{id}`: snapshot, datos del reportante, cantidad de reportes del mismo contenido e historiales.
- `PATCH /v1/moderation/reports/{id}/status`: actualiza estado de acuerdo al flujo `pendiente -> en_revision -> pendiente|resuelto`; `pendiente|en_revision -> escalado`.

El consumidor enlaza `post.created` y `comment.created` en `meloop.events` sin frenar la publicación. Lee el contenido actual, lo analiza y, si detecta un término, crea un reporte `auto_detected` pendiente con `reporter_id` nulo y `details` igual a la categoría. Los términos se configuran por categoría en `config/banned_terms.yml`; `BANNED_TERMS_PATH` permite cambiar la ruta. La normalización convierte a minúsculas, quita tildes, reduce letras repetidas y sustituye `4` por `a` y `0` por `o`.

Los reportes automáticos no ocultan, borran ni sancionan contenido. Un humano debe revisar y decidir cualquier acción. Se evita crear un reporte adicional cuando ya existe uno abierto para el mismo contenido.

La interfaz `Detector` es el punto de extensión donde se conectará un modelo de ML en el futuro; actualmente se usa `TermDetector`, basado en la lista YAML.

El scheduler escala reportes pendientes o en revisión con más de 48 horas; corre cada 15 minutos por defecto. `REPORT_ESCALATION_INTERVAL` acepta duraciones Go, por ejemplo `5m`.
