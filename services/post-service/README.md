# Post service: guardados y compartición

Estas rutas requieren una sesión válida mediante el middleware de autenticación
del servicio (PST-02). El usuario se obtiene del token; no se acepta un
`user_id` proporcionado por el cliente.

| Método | Ruta | Comportamiento |
|---|---|---|
| `POST` | `/v1/me/saved` | Guarda la publicación con `{"post_id":"..."}`; repetir no duplica el registro. |
| `DELETE` | `/v1/me/saved/{id}` | Quita el guardado; devuelve 404 si la publicación o el guardado no existen. |
| `GET` | `/v1/me/saved?limit=20&offset=0` | Devuelve publicaciones guardadas y `hasMore`. |
| `POST` | `/v1/posts/{id}/share` | Temporalmente no disponible; Chat fue dado de baja. |

Estas son las rutas oficiales que consume Flutter. Las operaciones de guardar
y consultar usan `/v1/me/saved`; compartir usa `/v1/posts/{id}/share`.

Guardar y compartir requieren que la publicación sea visible para el usuario;
la lista de guardados también oculta publicaciones cuya privacidad haya
cambiado. Las interacciones se rechazan si existe un bloqueo en cualquier
dirección.

La ruta de compartir se conserva por compatibilidad y responde
`503 SHARING_UNAVAILABLE`, ya que Chat fue dado de baja. No se configura ni se
intenta contactar un servicio Chat desde Post Service.

La tabla `saved_posts` se crea con la migración
[`20261128000000_saved_posts.sql`](../../supabase/migrations/20261128000000_saved_posts.sql).
El detalle relacional también está en
[`Diagrama_MER_guardados.md`](../../docs/diagrams/Diagrama_MER_guardados.md).

Configuración relevante:

- `SOCIAL_SERVICE_URL`: URL de social-service (por defecto `http://localhost:8086`).
