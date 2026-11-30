import 'dart:async';
import 'dart:ui' show PlatformDispatcher;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../features/gamification/presentation/gamification_demo_controller.dart';
import '../features/profile/models/profile_customization.dart';

/// Controlador global de apariencia de Meloop.
///
/// Centraliza el modo de brillo (`Sistema`, `Claro`, `Oscuro` — disponible
/// desde Nivel 1 para todos los estilos), el estilo (`Papel`, `Plano cuadrado`,
/// `Squircle`, `Frutiger Aero`, `Neón nocturno`), la paleta de colores y el
/// fondo elegidos por el usuario para que toda la app refleje cambios en vivo.
///
/// Además soporta un `viewingOverride` temporal cuando se visita el perfil de
/// otro usuario: mientras ese perfil está abierto se muestra el tema de ese
/// usuario (conservando la preferencia de brillo del espectador), y al salir se
/// restaura automáticamente el tema personal del usuario actual.
///
/// TODO(backend): Al restaurar sesión (`GET /users/me/profile/customization`),
/// llamar a `applyServerPayload(json)` y, al guardar cambios desde el editor,
/// enviar `ownConfig.toJson()` a `PUT /users/me/profile/customization`.
class MeloopThemeController extends ChangeNotifier {
  MeloopThemeController._();

  static final MeloopThemeController instance = MeloopThemeController._();
  static const _appearanceStorageKey = 'meloop.appearance.mode';

  final FlutterSecureStorage _storage = const FlutterSecureStorage();

  ProfileCustomizationConfig _ownConfig = const ProfileCustomizationConfig();
  Object? _overrideOwner;
  ProfileCustomizationConfig? _overrideConfig;
  Brightness _platformBrightness = Brightness.light;

  /// Configuración visual efectiva en pantalla (respeta override temporal al
  /// visitar el perfil de otra persona).
  ProfileCustomizationConfig get config => _overrideConfig ?? _ownConfig;

  /// Configuración propia del usuario autenticado.
  ProfileCustomizationConfig get ownConfig => _ownConfig;

  bool get isViewingOtherProfile => _overrideConfig != null;

  MeloopAppearanceMode get appearanceMode => _ownConfig.appearanceMode;
  MeloopAppStyle get appStyle => config.appStyle;
  MeloopColorTheme get colorTheme => config.colorTheme;
  MeloopBackgroundPattern get backgroundPattern => config.backgroundPattern;
  Brightness get platformBrightness => _platformBrightness;

  /// Indica si la interfaz debe renderizarse en modo oscuro.
  /// `Neón nocturno` es siempre oscuro; el resto de estilos respeta
  /// `appearanceMode` (`Sistema`, `Claro` u `Oscuro`) desde Nivel 1.
  bool get isDarkMode {
    if (config.appStyle == MeloopAppStyle.neonNight) return true;
    return switch (appearanceMode) {
      MeloopAppearanceMode.dark => true,
      MeloopAppearanceMode.light => false,
      MeloopAppearanceMode.system => _platformBrightness == Brightness.dark,
    };
  }

  bool get isDarkCardStyle => isDarkMode;
  bool get isDarkTheme =>
      isDarkMode || config.colorTheme == MeloopColorTheme.midnightViolet;

  // Tokens semánticos para superficies y tipografía dentro de tarjetas:
  // garantizan contraste alto tanto en modo claro como en modo oscuro en todos
  // los estilos (Papel, Plano, Squircle, Frutiger Aero y Neón nocturno).
  Color get cardTitleColor =>
      isDarkCardStyle ? const Color(0xFFF3F8F9) : const Color(0xFF141919);
  Color get cardBodyColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.90)
      : const Color(0xFF283434);
  Color get cardMutedColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.70)
      : const Color(0xFF6B7777);
  Color get cardSubtleMutedColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.56)
      : const Color(0xFF93A1A1);
  Color get cardDividerColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.14)
      : Colors.black.withValues(alpha: 0.10);
  Color get innerTileColor =>
      isDarkCardStyle ? Colors.white.withValues(alpha: 0.08) : Colors.white;
  Color get innerTileBorderColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.15)
      : const Color(0xFFE4ECEB);
  Color get inputFillColor =>
      isDarkCardStyle ? Colors.white.withValues(alpha: 0.10) : Colors.white;
  Color get inputBorderColor => isDarkCardStyle
      ? Colors.white.withValues(alpha: 0.22)
      : const Color(0xFFD5E1DF);
  Color get placeholderBgColor =>
      isDarkCardStyle ? const Color(0xFF263142) : const Color(0xFFE7ECEB);
  Color get placeholderIconColor =>
      isDarkCardStyle ? const Color(0xFF9AA7BD) : const Color(0xFF7B8E8C);
  Color get placeholderBorderColor =>
      isDarkCardStyle ? const Color(0xFF3D4B63) : const Color(0xFFD0DADA);
  Color get softBadgeBgColor => isDarkCardStyle
      ? colorTheme.primary.withValues(alpha: 0.22)
      : colorTheme.softCardTint;
  Color get softBadgeFgColor =>
      isDarkCardStyle ? colorTheme.headerTop : colorTheme.pillTrack;
  Color get accentLinkColor =>
      isDarkCardStyle ? colorTheme.headerTop : colorTheme.pillTrack;

  Color get primaryColor => config.colorTheme.primary;
  Color get pillTrackColor => config.colorTheme.pillTrack;
  LinearGradient get headerGradient => LinearGradient(
    begin: Alignment.topCenter,
    end: Alignment.bottomCenter,
    colors: isDarkMode
        ? [
            Color.lerp(
              config.colorTheme.headerTop,
              const Color(0xFF0E1824),
              0.30,
            )!,
            Color.lerp(
              config.colorTheme.headerBottom,
              const Color(0xFF09121C),
              0.34,
            )!,
          ]
        : [config.colorTheme.headerTop, config.colorTheme.headerBottom],
  );

  /// Sincroniza el brillo reportado por el sistema operativo (Windows/Android/etc.).
  void setPlatformBrightness(Brightness brightness, {bool notify = true}) {
    if (_platformBrightness == brightness) return;
    _platformBrightness = brightness;
    if (notify) notifyListeners();
  }

  /// Cambia directamente el modo de apariencia (`Sistema`, `Claro` u `Oscuro`).
  void setAppearanceMode(MeloopAppearanceMode mode) {
    if (_ownConfig.appearanceMode == mode) return;
    _ownConfig = _ownConfig.copyWith(appearanceMode: mode);
    unawaited(_persistAppearanceMode(mode));
    notifyListeners();
  }

  /// Restaura la preferencia de modo claro/oscuro/sistema guardada localmente.
  Future<void> restoreAppearancePreference() async {
    try {
      final raw = await _storage.read(key: _appearanceStorageKey);
      if (raw == null || raw.isEmpty) return;
      final restored = MeloopAppearanceMode.fromId(raw);
      if (_ownConfig.appearanceMode != restored) {
        _ownConfig = _ownConfig.copyWith(appearanceMode: restored);
        notifyListeners();
      }
    } catch (_) {
      // Sin canal de plataforma (ej. tests headless); mantiene `system`.
    }
  }

  Future<void> _persistAppearanceMode(MeloopAppearanceMode mode) async {
    try {
      await _storage.write(key: _appearanceStorageKey, value: mode.id);
    } catch (_) {
      // Ignora en tests headless.
    }
  }

  void updateConfig(ProfileCustomizationConfig next) {
    final appearanceChanged = next.appearanceMode != _ownConfig.appearanceMode;
    _ownConfig = next;
    GamificationDemoController.instance.setActivePinColor(
      next.activePinOption.color,
    );
    if (appearanceChanged) {
      unawaited(_persistAppearanceMode(next.appearanceMode));
    }
    notifyListeners();
  }

  /// Aplica temporalmente el tema de otro perfil visitado sin sobrescribir la
  /// personalización propia del usuario.
  void setViewingOverride(
    Object owner,
    ProfileCustomizationConfig overrideConfig,
  ) {
    _overrideOwner = owner;
    _overrideConfig = overrideConfig;
    notifyListeners();
  }

  /// Restaura el tema propio al cerrar un perfil ajeno.
  void clearViewingOverride(Object owner) {
    if (!identical(_overrideOwner, owner)) return;
    _overrideOwner = null;
    _overrideConfig = null;
    if (SchedulerBinding.instance.schedulerPhase ==
        SchedulerPhase.persistentCallbacks) {
      SchedulerBinding.instance.addPostFrameCallback((_) {
        notifyListeners();
      });
    } else {
      notifyListeners();
    }
  }

  void applyServerPayload(Map<String, dynamic> json, {int? userLevel}) {
    final parsed = ProfileCustomizationConfig.fromJson(json);
    updateConfig(
      userLevel != null ? parsed.sanitizedForLevel(userLevel) : parsed,
    );
  }

  void resetToDefault() {
    _overrideOwner = null;
    _overrideConfig = null;
    _platformBrightness = PlatformDispatcher.instance.platformBrightness;
    updateConfig(const ProfileCustomizationConfig());
  }
}
