class GamificationRewardInfo {
  const GamificationRewardInfo({
    required this.id,
    required this.type,
    this.name,
    this.description,
  });

  final String id;
  final String type;
  final String? name;
  final String? description;

  factory GamificationRewardInfo.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('Una recompensa tiene datos inválidos.');
    }
    final id = (json['id'] ?? json['id_recompensa'] ?? '').toString().trim();
    final type = (json['tipo'] ?? json['type'] ?? '').toString().trim();
    final rawName = (json['nombre'] ?? json['name'])?.toString().trim();
    final rawDesc = (json['descripcion'] ?? json['description'])
        ?.toString()
        .trim();
    return GamificationRewardInfo(
      id: id,
      type: type,
      name: (rawName != null && rawName.isNotEmpty) ? rawName : null,
      description: (rawDesc != null && rawDesc.isNotEmpty) ? rawDesc : null,
    );
  }
}

class GamificationProgress {
  const GamificationProgress({
    required this.level,
    required this.xp,
    required this.xpNeeded,
    this.progressPercent,
    this.leveledUp = false,
    this.unlockedRewards = const [],
    this.nextRewards = const [],
  });

  final int level;
  final int xp;
  final int xpNeeded;
  final double? progressPercent;
  final bool leveledUp;
  final List<GamificationRewardInfo> unlockedRewards;
  final List<GamificationRewardInfo> nextRewards;

  /// Umbrales reales de la tabla `NIVEL` en PostgreSQL (`supabase/seed.sql`):
  /// Nivel 1 -> 100, Nivel 2 -> 250, Nivel 3 -> 500, Nivel 4 -> 1000.
  static int nextLevelThreshold(int currentLevel) {
    return switch (currentLevel) {
      <= 1 => 100,
      2 => 250,
      3 => 500,
      4 => 1000,
      _ => currentLevel * 250,
    };
  }

  /// Parsea tanto `GET /api/v1/gamification/me/progress` como
  /// `POST /api/v1/gamification/xp`.
  factory GamificationProgress.fromJson(Object? json) {
    if (json is! Map<String, dynamic>) {
      throw const FormatException('El progreso de gamificación es inválido.');
    }

    // `POST /api/v1/gamification/xp` envuelve los datos bajo `progress`.
    final Map<String, dynamic> source = json['progress'] is Map<String, dynamic>
        ? json['progress'] as Map<String, dynamic>
        : json;

    final rawLevel =
        source['nivel_actual'] ?? source['current_level'] ?? source['nivel'];
    final rawXp =
        source['experiencia_actual'] ??
        source['current_xp'] ??
        source['experiencia'];
    final rawNextXp =
        source['experiencia_proximo'] ??
        source['experiencia_requerida'] ??
        source['xp_needed'];
    final rawPercent = source['porcentaje_avance'];
    final leveledUp = source['leveled_up'] == true;

    final level = rawLevel is num && rawLevel.toInt() > 0
        ? rawLevel.toInt()
        : 1;
    final xp = rawXp is num && rawXp.toInt() >= 0 ? rawXp.toInt() : 0;
    final xpNeeded = rawNextXp is num && rawNextXp.toInt() > 0
        ? rawNextXp.toInt()
        : nextLevelThreshold(level);

    final rawUnlocked =
        json['unlocked_rewards'] ??
        source['unlocked_rewards'] ??
        source['recompensas_obtenidas'];
    final rawNextRewards = source['proximas_recompensas'];

    List<GamificationRewardInfo> parseRewards(Object? raw) {
      if (raw is! List) return const [];
      return raw
          .whereType<Map<String, dynamic>>()
          .map(GamificationRewardInfo.fromJson)
          .toList();
    }

    return GamificationProgress(
      level: level,
      xp: xp,
      xpNeeded: xpNeeded,
      progressPercent: rawPercent is num ? rawPercent.toDouble() : null,
      leveledUp: leveledUp,
      unlockedRewards: parseRewards(rawUnlocked),
      nextRewards: parseRewards(rawNextRewards),
    );
  }
}
