import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../../../models/gamification_progress.dart';
import '../../../services/api_client.dart';
import '../../../services/auth_session.dart';

/// Controlador de gamificación conectado al backend real (`gamification-service`
/// y `user-service`), manteniendo animaciones fluidas, retroalimentación de
/// subida de nivel y respaldo persistente por usuario cuando algún endpoint
/// remoto no está disponible temporalmente.
class GamificationDemoController extends ChangeNotifier {
  GamificationDemoController._();

  static final instance = GamificationDemoController._();
  static const _storagePrefix = 'meloop.gamification.progress.';

  final FlutterSecureStorage _storage = const FlutterSecureStorage();

  int level = 3;
  int xp = 70;
  int xpNeeded = 100;
  Color? activePinColor;
  bool rgbFrameUnlocked = false;
  bool rgbFrameEquipped = false;
  bool isSyncedWithBackend = false;
  String? _syncedUserId;
  List<GamificationRewardInfo> unlockedRewards = const [];
  final Set<String> _rewardedLikePostIds = <String>{};
  LevelUpReward? _pendingLevelUp;

  static const int _maxStoredRewardedPosts = 300;

  int get experienceNeeded => xpNeeded > 0 ? xpNeeded : 100;

  /// Registra un post como ya premiado (por ejemplo si ya venía con `is_liked`
  /// desde el servidor) para evitar que quitar y volver a dar like farmee XP.
  void markLikeAlreadyRewarded(String postId) {
    final normalized = postId.trim();
    if (normalized.isEmpty) return;
    _rewardedLikePostIds.add(normalized);
  }

  /// Anti-farmeo en cliente (complementa la idempotencia del backend):
  /// - No otorga XP al dar like a publicaciones propias.
  /// - Solo otorga XP una vez por `postId` (spamear like/unlike no suma XP).
  bool canClaimLikeXp(String? postId, {bool isOwnPost = false}) {
    if (isOwnPost) return false;
    final normalized = postId?.trim();
    if (normalized == null || normalized.isEmpty) return true;
    return !_rewardedLikePostIds.contains(normalized);
  }

  void setActivePinColor(Color? color) {
    if (activePinColor == color) return;
    activePinColor = color;
    notifyListeners();
  }

  LevelUpReward? takePendingLevelUp() {
    final reward = _pendingLevelUp;
    _pendingLevelUp = null;
    return reward;
  }

  /// Sincroniza nivel y experiencia reales desde el backend para la sesión activa.
  /// Para cualquier usuario autenticado desactiva de inmediato el estado demo
  /// (Nivel 3 / 70 XP), inicializa desde Nivel 1 / 0 XP (o último progreso real
  /// guardado para esa cuenta) y consulta `GET /api/v1/gamification/me/progress`
  /// con respaldo a `GET /v1/users/me/profile`.
  Future<bool> syncFromBackend(ApiClient apiClient) async {
    final userId = apiClient.currentUserId?.trim();
    if (userId == null || userId.isEmpty) return false;

    final alreadySyncedSameUser =
        isSyncedWithBackend && _syncedUserId == userId;
    if (!alreadySyncedSameUser) {
      // Desactivamos los valores demo síncronamente antes del primer frame.
      level = 1;
      xp = 0;
      xpNeeded = GamificationProgress.nextLevelThreshold(1);
      rgbFrameUnlocked = false;
      rgbFrameEquipped = false;
      unlockedRewards = const [];
      _rewardedLikePostIds.clear();
      _pendingLevelUp = null;
      _syncedUserId = userId;
      isSyncedWithBackend = true;
    }

    // Restauramos el último progreso real guardado para este usuario (si existe)
    // mientras llegan los datos remotos, o como respaldo si el clúster falla.
    if (!alreadySyncedSameUser) {
      await _restoreCachedProgress(userId);
    }

    try {
      final resp = await apiClient.getGamificationProgress();
      final progress = resp.data;
      if (progress != null) {
        _syncedUserId = userId;
        applyServerProgress(
          level: progress.level,
          xp: progress.xp,
          xpNeeded: progress.xpNeeded,
          unlockedRewards: progress.unlockedRewards,
          triggerLevelUpBanner: alreadySyncedSameUser,
        );
        await _persistProgress(
          userId: userId,
          level: level,
          xp: xp,
          xpNeeded: xpNeeded,
        );
        return true;
      }
    } catch (_) {
      // Respalda con el perfil propio de user-service si gamification-service falla.
    }

    try {
      final profileResp = await apiClient.getOwnProfile();
      final profile = profileResp.data;
      if (profile != null) {
        _syncedUserId = userId;
        applyServerProgress(
          level: profile.level,
          xp: profile.experience,
          xpNeeded: GamificationProgress.nextLevelThreshold(profile.level),
          triggerLevelUpBanner: alreadySyncedSameUser,
        );
        await _persistProgress(
          userId: userId,
          level: level,
          xp: xp,
          xpNeeded: xpNeeded,
        );
        return true;
      }
    } catch (_) {
      // Mantiene el progreso real restaurado (o Nivel 1 / 0 XP) sin mostrar demo.
    }

    notifyListeners();
    return false;
  }

  /// Aplica valores reales devueltos por el servidor, conservando el confeti y
  /// los desbloqueos cuando ocurre una subida de nivel.
  void applyServerProgress({
    required int level,
    required int xp,
    int? xpNeeded,
    List<GamificationRewardInfo>? unlockedRewards,
    bool triggerLevelUpBanner = false,
  }) {
    final previousLevel = this.level;
    final safeLevel = level > 0 ? level : 1;
    final safeXp = xp >= 0 ? xp : 0;
    final resolvedNextXp = (xpNeeded != null && xpNeeded > 0)
        ? xpNeeded
        : GamificationProgress.nextLevelThreshold(safeLevel);

    this.level = safeLevel;
    this.xp = safeXp;
    this.xpNeeded = resolvedNextXp;
    isSyncedWithBackend = true;

    if (unlockedRewards != null) {
      this.unlockedRewards = unlockedRewards;
      if (unlockedRewards.any((r) => r.type.toUpperCase().contains('MARCO'))) {
        rgbFrameUnlocked = true;
      }
    }
    if (safeLevel >= 4) {
      rgbFrameUnlocked = true;
    }

    if (triggerLevelUpBanner && safeLevel > previousLevel) {
      final firstReward =
          (unlockedRewards != null && unlockedRewards.isNotEmpty)
          ? unlockedRewards.first
          : null;
      _pendingLevelUp = LevelUpReward(
        level: safeLevel,
        name: firstReward?.name ?? 'Marco RGB',
        description:
            firstReward?.description ??
            'Subiste al nivel $safeLevel y desbloqueaste nuevas recompensas.',
      );
    }

    notifyListeners();
  }

  /// Actualiza la XP de forma inmediata (optimista) para reflejar el `+10 XP`
  /// en la barra sin latencia visual.
  void grantLikeXp({int amount = 10}) {
    final targetXp = experienceNeeded;
    xp += amount;
    while (xp >= targetXp) {
      xp -= targetXp;
      level++;
      rgbFrameUnlocked = true;
      _pendingLevelUp = LevelUpReward(
        level: level,
        name: 'Marco RGB',
        description: 'Un marco animado multicolor para tu perfil.',
      );
    }
    notifyListeners();
  }

  /// Aplica `+10 XP` de forma inmediata en la UI y lo persiste en el backend real
  /// (`POST /api/v1/gamification/xp`) cuando existe una sesión autenticada.
  ///
  /// Devuelve `true` solo si el post era elegible para XP (no propio y no
  /// premiado previamente), bloqueando el farmeo por spam de like/unlike.
  Future<bool> grantLikeXpWithBackend({
    ApiClient? apiClient,
    String? postId,
    bool isOwnPost = false,
    int amount = 10,
  }) async {
    if (!canClaimLikeXp(postId, isOwnPost: isOwnPost)) {
      return false;
    }
    final normalizedPostId = postId?.trim();
    if (normalizedPostId != null && normalizedPostId.isNotEmpty) {
      _rewardedLikePostIds.add(normalizedPostId);
    }

    final previousLevel = level;
    grantLikeXp(amount: amount);

    final userId = (apiClient?.currentUserId ?? AuthSession.shared.user?.id)
        ?.trim();
    if (userId == null || userId.isEmpty) return true;

    final ownsClient = apiClient == null;
    final client = apiClient ?? ApiClient();
    try {
      final resp = await client.addExperience(userId: userId, xp: amount);
      final progress = resp.data;
      if (progress != null) {
        _syncedUserId = userId;
        final shouldBanner =
            progress.leveledUp &&
            _pendingLevelUp == null &&
            progress.level > previousLevel;
        applyServerProgress(
          level: progress.level,
          xp: progress.xp,
          xpNeeded: progress.xpNeeded,
          unlockedRewards: progress.unlockedRewards.isNotEmpty
              ? progress.unlockedRewards
              : null,
          triggerLevelUpBanner: shouldBanner,
        );
        await _persistProgress(
          userId: userId,
          level: level,
          xp: xp,
          xpNeeded: xpNeeded,
        );
      }
    } catch (_) {
      // Si el backend de gamificación no responde (ej. K8s pausado o servicio
      // inaccesible), persistimos el avance local por cuenta para que no se
      // pierda al reiniciar; en cuanto el backend responda, prevalece el servidor.
      await _persistProgress(
        userId: userId,
        level: level,
        xp: xp,
        xpNeeded: xpNeeded,
      );
    } finally {
      if (ownsClient) client.close();
    }
    return true;
  }

  Future<void> _restoreCachedProgress(String userId) async {
    try {
      final raw = await _storage.read(key: '$_storagePrefix$userId');
      if (raw == null || raw.isEmpty) return;
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) return;
      final savedRewarded = decoded['rewarded_likes'];
      if (savedRewarded is List) {
        for (final entry in savedRewarded) {
          final id = entry?.toString().trim();
          if (id != null && id.isNotEmpty) {
            _rewardedLikePostIds.add(id);
          }
        }
      }
      final savedLevel = decoded['level'];
      final savedXp = decoded['xp'];
      final savedXpNeeded = decoded['xp_needed'];
      if (savedLevel is int && savedXp is int) {
        applyServerProgress(
          level: savedLevel,
          xp: savedXp,
          xpNeeded: savedXpNeeded is int ? savedXpNeeded : null,
        );
      }
    } catch (_) {
      // Sin almacenamiento disponible (ej. tests headless); ignorar con seguridad.
    }
  }

  Future<void> _persistProgress({
    required String userId,
    required int level,
    required int xp,
    required int xpNeeded,
  }) async {
    try {
      final rewardedSnapshot =
          _rewardedLikePostIds.length > _maxStoredRewardedPosts
          ? _rewardedLikePostIds
                .skip(_rewardedLikePostIds.length - _maxStoredRewardedPosts)
                .toList()
          : _rewardedLikePostIds.toList();
      await _storage.write(
        key: '$_storagePrefix$userId',
        value: jsonEncode({
          'level': level,
          'xp': xp,
          'xp_needed': xpNeeded,
          'rewarded_likes': rewardedSnapshot,
        }),
      );
    } catch (_) {
      // Ignora fallos de almacenamiento en entornos sin canal de plataforma.
    }
  }

  void equipRgbFrame() {
    if (!rgbFrameUnlocked) return;
    rgbFrameEquipped = true;
    notifyListeners();
  }

  void resetSyncState() {
    isSyncedWithBackend = false;
    _syncedUserId = null;
    unlockedRewards = const [];
    _rewardedLikePostIds.clear();
    _pendingLevelUp = null;
    notifyListeners();
  }
}

class LevelUpReward {
  const LevelUpReward({
    required this.level,
    required this.name,
    required this.description,
  });

  final int level;
  final String name;
  final String description;
}
