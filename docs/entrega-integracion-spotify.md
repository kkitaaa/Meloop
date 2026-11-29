# Entrega técnica: integración Spotify y preferencias musicales

**Para:** equipo de backend e infraestructura.

**Rama revisada:** `Vicente-Intregracion-Spotify`, commit `2c089fd`.

**Revisión:** 29 de noviembre de 2026.

## 1. Resumen y estado

La rama contiene el catálogo musical, su integración con Flutter y Gateway,
preferencias autenticadas, persistencia mínima de canciones, manifiestos de
despliegue y pruebas. **No se ha comprobado el despliegue en el clúster del
equipo ni una operación completa con Spotify, Redis y Supabase reales.**
No dar por terminada la puesta en producción hasta ejecutar el checklist de
este documento en el entorno destino.

El trabajo está en la rama indicada: el equipo debe revisar su integración con
la rama de destino y las ramas de otros desarrolladores antes de desplegar.
Los manifiestos `k8s/` describen principalmente el entorno local Kind; no son
prueba de que los mismos servicios ya existan en el clúster compartido.

### Bloqueantes y decisiones prioritarias

- **Infraestructura:** desplegar `music-service` y las versiones compatibles
  de Gateway y `user-service`; configurar Spotify, Redis y base compartida.
- **Base de datos:** revisar y resolver duplicados de `CANCION.spotify_id`
  preservando referencias, y aplicar las tres migraciones en orden.
- **Seguridad:** `user-service` registra actualmente `DATABASE_URL` al conectar
  o fallar. Backend debe eliminar o redactar ese dato antes de usar credenciales
  reales, revisar la exposición previa según su política y restringir logs.
- **Publicaciones:** `post-service` de esta rama usa un middleware de prueba
  que confía en `X-User-ID`. No exponer ese flujo como autenticación de
  producción: acordar y aplicar identidad validada con el equipo responsable.
- **Prueba real:** comprobar secretos, red, migraciones, autenticación,
  persistencia, caché y comportamiento en Flutter antes de liberar.

## 2. Qué se implementó en esta rama

### Catálogo, búsqueda y detalle

- `music-service` obtiene y reutiliza tokens Spotify mediante Client
  Credentials; las credenciales permanecen en backend. La app no realiza
  login OAuth en Spotify ni contiene el Client Secret.
- `GET /v1/music/search` acepta `q`, `type`, `limit` y `offset`. La consulta
  se valida y la respuesta se normaliza en el envelope Meloop. El máximo es
  20 resultados; se combinan páginas de Spotify de hasta 10.
- `type=genre` consulta el catálogo curado de Meloop. No se envía como tipo
  de búsqueda a Spotify; así se conservan los IDs usados por preferencias.
- `GET /v1/music/tracks/{id}`, `/artists/{id}` y `/albums/{id}` validan IDs
  Spotify de 22 caracteres alfanuméricos. Los detalles están normalizados;
  el artista puede venir sin géneros y el álbum incluye pistas paginadas.
  Más de 1000 pistas devuelve error, no una lista incompleta.
- Redis guarda búsquedas durante 5 minutos y detalles durante 24 horas, con
  claves que consideran mercado. Si falla Redis, se registra el error y se
  consulta Spotify; esto no garantiza que Spotify esté disponible.
- `429` de Spotify se traduce a `503 MUSIC_RATE_LIMITED`, con `Retry-After`
  cuando el proveedor lo entrega. El detalle inexistente devuelve
  `404 MUSIC_NOT_FOUND`; su indisponibilidad en búsqueda y detalle devuelve
  `503 MUSIC_UNAVAILABLE`. Las búsquedas sin resultados mantienen `200` con
  lista vacía para no romper el contrato de Flutter.
- El cliente Spotify limita cada intento a 5 s y reintenta hasta dos veces
  errores de red o 5xx, con esperas de 200 y 600 ms. No reintenta 4xx;
  ante 429 propaga `Retry-After`, sin aplicar un bloqueo global. Los fallos
  HTTP y de red registran ID de solicitud, ruta y duración, sin tokens.
- `GET /internal/v1/music/genres/{genre}/artists` devuelve artistas para
  servicios internos, con `limit` de 1 a 50 (50 por defecto), `has_more`,
  `next_cursor`, `stale` y `updated_at`. El cursor requiere el mismo género,
  límite y mercado. Usa `SPOTIFY_MARKET` (configurar `CL` para Chile) y envía
  el ID curado literalmente en el filtro Spotify: no se garantiza que todos los
  IDs curados tengan coincidencias ni que los resultados sean exhaustivos.
  Spotify permite hasta 10 resultados por página y limita el offset; el
  catálogo puede cambiar entre consultas. Redis conserva cada página 24 horas
  vigente y 7 días adicionales para fallos de red o 5xx; ante 429 se devuelve
  `503 MUSIC_RATE_LIMITED` con `Retry-After`, sin servir caché vencida.
  La ruta no tiene autenticación propia: no exponerla por el Gateway público y
  restringir el acceso de red a servicios autorizados. `recommendation-service`
  aún debe implementar su cliente y uso; las tablas canción-artista y el
  backfill son trabajos separados. La lista MU-09 ampliada aún está pendiente.

### Preferencias y canciones utilizadas

- `POST /internal/v1/music/preferences/batch` recibe `user_ids` (máximo 200,
  contando duplicados) y `types` opcional (`cancion`, `artista`, `genero`).
  Devuelve `preferences` por usuario, con las tres listas siempre presentes;
  las categorías no solicitadas y los usuarios sin resultados tienen listas
  vacías. IDs duplicados se consultan una sola vez; una lista vacía devuelve
  un mapa vacío. Los IDs no son prueba de que el usuario exista.
- La caché de preferencias dura 5 minutos por usuario y guarda todas las
  categorías, independientemente del filtro. Cada modificación de
  `PREFERENCIA_MUSICAL`, incluido el flujo antiguo del perfil, registra en la
  misma transacción un evento de outbox. `music-service` lo publica en el
  exchange durable `meloop.events`, con routing key
  `music.preferences.changed`, y la cola durable
  `music.preferences.cache-invalidation` invalida Redis. Puede haber entregas
  duplicadas; las invalidaciones son seguras de repetir. La consistencia es
  eventual: durante retrasos de publicación o consumo pueden leerse datos
  anteriores hasta que llegue el evento o expire la caché. Si Redis falla se
  consulta PostgreSQL; si no está configurado RabbitMQ o Redis se desactiva
  esta caché. La cola, el outbox y sus errores deben monitorearse.
- Antes de activar la caché, revisar y aplicar la migración
  `20261129170000_music_preference_batch_outbox.sql` en la base compartida y
  verificar que el rol de los escritores pueda insertar en el outbox y usar
  su secuencia, y que `music-service` pueda consultar/eliminar sus filas.
  Configurar `DATABASE_URL`, `REDIS_URL` y `RABBITMQ_URL` desde Secrets; el
  manifiesto usa la clave opcional `RABBITMQ_URL` de `meloop-secrets`.
  Si el broker no está configurado, los eventos permanecerán en la tabla y
  crecerá hasta que se configure y recuperen. El endpoint no autentica por sí
  mismo: restringir acceso por red a servicios autorizados y no publicarlo en
  Gateway. Cada consumidor debe respetar RF-55 y no exponer las preferencias
  crudas al cliente (RNF-11). Los clientes de los otros servicios aún deben
  integrar este endpoint.
- Gateway dirige `/v1/music/preferences` a `user-service`; el resto de rutas
  `/v1/music` va a `music-service`. Los prefijos se conservan.
- `GET`, `POST` y `DELETE /v1/music/preferences` usan Bearer de Meloop.
  `user-service` valida la sesión mediante `GET /auth/validate` en
  `auth-service`; para estas rutas no utiliza `X-User-ID` como identidad.
- Preferencias se guardan en `PREFERENCIA_MUSICAL`: `track` como `CANCION`,
  `artist` como `ARTISTA` y `genre` como `GENERO`. El límite es 30 por tipo;
  duplicado y límite responden `409 ALREADY_EXISTS` y `409 PREFERENCE_LIMIT`.
- Para guardar una canción desde el endpoint de preferencias o desde el flujo
  implementado en `post-service`, se consulta primero su detalle musical.
  Si no se puede validar, se rechaza la operación. Puede usarse detalle
  previamente confirmado y cacheado hasta 24 horas: con caché vigente no se
  garantiza una confirmación en vivo de Spotify en cada publicación. La canción
  y la preferencia o publicación se guardan en la misma transacción del servicio.
- `CANCION` conserva ID, ID Spotify, título y primer artista. La inserción
  es idempotente por `spotify_id`; completa campos vacíos sin sobrescribir
  metadatos existentes. La restricción única requiere la migración indicada.
- Consultar un detalle no crea una fila en `CANCION`. El JSON completo y las
  imágenes no se guardan allí por la implementación actual; Redis almacena los
  detalles temporales. Las columnas antiguas de caché aún existen.

### Pruebas y estado verificable

- Se probaron token, renovación, búsqueda, respuestas vacías, caché, detalle,
  404, 429 y timeout con servidores simulados. Las pruebas HTTP del paquete
  musical bloquean destinos externos.
- En PostgreSQL temporal aislado pasaron las pruebas de inserciones concurrentes
  de canciones, preferencias duplicadas y límite por categoría.
- La ejecución local reportó **63,4 %** de cobertura global de `music-service`.
  [Go Services CI](https://github.com/kkitaaa/Meloop/actions/runs/46230816198)
  pasó para el commit `2c089fd`: todos los módulos Go, cobertura **64,9 %**
  e integraciones PostgreSQL. Las diferencias reflejan el entorno de ejecución.
- Esas pruebas no sustituyen Spotify real, la base compartida, el clúster ni
  la verificación completa desde un dispositivo Flutter.

## 3. Qué falta coordinar y resolver

### Seguridad y compatibilidad

1. Quitar o redactar el registro de `DATABASE_URL` en
   `services/user-service/main.go`. No publicar contraseñas en logs, tickets,
   capturas ni el repositorio. Rotar el Client Secret de Spotify compartido
   anteriormente y evaluar otras credenciales expuestas según el procedimiento
   del equipo.
2. No usar el middleware de prueba de `post-service` como autenticación real.
   Coordinar el contrato con la implementación de publicaciones del equipo;
   no confiar en un `X-User-ID` suministrado por el cliente.
3. La edición masiva antigua del perfil puede insertar preferencias sin pasar
   por la nueva validación ni garantizar fila en `CANCION`. Acordar cómo
   migrarla o restringirla, sin borrar preferencias existentes.
4. La publicación con canción está deshabilitada en Flutter y la configuración
   versionada de Gateway no incluye proxy `/api/v1/posts`. No afirmar que ese
   flujo funciona de extremo a extremo. El workflow de imágenes de Kubernetes
   tampoco publica `post-service`; coordinar imagen, despliegue, proxy y auth
   antes de habilitarlo.
5. Revisar tiempos de espera: Flutter espera hasta 45 s para catálogo y alta
   de preferencias; el cliente interno de canción espera 40 s y music-service
   limita cada solicitud musical a 35 s. Spotify tiene 5 s por intento.
   La búsqueda y los álbumes pueden hacer varias peticiones y agotar el límite
   total; Gateway e Ingress deben permitir estos tiempos. Probar latencia real;
   `/health` y una conexión TCP no verifican Spotify, Redis ni la base.
6. Confirmar con Spotify que el tipo de aplicación, permisos, cuota y mercado
   permiten las consultas reales. Los géneros pueden venir vacíos; la app debe
   seguir manejando imágenes y campos opcionales ausentes.

### Datos existentes y dependencias

- La base puede contener `spotify_id` duplicados o registros incompletos.
  `PUBLICACION.id_cancion` referencia `CANCION.id_cancion`; reconciliar con
  respaldo y el procedimiento del equipo, sin borrar automáticamente filas
  ni perder esas referencias.
- La limpieza del detalle antiguo se ejecuta al iniciar `music-service` y cada
  30 minutos si tiene `DATABASE_URL`. Borra los detalles vencidos, no filas
  ni columnas. Si la base falla o el servicio está detenido, la limpieza puede
  no ocurrir a tiempo; verificar datos residuales y acordar su tratamiento.
- Los manifiestos locales usan dos réplicas de Gateway, `music-service` y
  `user-service`; son parámetros de ejemplo, no capacidad aprobada del clúster.
  Redis local no está autenticado. Adaptar seguridad, capacidad y políticas
  al entorno real.

## 4. Checklist para backend e infraestructura

### A. Preparar base de datos

1. Confirmar entorno, esquema, respaldo y permisos para migrar con el equipo
   propietario. No crear una base paralela ni aplicar cambios directamente en
   producción sin el procedimiento aprobado.
2. Revisar duplicados antes del índice único:

   ```sql
   SELECT spotify_id, COUNT(*)
   FROM CANCION
   WHERE spotify_id IS NOT NULL
   GROUP BY spotify_id
   HAVING COUNT(*) > 1;
   ```

3. Si hay duplicados, reconciliarlos preservando publicaciones y otras
   referencias. La migración de índice falla si quedan duplicados; no los
   fusiona automáticamente.
4. Aplicar mediante el mecanismo aprobado y en este orden:
   - `supabase/migrations/20261128140100_music_preference_metadata.sql`.
   - `supabase/migrations/20261128150000_song_detail_cache.sql`.
   - `supabase/migrations/20261128160000_unique_song_spotify_id.sql`.
5. Verificar columnas `nombre` y `artwork_url` en `PREFERENCIA_MUSICAL`, el
   índice único de `spotify_id` y las columnas de limpieza en `CANCION`.
   Confirmar permisos y que `user-service`, `post-service` y el servicio de
   limpieza consultan la base y esquema compartidos correctos.
6. Probar migración, datos existentes y procedimiento de recuperación primero
   en staging. No revertir una migración eliminando datos sin evaluación.

### B. Preparar configuración, Secrets y conectividad

1. En el gestor de secretos aprobado, configurar `SPOTIFY_CLIENT_ID` y
   `SPOTIFY_CLIENT_SECRET` para `music-service`, y `DATABASE_URL` para los
   servicios que la necesitan. Nunca incluir valores en documentación o Git.
   En los YAML locales las claves se leen de `meloop-secrets`; adaptar el
   mecanismo al clúster real sin sobrescribir otros secretos existentes.
2. Configurar `SPOTIFY_MARKET` con un código de dos letras válido para el
   mercado aprobado, por ejemplo `CL`. En el ConfigMap versionado está
   **vacío** y `music-service` no arrancará así.
3. Configurar `MUSIC_SERVICE_URL` para Gateway, `user-service` y, si se
   integra, `post-service`; también `USER_SERVICE_URL` y `AUTH_SERVICE_URL`.
   Validar DNS, puertos y políticas de red entre Pods.
4. Configurar `REDIS_URL` para `music-service` según el Redis real. Si usa
   contraseña o TLS, inyectar la URL desde el gestor de secretos y verificar
   compatibilidad y certificados; el ConfigMap local no contiene credenciales.
   Revisar también la URL de Redis fija del manifiesto local de `auth-service`.
5. Permitir DNS y salida HTTPS del `music-service` a `accounts.spotify.com`
   y `api.spotify.com`, y conectividad autorizada con Redis y PostgreSQL.
   Validar TLS y red desde el entorno real, sin imprimir credenciales.
6. Flutter debe apuntar al Gateway accesible mediante `API_BASE_URL` o
   `K8S_API_GATEWAY_URL`; producción exige HTTPS. Acordar URL, certificado,
   acceso desde dispositivos y CORS si corresponde al despliegue web.

### C. Construir y desplegar

1. Integrar y revisar los cambios con el equipo dueño del backend. Construir
   imágenes compatibles del mismo commit: Gateway, `user-service` y
   `music-service`. El workflow `k8s-images.yml` construye en PR y publica en
   pushes a `main` o ejecución manual; verificar tags y permisos del registro.
2. Usar imágenes publicadas identificadas por SHA o digest aprobado. Las
   imágenes `:dev` e `IfNotPresent` de Kind no deben asumirse disponibles en
   el clúster remoto.
3. Adaptar Deployments, Services, ConfigMaps, Secrets, Ingress, políticas de
   red y recursos al namespace y al flujo del equipo. No aplicar todas las
   plantillas locales ni reemplazar Secrets compartidos indiscriminadamente.
4. Aplicar primero migraciones y configuración; desplegar servicios y Gateway
   con el procedimiento aprobado. El manifiesto local usa Gateway `8080`,
   auth `8083`, user `8082` y music `8091`; confirmar puertos reales.
5. Revisar rollout, eventos, endpoints, logs sanitizados y conectividad entre
   servicios. Un Pod `Ready` solo indica que pasó su probe: no demuestra que
   Spotify o la base funcionen.

### D. Verificar antes de cerrar

Usar cuenta y datos de prueba. No copiar tokens, contraseñas ni Client Secret
en capturas o tickets; no probar cuota real provocando un 429 intencionalmente.

1. **Catálogo:** desde el Gateway, buscar `radiohead` con tipo `track` y
   `limit=5`; verificar envelope, resultados normalizados y campos opcionales.
   Probar artista, álbum y género curado; probar consulta inválida y vacía.
2. **Detalle y caché:** consultar dos veces un mismo ID válido por tipo.
   Confirmar con instrumentación de prueba o métricas que la segunda petición
   usa Redis y no llama otra vez a Spotify. Los logs actuales no garantizan
   por sí solos un contador de aciertos.
3. **Sesión:** verificar que el usuario autenticado consulta sus preferencias;
   sin token o con token inválido obtiene `401`. Confirmar que un `X-User-ID`
   distinto no cambia la identidad en estas rutas. Si auth no responde, esperar
   `503 AUTH_SERVICE_UNAVAILABLE`.
4. **Persistencia:** añadir una canción obtenida del catálogo; confirmar
   respuesta `200`, preferencia y una fila `CANCION` con título y artista.
   Verificar persistencia después de un reinicio controlado por el equipo.
   Al repetir la misma preferencia, esperar `409 ALREADY_EXISTS`; al alcanzar
   el límite por tipo, esperar `409 PREFERENCE_LIMIT`. Eliminar la preferencia
   de prueba y comprobar su desaparición.
5. **Concurrencia:** en un entorno de prueba, usar simultáneamente la misma
   canción y verificar una sola fila por `spotify_id`, conservando referencias.
6. **Fallos:** simular Redis no disponible, Spotify no disponible, 404 y 429
   en staging controlado; verificar códigos y `Retry-After` cuando se entrega.
   Si no se puede validar una canción, el alta no debe persistir parcialmente.
7. **Flutter:** probar búsqueda, fichas, alta/eliminación y errores desde el
   dispositivo objetivo; medir latencia y confirmar HTTPS en producción.
8. **Publicaciones:** mantenerlas fuera del alcance de liberación con canción
   hasta resolver proxy, identidad, despliegue y la función en Flutter.

### E. Preparar recuperación

- Antes de desplegar, registrar la imagen y configuración anterior, confirmar
  respaldo recuperable y acordar responsables y criterios para detener la
  liberación o volver a la versión anterior.
- Ante fallos, detener la liberación y coordinar un rollback gradual con el
  equipo. Comprobar compatibilidad de la versión anterior con las migraciones
  y los datos nuevos; no borrar Pods, bases ni columnas como solución rápida.
- Después de recuperar, repetir las pruebas funcionales y registrar los
  incidentes sin incluir tokens, contraseñas ni datos sensibles.

## 5. Información que debe entregar el equipo de backend

- Estado de integración de esta rama con las ramas responsables de
  publicaciones, autenticación y preferencias.
- Entorno, namespace, URL HTTPS del Gateway, DNS y puertos de los servicios;
  no enviar secretos por chat.
- Quién administra Spotify y puede rotar/configurar credenciales y mercado.
- Base y esquema compartidos, responsable de migraciones, respaldo y resultado
  de la revisión de duplicados.
- Redis disponible, autenticación/TLS y modo aprobado de inyectar su URL.
- Registro e imágenes aprobadas, acceso a GHCR, Ingress y políticas de red.
- Responsable de resolver el registro de `DATABASE_URL`, los timeouts y la
  autenticación y despliegue de publicaciones.
- Evidencia sanitizada de CI, rollout y pruebas de aceptación del apartado 4.

## 6. Referencias

- Contrato HTTP: `docs/openapi.yaml`.
- Catálogo: `services/music-service/`; preferencias: `services/user-service/`.
- Proxy: `services/api-gateway/routes/routes.go` y
  `services/api-gateway/controllers/proxy_controller.go`.
- Cliente y validación de canción: `services/common/musictrack/`.
- Despliegue local: `k8s/README.md`, `k8s/music-service.yaml` y
  `k8s/user-service.yaml`.
- CI: `.github/workflows/go.yml` y `.github/workflows/k8s-images.yml`.
- Pruebas PostgreSQL: con `MUSIC_TEST_DATABASE_URL` apuntando a una base de
  pruebas dedicada que permita crear y borrar esquemas, ejecutar
  `go test -count=1 -run '^TestEnsureTrackConcurrentPostgres$' ./services`
  desde `services/music-service`, y
  `go test -count=1 -run '^TestMusicPreferencesPostgresDuplicatesAndLimit$' ./repositories`
  desde `services/user-service`. Sin esa variable se omiten.
