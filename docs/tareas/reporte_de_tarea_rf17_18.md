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

- `go test -count=1 ./...` en `services/post-service`: **aprobado**.
- La prueba de integración PostgreSQL no se ejecutó: falta configurar `TEST_DATABASE_URL`; el test informa un skip en ese caso.
- `k6 inspect` con configuración de prueba: **aprobado** (validación de carga del script, sin solicitudes HTTP).
- `k6 run seguridad_posts.js`: no ejecutó escenarios porque faltan `AUTHOR_USER_ID`, `AUTHOR_TOKEN`, `INTRUDER_USER_ID` e `INTRUDER_TOKEN`; el script abortó indicando la primera variable requerida ausente.

Por lo tanto, los resultados funcionales de k6 y de integración PostgreSQL quedan pendientes de ejecutarse con el servicio, la base de datos y las credenciales de prueba disponibles; no se atribuyen resultados estimados.
