import 'package:flutter/foundation.dart';

/// Instantánea de la pista que el usuario está escuchando actualmente en Spotify.
///
/// ## Guía para integración futura con Spotify (IA / Desarrolladores)
/// Este modelo está diseñado para mapear directamente la respuesta de:
/// - Spotify Web API: `GET https://api.spotify.com/v1/me/player/currently-playing`
/// - O el futuro proxy del backend en `music-service`:
///   `GET /v1/music/spotify/now-playing`
///
/// Cuando se implemente la integración real:
/// 1. Crear un `factory SpotifyNowPlaying.fromSpotifyJson(Map<String, dynamic>)`
///    mapeando `item.id`, `item.name`, `item.album.name`, `item.artists[0].name`,
///    `item.album.images[0].url`, `progress_ms`, `item.duration_ms` y `is_playing`.
/// 2. Alimentar `SpotifyPlaybackController.shared.setNowPlaying(...)` desde el
///    servicio de sincronización (polling cada 10-15s o WebSocket).
class SpotifyNowPlaying {
  const SpotifyNowPlaying({
    required this.trackId,
    required this.title,
    required this.album,
    required this.artist,
    required this.isPlaying,
    this.artworkUrl,
    this.position = Duration.zero,
    this.duration = Duration.zero,
  });

  final String trackId;
  final String title;
  final String album;
  final String artist;
  final bool isPlaying;
  final String? artworkUrl;
  final Duration position;
  final Duration duration;

  SpotifyNowPlaying copyWith({
    bool? isPlaying,
    Duration? position,
    Duration? duration,
  }) {
    return SpotifyNowPlaying(
      trackId: trackId,
      title: title,
      album: album,
      artist: artist,
      isPlaying: isPlaying ?? this.isPlaying,
      artworkUrl: artworkUrl,
      position: position ?? this.position,
      duration: duration ?? this.duration,
    );
  }
}

/// Controlador global del estado de reproducción de Spotify en Meloop.
///
/// ## Arquitectura de integración futura con Spotify (para IAs futuras)
///
/// ### Estado actual (sin Spotify conectado)
/// - [isConnected] inicia en `false` y [currentTrack] inicia en `null`.
/// - Mientras [isListening] sea `false`:
///   1. El widget **"Escuchando"** en `FeedScreen` (`_buildListeningTo` en
///      desktop y `_buildMobileListeningCard` en móvil) **NO se muestra**.
///   2. El mini reproductor de la navbar (`DesktopAppHeader._HeaderMiniPlayer`)
///      se renderiza en estado **inactivo / deshabilitado** (`Spotify inactivo`).
///
/// ### Dónde conectar la integración real con Spotify
/// 1. **Vinculación OAuth 2.0 (PKCE):**
///    - Implementar [connectSpotify] para iniciar el flujo OAuth con los scopes:
///      `user-read-currently-playing`, `user-read-playback-state` y
///      `user-modify-playback-state` (idealmente vía `music-service` / `auth-service`).
/// 2. **Sincronización de pista actual:**
///    - Implementar [startPolling] / [refreshNowPlaying] llamando al endpoint
///      proxy del backend (`GET /v1/music/spotify/now-playing`) y actualizando
///      con [setNowPlaying]. Si Spotify responde `204 No Content` o el usuario
///      no está reproduciendo nada, llamar `setNowPlaying(null)` para ocultar
///      automáticamente el widget "Escuchando" y pasar la navbar a estado inactivo.
/// 3. **Controles remotos en la navbar:**
///    - Conectar [togglePlayPause], [skipNext] y [skipPrevious] con los endpoints
///      de control de Spotify (`PUT /v1/me/player/play|pause`,
///      `POST /v1/me/player/next|previous` o su proxy en `music-service`).
/// 4. **Limpieza al cerrar sesión:**
///    - Llamar [clear] en el cierre de sesión para olvidar tokens y estado actual.
///
/// ### Consumidores UI ya suscritos a este controlador
/// - `lib/widgets/desktop_app_header.dart` → `_HeaderMiniPlayer`
/// - `lib/screens/feed_screen.dart` → `_buildListeningTo` y `_MobileFeedCollapsibleHeader`
class SpotifyPlaybackController extends ChangeNotifier {
  SpotifyPlaybackController._();

  static final SpotifyPlaybackController shared = SpotifyPlaybackController._();

  bool _isConnected = false;
  SpotifyNowPlaying? _currentTrack;

  /// Indica si la cuenta de Meloop tiene una sesión de Spotify vinculada.
  bool get isConnected => _isConnected;

  /// Pista actualmente en reproducción en Spotify, o `null` si no hay actividad.
  SpotifyNowPlaying? get currentTrack => _currentTrack;

  /// `true` únicamente cuando hay una sesión activa de Spotify reproduciendo
  /// una pista real. Controla la visibilidad del widget "Escuchando" y el
  /// estado activo del reproductor en la navbar.
  bool get isListening => _isConnected && _currentTrack != null;

  bool get isPlaying => _currentTrack?.isPlaying ?? false;

  /// Actualiza la pista en reproducción recibida desde Spotify / `music-service`.
  /// Pasar `null` oculta el widget "Escuchando" y desactiva el control de navbar.
  void setNowPlaying(SpotifyNowPlaying? track, {bool connected = true}) {
    _isConnected = connected;
    _currentTrack = track;
    notifyListeners();
  }

  /// TODO(spotify-integration): Iniciar flujo OAuth PKCE con Spotify y
  /// comenzar a consultar `now-playing` periódicamente tras vincular la cuenta.
  Future<void> connectSpotify() async {
    // Pendiente de implementación cuando `music-service` exponga OAuth de Spotify.
  }

  /// TODO(spotify-integration): Invocar `PUT /v1/me/player/play` o `pause`
  /// (vía proxy de `music-service`) y reflejar el estado devuelto.
  Future<void> togglePlayPause() async {
    final track = _currentTrack;
    if (!isListening || track == null) return;
    _currentTrack = track.copyWith(isPlaying: !track.isPlaying);
    notifyListeners();
  }

  /// TODO(spotify-integration): Invocar `POST /v1/me/player/next` (vía proxy)
  /// y refrescar la pista actual.
  Future<void> skipNext() async {
    if (!isListening) return;
  }

  /// TODO(spotify-integration): Invocar `POST /v1/me/player/previous` (vía
  /// proxy) y refrescar la pista actual.
  Future<void> skipPrevious() async {
    if (!isListening) return;
  }

  /// Restablece el estado a desconectado/inactivo (por ejemplo al cerrar sesión
  /// o cuando finaliza la reproducción).
  void clear() {
    if (!_isConnected && _currentTrack == null) return;
    _isConnected = false;
    _currentTrack = null;
    notifyListeners();
  }
}
