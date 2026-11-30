# Post service: guardados, compartición y moderación

Estas rutas requieren una sesión válida mediante el middleware de autenticación del servicio. El usuario se obtiene del token; no se acepta un `user_id` proporcionado por el cliente.

| Método | Ruta | Comportamiento |
|---|---|---|
| `POST` | `/v1/me/saved` | Guarda la publicación con `{"post_id":"..."}`; repetir no duplica el registro. |
| `DELETE` | `/v1/me/saved/{id}` | Quita el guardado; devuelve 404 si la publicación o el guardado no existen. |
| `GET` | `/v1/me/saved?limit=20&offset=0` | Devuelve publicaciones guardadas y `hasMore`. |
| `POST` | `/v1/posts/{id}/share` | Comparte la referencia por chat cuando la integración está configurada; de lo contrario responde 503. |

Estas son las rutas oficiales que consume Flutter. Las operaciones de guardar y consultar usan `/v1/me/saved`; compartir usa `/v1/posts/{id}/share`.

Guardar y compartir requieren que la publicación sea visible para el usuario; la lista de guardados también oculta publicaciones cuya privacidad haya cambiado. Las interacciones se rechazan si existe un bloqueo en cualquier dirección.

La ruta de compartir valida la amistad y los bloqueos mediante `social-service`, y persiste la referencia mediante `chat-service`. Para habilitarla se deben configurar `CHAT_SERVICE_URL` y `CHAT_SERVICE_INTERNAL_TOKEN`; sin ambas variables responde `503 SHARING_UNAVAILABLE`.

## Contenido interno para moderación

`GET /internal/v1/content/{type}/{id}?viewer_id={user_id}` devuelve el estado y la copia del contenido para `type=post` o `type=comment`. Los comentarios incluyen `post_id`. Un ID inexistente responde `404`; un contenido eliminado conserva su fila y responde `200` con `exists: true` y `deleted: true`.

La ruta exige `Authorization: Bearer <POST_SERVICE_INTERNAL_TOKEN>`. Configura esa variable en `post-service` y `POST_SERVICE_INTERNAL_TOKEN` en el secret `post-service-secrets` de Kubernetes; el servicio falla cerrado si el token no está configurado. No registrar esta ruta en el API Gateway. La visibilidad usa la privacidad de publicaciones del autor, amistades aceptadas y los bloqueos consultados al `social-service`.

La migración `20261128000000_post_content_moderation_snapshot.sql` agrega las marcas de edición/eliminación necesarias. La tabla `comentario` se altera solo si ya existe en el esquema; `post-service` la crea y completa esas columnas mediante `AutoMigrate` al arrancar.

La tabla `saved_posts` se crea con la migración [`20261128000000_saved_posts.sql`](../../supabase/migrations/20261128000000_saved_posts.sql). El detalle relacional también está en [`Diagrama_MER_guardados.md`](../../docs/diagrams/Diagrama_MER_guardados.md).

Configuración relevante:

- `SOCIAL_SERVICE_URL`: URL de social-service (por defecto `http://localhost:8086`).
- `SOCIAL_SERVICE_INTERNAL_TOKEN`: credencial interna para consultar bloqueos.
- `CHAT_SERVICE_URL`: URL de chat-service; habilita compartir cuando también existe el token interno.
- `CHAT_SERVICE_INTERNAL_TOKEN`: credencial Bearer que post-service envía a chat-service.
- `POST_SHARING_TIMEOUT`: timeout de ambas llamadas de compartición (por defecto `3s`).
- `POST_SERVICE_INTERNAL_TOKEN`: credencial de acceso a la ruta interna de moderación.
