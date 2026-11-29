# post-service

## Contenido interno para moderación

`GET /internal/v1/content/{type}/{id}?viewer_id={user_id}` devuelve el estado y la copia del contenido para `type=post` o `type=comment`. Los comentarios incluyen `post_id`. Un ID inexistente responde `404`; un contenido eliminado conserva su fila y responde `200` con `exists: true` y `deleted: true`.

La ruta exige `Authorization: Bearer <POST_SERVICE_INTERNAL_TOKEN>`. Configura esa variable en `post-service` y `POST_SERVICE_INTERNAL_TOKEN` en el secret `post-service-secrets` de Kubernetes; el servicio falla cerrado si el token no está configurado. No registrar esta ruta en el API Gateway. La visibilidad usa la privacidad de publicaciones del autor, amistades aceptadas y los bloqueos consultados al `social-service`.

La migración `20261128000000_post_content_moderation_snapshot.sql` agrega las marcas de edición/eliminación necesarias. La tabla `comentario` se altera solo si ya existe en el esquema; `post-service` la crea y completa esas columnas mediante `AutoMigrate` al arrancar.
