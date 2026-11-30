# Prueba de Carga — Social Service (Operaciones Sociales)

> **Nota de alcance:** Esta prueba evalúa únicamente las operaciones sociales `GET /friends` y `GET /friends/suggestions`, incluida la validación de `amigos_en_comun`. **No cubre la totalidad de operaciones del sistema ni permite declarar RNF-01 completamente cumplido.**
>
> **Evidencia vigente:** los resultados de esta página corresponden a la ejecución posterior al merge de `main` en `Alan/Prueba-carga-basica-social` (30/11/2026). Los resultados anteriores al merge se conservan solo como referencia histórica y **no** se usan como evidencia de la versión actual.

---

## 1. Configuración del Entorno de Prueba

El stack es exclusivo de carga (`services/social-service/loadtest/docker-compose.yml`, proyecto `meloop-social-loadtest`). No se modificó el Compose principal y no se eliminaron contenedores ni volúmenes.

| Servicio | Imagen / Contexto | Puertos | Configuración clave posterior al merge |
|---|---|---|---|
| **PostgreSQL** | `postgres:17-alpine` | `5432` / `127.0.0.1:15432` | DB exclusiva `meloop_social_loadtest`; volumen `meloop-social-loadtest_loadtest-postgres-data` preservado; migraciones de `supabase/migrations` también se aplican en reejecuciones. |
| **Redis** | `redis:7.2-alpine` | red interna | Sesiones de Auth Service y caché de Social Service (`REDIS_URL=redis://redis:6379/0`). |
| **Auth Service** | Dockerfile propio | `8083` / `127.0.0.1:18083` | `REDIS_URL`, `INTERNAL_GATEWAY_TOKEN` efímero, modo `release`. |
| **Social Service** | Dockerfile propio | `8086` (red interna) | `DATABASE_URL`, `AUTH_SERVICE_URL`, `REDIS_URL`, modo `release`. Sin RabbitMQ: el escenario es solo de lectura y no se generan eventos de outbox. |
| **API Gateway** | Dockerfile propio | `8080` / `127.0.0.1:18080` | `INTERNAL_GATEWAY_TOKEN` efímero, validación real de sesión vía `/auth/validate`. |

**Red:** `meloop-social-loadtest_loadtest` (bridge), con alias explícitos `postgres`, `redis`, `auth-service`, `social-service` y `api-gateway`.

### Ajustes de compatibilidad aplicados tras el merge

1. **Token interno del Gateway:** `run.ps1` genera 32 bytes criptográficamente aleatorios por ejecución (Base64), los exporta solo al proceso y los limpia al final. No se versiona ni se imprime. Se inyecta en `auth-service` y `api-gateway`.
2. **Paginación de amigos:** el contrato actual de `GET /friends` usa `limit` (default 20, máximo 50). La prueba y el preflight usan ahora `GET /friends?limit=50` y siguen exigiendo exactamente 30 amigos.
3. **Redis en Social Service:** se configuró `REDIS_URL`; `SOCIAL_SERVICE_INTERNAL_TOKEN` **no** es obligatorio para las rutas evaluadas (solo protege rutas internas no usadas en esta prueba), por lo que no se agregó.
4. **Migraciones en volúmenes existentes:** los scripts `initdb` solo corren al crear el volumen. `run.ps1` aplica ahora todas las migraciones de `supabase/migrations` de forma idempotente antes de sembrar, sin borrar el volumen.
5. **Fixture de amistades:** `seed.go` escribe `fecha_amistad` determinista en cada amistad y verifica que no queden nulos; el `ListFriends` actual ordena y escanea esa columna.
6. **Build Docker:** `go mod tidy` con `GOWORK=off` completó los hashes ausentes en `services/social-service/go.sum` (sin cambios de versión), necesarios para compilar dentro del contenedor.

---

## 2. Preparación y Siembra de Datos

Verificación posterior al merge sobre la base aislada:

```text
current_database    | usuarios | amistades | preferencias | fechas_nulas
meloop_social_loadtest | 500    |   7500    |    5000      |      0
```

- 500 usuarios `lt_social_000`…`lt_social_499` (registro real vía `POST /auth/register`; reejecución idempotente con actualización de hash en 409).
- 7.500 amistades aceptadas en anillo regular: 30 amigos directos por usuario (15 a cada lado), todas con `fecha_amistad` poblada.
- 5.000 preferencias musicales (10 por usuario: 2 géneros, 3 artistas, 5 canciones).
- 200 sesiones reales generadas con `POST /auth/login`; tokens inyectados en k6 en `Authorization: Bearer <token>`.
- 469 candidatos elegibles por usuario y 15 amigos en común para el candidato testigo a distancia 16 del anillo.

`go test ./loadtest` y `gofmt -l loadtest/seed.go` pasaron sin errores antes de la ejecución.

---

## 3. Procedimiento Reproducible (PowerShell)

```powershell
$env:LOADTEST_USER_PASSWORD = ([guid]::NewGuid().ToString('N') + 'Z9!')
try {
    & powershell -NoProfile -ExecutionPolicy Bypass -File .\services\social-service\loadtest\run.ps1 2>&1 |
        Tee-Object -FilePath (Join-Path $env:TEMP 'meloop-social-loadtest-run.log')
    $result = $LASTEXITCODE
} finally {
    Remove-Item Env:\LOADTEST_USER_PASSWORD -ErrorAction SilentlyContinue
}
if ($null -eq $result) { exit 1 }
exit $result
```

`run.ps1` realiza, en orden: generación del secreto, `docker compose up --detach --build --wait`, aplicación idempotente de migraciones, healthcheck de `http://127.0.0.1:18080/health`, siembra, preflight funcional y `k6 run` con 200 VUs / 2 min. Los artefactos quedan en `$env:TEMP\meloop-social-loadtest`:

- `summary-20261130-122824.json`
- `metrics-20261130-122824.json`
- `sessions-*.json` se eliminan al finalizar (contienen tokens).

Comandos de inspección sin efecto destructivo:

```powershell
$env:INTERNAL_GATEWAY_TOKEN = 'inspeccion-solo-0123456789abcdefghij'
docker compose --project-name meloop-social-loadtest `
  --file services/social-service/loadtest/docker-compose.yml ps -a
docker compose --project-name meloop-social-loadtest `
  --file services/social-service/loadtest/docker-compose.yml logs --tail 80
Remove-Item Env:\INTERNAL_GATEWAY_TOKEN -ErrorAction SilentlyContinue
```

---

## 4. Resultados Reales (post-merge)

**Salida de k6:** `200 VUs` constantes, `2m0s` (+ graceful stop), `exit code 99` por umbrales de latencia cruzados (no por fallos HTTP).

### Parámetros de carga

| Métrica | Valor real |
|---|---|
| VUs concurrentes | 200 constantes (máximo 200) |
| Duración | 2m 00s (graceful stop incluido) |
| Iteraciones completadas | 4.224 (34,35 iter/s) |
| Peticiones HTTP | 8.448 (4.224 por endpoint) |
| Throughput | 68,70 req/s |
| Datos transferidos | 485 MB recibidos, 1,5 MB enviados |

### Latencia y errores

| Métrica | avg | p50 | p90 | **p95** | min | max | Objetivo | Estado |
|---|---|---|---|---|---|---|---|---|
| **Global (`http_req_duration`)** | 2.871,25 ms | 2.197,67 ms | 5.173,27 ms | **5.749,37 ms** | 148,59 ms | 6.340,48 ms | `p(95) < 500 ms` | ❌ No cumple |
| **`GET /friends`** | 1.046,11 ms | 1.036,08 ms | 1.508,15 ms | **1.657,97 ms** | 148,59 ms | 2.462,23 ms | `p(95) < 500 ms` | ❌ No cumple |
| **`GET /friends/suggestions`** | 4.696,39 ms | 4.671,63 ms | 5.749,38 ms | **5.904,80 ms** | 1.757,44 ms | 6.340,48 ms | `p(95) < 500 ms` | ❌ No cumple |
| **`http_req_failed`** | — | — | — | **0,00 %** (0/8.448) | — | — | `< 1 %` | ✅ Cumple |

La latencia es casi totalmente tiempo de espera del servidor: `http_req_waiting` p95 = 5.744,08 ms frente a `http_req_receiving` p95 = 26,13 ms y `http_req_blocked` p95 = 0 ms. No se observó pérdida de conexiones ni timeouts.

### Verificaciones funcionales

| Validación | Evaluaciones | Aprobadas | Falladas |
|---|---:|---:|---:|
| `friends returns HTTP 200` | 4.224 | 4.224 | 0 |
| `friends returns a successful JSON envelope` | 4.224 | 4.224 | 0 |
| `friends match the seeded identities and accepted state` | 4.224 | 4.224 | 0 |
| `suggestions returns HTTP 200` | 4.224 | 4.224 | 0 |
| `suggestions returns a successful JSON envelope` | 4.224 | 4.224 | 0 |
| `suggestions contain unique eligible candidates and valid mutual counts` | 4.224 | 4.224 | 0 |
| **Total** | **25.344** | **25.344 (100 %)** | **0** |

`functional_error_rate` = 0,00 %; `functional_validation_failures` = 0. El preflight verificó 30 amigos, 469 candidatos y `amigos_en_comun = 15` antes de iniciar la carga.

---

## 5. Cumplimiento y Problemas Confirmados

### Cumplimiento funcional — ✅ CUMPLE en las operaciones evaluadas

- Autenticación real (Gateway → Auth Service → Redis), 200 sesiones válidas.
- Identidad de amistades, estado `ACEPTADA`, 30 amigos por usuario y `amigos_en_comun` correcto en el 100 % de las iteraciones.
- 0 errores HTTP y 0 fallos funcionales.

### Cumplimiento de rendimiento — ❌ NO CUMPLE

- p95 global 5.749,37 ms, p95 de `/friends` 1.657,97 ms y p95 de `/friends/suggestions` 5.904,80 ms, todos por encima de 500 ms.
- k6 devolvió exit code 99 por umbrales cruzados.

### Errores HTTP — ✅ CUMPLE

- `http_req_failed` = 0,00 % (0/8.448). No hay 5xx ni 4xx durante la carga ni en los healthchecks.

### Problemas confirmados con evidencia

1. **La latencia no se debe a transferencia ni a clientes bloqueados.** `http_req_waiting` p95 = 5.744 ms vs. `http_req_receiving` p95 = 26 ms; `http_req_blocked` p95 = 0 ms.
2. **El throughput se estanca mientras la latencia crece con la concurrencia.** Mediciones diagnósticas con el mismo fixture:

   | Concurrencia | Peticiones | Throughput | p95 global | p95 `/friends` | p95 `/friends/suggestions` | Errores |
   |---:|---:|---:|---:|---:|---:|---:|
   | 4 VUs / 20 s | 1.072 | 53,29 req/s | 187,39 ms | 29,50 ms | 214,67 ms | 0 |
   | 20 VUs / 30 s | 2.150 | 70,96 req/s | 641,29 ms | 156,77 ms | 713,90 ms | 0 |
   | 200 VUs / 2 min | 8.448 | 68,70 req/s | 5.749,37 ms | 1.657,97 ms | 5.904,80 ms | 0 |

   De 20 a 200 VUs el throughput cae ligeramente (70,96 → 68,70 req/s) mientras el p95 se multiplica ~9x: patrón de cola/saturación, no de mayor trabajo útil.
3. **Saturación de recursos durante la carga.** Muestreo `docker stats` y `pg_stat_activity` (12:34:12–12:34:42): PostgreSQL 370–513 % CPU, Social Service 118–195 %, Gateway 22–37 %, Auth Service 16–28 %, Redis 2–7 %. Conexiones a la DB dedicada: 17–18 totales, 8–10 activas; el pool de pgx mantiene ~16 conexiones (default del contenedor).
4. **Las consultas aisladas son rápidas; el costo aparece bajo concurrencia.** `EXPLAIN (ANALYZE, BUFFERS)` sobre la BD sembrada: candidatos elegibles 2,86 ms, amigos en común 6,11 ms, preferencias musicales 30,91 ms. Esto descarta que una sola consulta explique por sí sola 5,9 s.
5. **`/friends/suggestions` domina la latencia.** Su p95 es ~3,6x el de `/friends` y sus peticiones representan la mitad del tráfico. Cada petición calcula 469 candidatos, amigos en común, perfiles musicales y ranking completo en memoria.
6. **El volumen dedicado era anterior al merge.** Sin la aplicación explícita de migraciones, faltaban `fecha_amistad`, `visibilidad_amigos`, columnas RN-05 y `event_outbox`, lo que produjo HTTP 500 en `/friends` y errores `outbox_read_failed`. Tras aplicar migraciones y poblar `fecha_amistad`, no se registraron errores en los logs de la corrida final y el estado de la BD es el indicado en la sección 2.

### Hipótesis pendientes (no afirmadas como causas demostradas)

- Tamaño del pool de conexiones de pgx (~16) como limitante de concurrencia frente a 200 VUs.
- Coste acumulado de ejecutar el ranking completo de 469 sugerencias por petición sin caché ni paginación del cálculo.
- Contención de CPU entre PostgreSQL y Social Service en el mismo host de Docker.
- Influencia de la validación de sesión por petición (Gateway → Auth Service → Redis) en la latencia de `/friends`.

Estas hipótesis requerirían experimentos controlados adicionales (variar pool, medir desglose interno por etapa, aislar CPU) antes de realizar cualquier optimización. **No se realizaron optimizaciones especulativas.**

---

## 6. Veredicto Final

- **Suite de prueba:** COMPLETADA sobre la versión posterior al merge; evidencia guardada en `summary-20261130-122824.json` y `metrics-20261130-122824.json`.
- **Funcionalidad social:** CUMPLE (0 errores HTTP, 25.344/25.344 checks, fixture verificado).
- **Disponibilidad:** CUMPLE la meta de fallos HTTP < 1 % (0,00 %).
- **Rendimiento:** NO CUMPLE (p95 global 5,75 s; p95 de sugerencias 5,90 s; límite 500 ms).
- **RNF-01:** **NO se declara completely cumplido.** Solo se evaluaron `GET /friends` y `GET /friends/suggestions`; además, el objetivo de latencia no se alcanza bajo la carga exigida.
