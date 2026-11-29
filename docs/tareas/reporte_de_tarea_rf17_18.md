# Reporte de tarea: RF-17 y RF-18

| Apartado | Detalle |
| --- | --- |
| Identificación | Edición y eliminación segura de publicaciones (RF-17 y RF-18) |
| Pull Request | [#61](https://github.com/kkitaaa/Meloop/pull/61) |

## Objetivo

Permitir que solo el autor autenticado pueda editar o eliminar una publicación, distinguir publicaciones inexistentes de operaciones no autorizadas y proteger la operación frente a cambios concurrentes.

## Implementación

- `SQLPostRepository.verifyOwnership` consulta la publicación con `SELECT ... FOR UPDATE` dentro de una transacción. Devuelve `ErrPostNotFound` si no existe y `ErrUnauthorized` si pertenece a otro usuario.
- `UpdatePost` y `DeletePost` verifican la autoría y hacen la modificación dentro de la misma transacción; no ejecutan la operación cuando falla la verificación.
- El controlador traduce los errores a HTTP 404 y 403; la falta de identidad en el contexto responde HTTP 401.
- Las rutas de producción requieren un Bearer token validado por el servicio de autenticación (`AUTH_SERVICE_URL`). La identidad se toma del resultado validado; `X-User-ID` no establece ni sustituye esa identidad.

## Pruebas y ejecución

El script k6 se encuentra en `services/post-service/seguridad_posts.js`. Usa dos cuentas existentes: la autora (`AUTHOR_USER_ID`, `AUTHOR_TOKEN`) y otra usuaria (`INTRUDER_USER_ID`, `INTRUDER_TOKEN`). Los tokens deben ser Bearer tokens válidos para el entorno del servicio.

Ejemplo en PowerShell, desde la raíz del repositorio:

```powershell
$env:POST_SERVICE_URL = "http://localhost:8084"
$env:AUTHOR_USER_ID = "UUID existente de la autora"
$env:AUTHOR_TOKEN = "token válido de la autora"
$env:INTRUDER_USER_ID = "UUID existente de otra usuaria"
$env:INTRUDER_TOKEN = "token válido de otra usuaria"
k6 run -e "POST_SERVICE_URL=$env:POST_SERVICE_URL" `
  -e "AUTHOR_USER_ID=$env:AUTHOR_USER_ID" `
  -e "AUTHOR_TOKEN=$env:AUTHOR_TOKEN" `
  -e "INTRUDER_USER_ID=$env:INTRUDER_USER_ID" `
  -e "INTRUDER_TOKEN=$env:INTRUDER_TOKEN" `
  .\services\post-service\seguridad_posts.js
```

El script falla al inicializar si falta una variable requerida, si los IDs no son UUID o si ambas cuentas tienen el mismo ID. Comprueba los códigos 401, 403, 404 y 200/201; además verifica que la publicación conserva su contenido después de las solicitudes rechazadas. Las solicitudes autenticadas de la persona intrusa incluyen un `X-User-ID` falsificado para comprobar que no altera la identidad asociada al token.

Las pruebas Go cubren respuestas de controlador para ambos endpoints, preservación del contenido tras rechazos y que el middleware ignore `X-User-ID`. La prueba de ciclo de vida del repositorio usa PostgreSQL real y cubre autorización, publicación inexistente, edición y eliminación.

### Resultados observados en esta ejecución

- `go test ./...` en `services/post-service`: **aprobado**.
- `TestPostgresPostLifecyclePersistsPostAndInteractions` con PostgreSQL local y `TEST_DATABASE_URL`: **aprobado**.
- `k6 run services/post-service/seguridad_posts.js` contra los servicios locales de autenticación, social y publicaciones, con Redis, RabbitMQ y una base PostgreSQL aislada creada desde las migraciones: **aprobado**.
- k6 completó **14 de 14 checks**; las 13 solicitudes HTTP tuvieron respuesta esperada y `http_req_failed` fue **0 %**. Se validaron creación, 401 sin autenticación, 403 al editar/eliminar como otra cuenta con `X-User-ID` falsificado, contenido intacto tras los rechazos, 404 para IDs inexistentes, edición y eliminación autorizadas.
- La prueba creó cuentas temporales en la base aislada y se eliminaron al terminar. La base de trabajo existente no se modificó.

El script acepta tanto IDs de usuario UUID como IDs hexadecimales de 32 caracteres, que son los que genera actualmente `auth-service`.
