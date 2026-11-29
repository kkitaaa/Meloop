
Convenciones de Organización del Proyecto Flutter (/lib):

Proyecto Base: La aplicación se creó correctamente dentro de la ruta /app/flutter_app.

Plataformas: El proyecto ya está inicializado y probado. Corre de forma nativa tanto en Windows como en Android con la misma base de código.

Arquitectura Inicial: Para evitar que todos los archivos terminen mezclados, la carpeta lib/ quedó dividida de esta forma:

/core: Configuraciones globales de la app (temas, colores, network, constantes).

/features: Cada funcionalidad fuerte tiene su propia carpeta (auth, chat, music, posts, profile). La idea es que cada uno trabaje en su feature sin chocar con el resto.

/shared: Cosas reciclables que usaremos en varios lados (botones personalizados, modelos de datos, etc).

Archivos autogenerados por Flutter
Al crear el proyecto se generaron varias carpetas base. Acá un resumen rápido:

pubspec.yaml: Es el archivo clave. Acá es donde vamos a ir agregando las dependencias (librerías externas) y los assets (imágenes, fuentes).

android/, windows/ (y otras como ios/, web/): Contienen el código nativo de cada sistema. Por regla general no las vamos a tocar, a menos que necesitemos meter mano en permisos específicos de Android o Windows.

build/ y ocultas (.dart_tool, .idea): Son carpetas que guardan caché y la compilación de la app. Git las ignora automáticamente, así que no se preocupen por eso.

main.dart: Inicializa el MaterialApp de Meloop.

## Conexión con el API Gateway

La pantalla **Probar conexión con API** (icono de nube en el feed) ejecuta
`GET /api/demo` al abrirse y permite enviar un mensaje con `POST /api/demo`.
El feed también consume `GET /api/feed` con categoría y paginación (`page`,
`pageSize`). Los filtros recientes, amigos y sugeridos consultan categorías
distintas; el scroll infinito y el botón «Cargar más blogs» solicitan la página
siguiente y respetan `hasMore`.
El cliente HTTP y la URL base están centralizados en `lib/services/api_client.dart`
y `lib/config/api_config.dart`. Las respuestas siguen el envelope
`{ "success": true, "data": ..., "error": null }`.

### Autenticación actual

El registro solicita fecha de nacimiento y comprueba la edad mínima y los
requisitos de contraseña antes de enviarla al backend. El inicio de sesión usa
correo y el `session_token` actual, almacenado de forma segura; no implementa
todavía JWT con refresh token ni login por nombre de usuario.

La recuperación usa `POST /auth/password-recovery` y
`POST /auth/password-recovery/reset`. En la aplicación se puede pegar el
enlace recibido o su token. Para probarla de extremo a extremo, el equipo debe
configurar SMTP, la URL de recuperación y el Gateway. Si falta SMTP, el backend
actual simula el envío y registra el enlace: no usar ese modo en producción.
El enlace actual requiere copiarlo a la aplicación; no hay deep link automático.
La reactivación y los roles dependen de contratos adicionales del backend.

Los elementos del feed son datos de demostración servidos por el API Gateway.
El post-service todavía no implementa una API HTTP ni persistencia para
publicaciones, por lo que estos datos no representan publicaciones reales.

### Crear publicaciones

Por ahora, el editor permite publicar solo texto de hasta 2000 caracteres.
Envía `POST /api/v1/posts` como `application/json`, con `content`,
`media_urls: []` y `music_id: ""`. Imágenes, audio y canciones permanecen
deshabilitados hasta integrar el flujo de subida multimedia; las imágenes se
deberán subir primero mediante `POST /api/v1/posts/media` y luego enviar sus URL
en `media_urls`.

`features/music/presentation/music_search_screen.dart` contiene
`MusicSearchScreen(mode)`, reutilizable en los modos `pickForPost`,
`pickForPreference` y `browse`. Busca después de 400 ms y desde dos caracteres;
las pestañas Canciones, Artistas, Álbumes y Géneros consultan
`GET /v1/music/search?q=<texto>&type=<track|artist|album|genre>&offset=<n>`.
El cliente envía `limit=10` por defecto y permite hasta 20 resultados; el backend
combina páginas de Spotify de hasta 10. Acepta el JSON nativo de Spotify o
el envelope Meloop `{success, data, error}` con resultados normalizados. Cada
resultado usa el ID, nombre, artistas e imagen, que puede estar ausente.
Los modos de selección devuelven el resultado a la pantalla previa: el
selector de publicaciones solo admite canciones y el de preferencias, canciones
y artistas. `browse` abre la ficha musical para canciones, artistas y álbumes.
La pestaña **Artistas y canciones** incorpora este buscador directamente y usa
el mismo `ApiClient`. Sus secciones de recomendaciones, tendencias y actividad
de amigos muestran que aún no están disponibles; no inventan datos si falla el
servicio. Los ejemplos antiguos solo se habilitan explícitamente con
`--dart-define=MUSIC_DEMO=true` y se identifican como ejemplos.

La app no necesita iniciar sesión en Spotify ni contiene credenciales. El
`music-service` obtiene el token con Client Credentials y requiere que
`SPOTIFY_MARKET` se configure con un código ISO 3166-1 alpha-2, porque Spotify
indica que sin país ni token de usuario los resultados pueden considerarse no
disponibles. El modo `genre` de Meloop usa un catálogo curado por el backend;
no se reenvía como `type=genre` a Spotify.

**Dependencia del backend:** `post-service` expone `POST /api/v1/posts`; el
Gateway debe reenviar esa ruta al servicio conservando el prefijo. La
configuración versionada del Gateway aún no incluye ese proxy. El catálogo
musical está implementado en `services/music-service` y sus rutas están
registradas en el Gateway; el servicio debe construirse y desplegarse, y el
clúster debe recibir las credenciales y el market requeridos.

#### Contrato requerido del catálogo musical

- `GET /v1/music/search?q=<texto>&type=<track|artist|album|genre>&offset=<n>&limit=10`
  devuelve `data.results`, `offset`, `limit` y `total` con resultados normalizados
  en el envelope Meloop. Los géneros tienen IDs propios de Meloop.
- `GET /v1/music/tracks/{spotifyId}`,
  `GET /v1/music/artists/{spotifyId}` y
  `GET /v1/music/albums/{spotifyId}` devuelven en `data` el detalle normalizado:
  `spotify_id`, `name`, `artists`, `album`, `image_url`, `external_url`,
  `genres` y `tracks`. Los campos de imagen y URL pueden ser nulos; Spotify
  puede no entregar géneros. El cliente también acepta el formato nativo anterior.
- La ruta `type=genre` es una extensión Meloop atendida por el catálogo curado
  en backend; Spotify Search no admite `genre` como tipo de resultado.
- Client ID/Secret y token Spotify permanecen en el servidor/Kubernetes. No
  se deben incluir en Flutter, assets, `--dart-define` ni el repositorio.
- Para esta búsqueda pública de catálogo no se necesita OAuth de Spotify por
  usuario. Preferencias personales Meloop siguen usando autenticación Meloop.

Referencias: [Spotify Search](https://developer.spotify.com/documentation/web-api/reference/search),
[Get Track](https://developer.spotify.com/documentation/web-api/reference/get-track),
[Get Artist](https://developer.spotify.com/documentation/web-api/reference/get-an-artist),
[Get Album](https://developer.spotify.com/documentation/web-api/reference/get-an-album)
y [Client Credentials](https://developer.spotify.com/documentation/web-api/tutorials/client-credentials-flow).

### Búsqueda global

El feed abre `lib/features/search/presentation/global_search_screen.dart` desde
el botón de búsqueda. Al enviar una consulta de al menos dos caracteres, consulta
en paralelo:

- `GET /v1/search/users?q=<texto>` con `data.items` (`id_usuario`, `username`
  o `nombre`, `avatar_url`, `nivel` y `friend_status`).
- `GET /v1/search/posts?q=<texto>&filter=<text|song|artist|genre>` con
  `data.items` en formato de publicación compatible con Post Card.
- `GET /v1/music/search?q=<texto>&type=<track|artist|album|genre>&offset=<n>`.
  La búsqueda global usa `type=track` y `offset=0`; el buscador musical envía
  el tipo seleccionado y el offset de paginación.

Cada pestaña conserva sus propios resultados, error y reintento; una fuente
fallida no bloquea las otras. Cambiar el texto cancela las solicitudes previas.
Al vaciar el campo se muestran hasta cinco búsquedas recientes de la sesión.
La acción Agregar usa `POST /v1/social/friends/requests` con `id_usuario`.
Al tocar un resultado musical se abre su ficha; **Explorar música** permite
buscar también artistas, álbumes y géneros.

**Dependencia del backend:** este Gateway aún no registra `/v1/search/users`
ni `/v1/search/posts`; esas pestañas muestran su estado de error/reintento
hasta que BU-01 y BU-02 estén disponibles. La búsqueda musical está registrada,
pero requiere que `music-service` esté desplegado y configurado.

### Preferencias musicales

Desde el menú de ajustes del feed se abre
`features/music/presentation/music_preferences_screen.dart`. La pantalla carga
preferencias con `GET /v1/music/preferences`, agrega con `POST` al mismo recurso
(`type`, `item_id`, `name` y `artwork_url` opcional) y elimina con
`DELETE /v1/music/preferences/{type}/{item_id}`. La respuesta de lectura y
escritura usa el envelope habitual; `data.preferences` incluye `songs`,
`artists` y `genres`, y `data.limits` indica el máximo para `track`, `artist`
y `genre`. Las canciones y artistas se eligen con `MusicSearchScreen`; los
géneros usan autocompletado desde `/v1/music/search?type=genre`.
`ALREADY_EXISTS` y `PREFERENCE_LIMIT` muestran mensajes específicos.

**Dependencia del backend:** catálogo y preferencias están implementados en esta
rama y enrutados a `music-service` y `user-service`, respectivamente. Para
usarlos en un entorno real deben desplegarse las versiones compatibles,
configurarse Spotify y la base de datos, aplicar las migraciones y validar
la sesión de Meloop. El perfil propio carga sus artistas desde preferencias;
las preferencias de otros perfiles todavía no están disponibles en esta vista.

### Ficha musical

`MusicDetailScreen(type, spotifyId)` consulta
`GET /v1/music/{tracks|artists|albums}/{id}` y muestra el contenido específico,
incluidas las canciones de un álbum y los géneros de un artista. Desde una
canción o artista se puede consultar/agregar la preferencia del usuario;
`external_url` abre Spotify fuera de la aplicación con `url_launcher`.
La Post Card abre la ficha cuando el post incluye `song_id` (o
`spotify_track_id`); los resultados musicales y preferencias también navegan a
ella. Las fichas se sirven por `music-service`; las preferencias requieren el
endpoint autenticado descrito arriba.

### Prueba en Windows contra staging

Desde `app/flutter_app`, con Flutter y el dispositivo Windows configurados:

```powershell
flutter run -d windows --dart-define=FLUTTER_ENV=staging --dart-define=API_BASE_URL=https://meloop-acofre.dev.censei.cl
```

La URL solo selecciona el Gateway: no despliega servicios ni garantiza que
staging tenga esta versión, migraciones o credenciales Spotify configuradas.
No se deben pasar secretos Spotify por `--dart-define`. La publicación con
canción continúa deshabilitada hasta integrar el endpoint y la autenticación
de forma segura. Para pruebas aisladas sin backend real:

```powershell
flutter test --no-pub test\features\music test\features\search\global_search_screen_test.dart test\features\profile\profile_screen_test.dart
```

En Artistas y canciones, la búsqueda llama a `/v1/music/search` con el tipo,
consulta y offset seleccionados; las fichas consultan
`/v1/music/{tracks|artists|albums}/{id}`. El Gateway debe enrutar estas rutas a
`music-service`, que necesita Spotify configurado. Recomendaciones, tendencias y
actividad de amigos requieren contratos y datos adicionales; el endpoint
existente de recomendaciones no es todavía el contrato de las tarjetas de álbum.

### Guardados y compartir publicaciones

La Post Card permite guardar y compartir. Desde el perfil propio se abre
**Guardados**, que consulta `GET /v1/me/saved?offset=<n>&limit=20`; la respuesta
espera `data.items` y `data.hasMore`. Guardar usa
`POST /v1/me/saved` con `post_id`; quitar usa
`DELETE /v1/me/saved/{post_id}`. Los elementos eliminados se devuelven con
`post: null` o `is_available: false` para mostrar el aviso y permitir quitarlos.

La hoja Compartir carga amigos mediante
`GET /v1/social/friends?limit=100` y envía la selección con
`POST /v1/posts/{id}/share` y `recipient_id`. Los errores `NOT_FRIENDS` y
`BLOCKED` se presentan como "No puedes compartir con esta persona".

**Dependencia del backend:** el Gateway enruta `/v1/social`, pero este
repositorio todavía no implementa la lectura de amigos para compartir, las rutas
de guardados ni `POST /v1/posts/{id}/share`. La UI y el cliente usan el contrato
descrito arriba; guardar, cargar y compartir requieren completar esos endpoints
en los servicios correspondientes y enrutar `/v1/me/saved` y `/v1/posts` en el
Gateway.

### Conexión local

Inicia el gateway desde la raíz del repositorio:

```powershell
cd services/api-gateway
go run .
```

La URL predeterminada es `http://localhost:8080` en Windows, iOS simulador y
desktop; en el emulador Android es `http://10.0.2.2:8080`. Para un teléfono
físico, conecta ambos dispositivos a la misma red e indica la IP local del
equipo donde corre el gateway:

```powershell
cd app/flutter_app
flutter run --dart-define=API_BASE_URL=http://192.168.1.10:8080
```

Reemplaza `192.168.1.10` por la IP real del equipo. Permite conexiones entrantes
al puerto `8080` en el firewall. En Android, el tráfico HTTP sin TLS se permite
solo en el manifiesto de depuración; para producción configura HTTPS.

Prueba los endpoints directamente:

```powershell
Invoke-RestMethod http://localhost:8080/api/demo
Invoke-RestMethod -Uri http://localhost:8080/api/demo -Method Post `
  -ContentType 'application/json' -Body '{"message":"Hola desde Flutter"}'
Invoke-RestMethod "http://localhost:8080/api/feed?category=recent&page=1&pageSize=5"
```

### Validación automatizada

Con el API Gateway ejecutándose en otra terminal, desde `app/flutter_app`:

```powershell
flutter test
flutter test integration_test/api_gateway_test.dart -d windows
flutter test integration_test/api_gateway_test.dart -d <id-del-emulador>
```

La prueba de integración envía el `GET` y el `POST` reales desde Flutter. El
emulador Android predeterminado usa `10.0.2.2`; Windows usa `localhost`. Para
un teléfono físico, usa `--dart-define=API_BASE_URL=http://<ip-del-equipo>:8080`.