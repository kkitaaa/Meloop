import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_app/features/gamification/presentation/gamification_demo_controller.dart';
import 'package:flutter_app/features/music/presentation/music_track_detail_screen.dart';
import 'package:flutter_app/features/profile/models/profile_customization.dart';
import 'package:flutter_app/features/profile/presentation/profile_screen.dart';
import 'package:flutter_app/features/profile/widgets/profile_editor_panel.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/services/auth_session.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/widgets/desktop_app_header.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  tearDown(() {
    MeloopThemeController.instance.resetToDefault();
    GamificationDemoController.instance.level = 3;
    GamificationDemoController.instance.xp = 70;
    GamificationDemoController.instance.xpNeeded = 100;
    GamificationDemoController.instance.resetSyncState();
  });

  testWidgets('own profile displays saved artists and opens their detail', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1600, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final requests = <String>[];
    final dio = Dio();
    dio.httpClientAdapter = _ProfilePostsAdapter((options) {
      requests.add(options.path);
      final data = switch (options.path) {
        '/v1/music/preferences' => {
          'preferences': {
            'songs': [],
            'artists': [
              {'id': 'artist-1', 'name': 'Artista guardado'},
            ],
            'genres': [],
          },
        },
        '/v1/music/artists/artist-1' => {
          'spotify_id': 'artist-1',
          'name': 'Artista guardado',
          'genres': ['Rock'],
        },
        '/v1/users/me/profile' => {
          'id_usuario': 'me-1',
          'username': 'MiUsuario',
          'biografia': 'Mi bio',
          'nivel': 3,
          'experiencia': 70,
          'estadisticas': {'amigos': 0, 'publicaciones': 0},
        },
        '/friends' => <Object>[],
        _ => throw StateError('Unexpected request: ${options.path}'),
      };
      return ResponseBody.fromString(
        jsonEncode({'success': true, 'data': data, 'error': null}),
        200,
        headers: {
          Headers.contentTypeHeader: [Headers.jsonContentType],
        },
      );
    });
    final client = ApiClient(dio: dio);
    addTearDown(client.close);
    await tester.pumpWidget(
      MaterialApp(home: ProfileScreen(apiClient: client)),
    );
    await tester.pumpAndSettle();

    expect(find.text('Artista guardado'), findsOneWidget);
    expect(find.text('Travis Scott'), findsNothing);
    await tester.tap(find.text('Artista guardado'));
    await tester.pumpAndSettle();
    expect(find.byType(MusicDetailScreen), findsOneWidget);
    expect(requests, contains('/v1/music/artists/artist-1'));
  });

  testWidgets('own profile shows preference errors and can retry', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1600, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    var fail = true;
    final dio = Dio();
    dio.httpClientAdapter = _ProfilePostsAdapter((options) {
      if (options.path == '/v1/users/me/profile') {
        return ResponseBody.fromString(
          jsonEncode({
            'success': true,
            'data': {
              'id_usuario': 'me-1',
              'username': 'MiUsuario',
              'biografia': '',
              'nivel': 3,
              'experiencia': 70,
            },
          }),
          200,
          headers: {
            Headers.contentTypeHeader: [Headers.jsonContentType],
          },
        );
      }
      if (options.path == '/friends') {
        return ResponseBody.fromString(
          jsonEncode({'success': true, 'data': <Object>[]}),
          200,
          headers: {
            Headers.contentTypeHeader: [Headers.jsonContentType],
          },
        );
      }
      expect(options.path, '/v1/music/preferences');
      return ResponseBody.fromString(
        jsonEncode(
          fail
              ? {
                  'success': false,
                  'error': {'message': 'Preferencias no disponibles'},
                }
              : {
                  'success': true,
                  'data': {
                    'preferences': {'songs': [], 'artists': [], 'genres': []},
                  },
                },
        ),
        fail ? 503 : 200,
        headers: {
          Headers.contentTypeHeader: [Headers.jsonContentType],
        },
      );
    });
    final client = ApiClient(dio: dio);
    addTearDown(client.close);
    await tester.pumpWidget(
      MaterialApp(home: ProfileScreen(apiClient: client)),
    );
    await tester.pumpAndSettle();
    expect(find.text('Preferencias no disponibles'), findsOneWidget);
    fail = false;
    await tester.tap(find.text('Reintentar preferencias'));
    await tester.pumpAndSettle();
    expect(
      find.text('Aún no agregas artistas a tus preferencias.'),
      findsOneWidget,
    );
  });

  testWidgets('shows persisted author posts instead of generated samples', (
    tester,
  ) async {
    final dio = Dio();
    dio.httpClientAdapter = _ProfilePostsAdapter((options) {
      if (options.uri.path == '/v1/users/author-1/profile') {
        return ResponseBody.fromString(
          jsonEncode({
            'success': true,
            'data': {
              'id_usuario': 'author-1',
              'username': 'AutorReal',
              'biografia': 'Bio real',
              'nivel': 2,
              'experiencia': 40,
              'es_amigo': false,
              'perfil_privado': false,
              'estado_amistad': 'none',
              'puede_enviar_solicitud': true,
              'estadisticas': {'amigos': 1, 'publicaciones': 1},
            },
          }),
          200,
          headers: {
            Headers.contentTypeHeader: ['application/json'],
          },
        );
      }
      if (options.uri.path == '/friends/requests/sent' ||
          options.uri.path == '/friends/requests/received') {
        return ResponseBody.fromString(
          jsonEncode({'success': true, 'data': <Object>[]}),
          200,
          headers: {
            Headers.contentTypeHeader: ['application/json'],
          },
        );
      }
      expect(options.method, 'GET');
      expect(options.uri.path, '/api/v1/posts/author/author-1');
      return ResponseBody.fromString(
        jsonEncode([
          {
            'id': 'post-1',
            'author_id': 'author-1',
            'content': 'Publicación guardada en la base de datos',
            'created_at': '2026-11-24T20:00:00Z',
          },
        ]),
        200,
        headers: {
          Headers.contentTypeHeader: ['application/json'],
        },
      );
    });
    final client = ApiClient(dio: dio);
    addTearDown(client.close);

    await tester.pumpWidget(
      MaterialApp(
        home: ProfileScreen(userId: 'author-1', apiClient: client),
      ),
    );
    await tester.pumpAndSettle();

    expect(
      find.text('Publicación guardada en la base de datos'),
      findsOneWidget,
    );
    expect(
      find.text('Las preferencias de otros usuarios aún no están disponibles.'),
      findsOneWidget,
    );
    expect(find.textContaining('Publicación número'), findsNothing);
  });

  testWidgets(
    'desktop profile editor customizes global style, color, layout, and stickers',
    (tester) async {
      tester.view.physicalSize = const Size(1600, 1000);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        const MaterialApp(home: ProfileScreen(insideDesktopShell: true)),
      );
      await tester.pumpAndSettle();

      // Default profile matches Mockup 1
      expect(find.text('Sobre mí:'), findsOneWidget);
      expect(find.text('Artistas que me gustan'), findsOneWidget);
      expect(find.text('Canción favorita'), findsOneWidget);
      expect(find.text('Amigos:'), findsOneWidget);
      expect(find.text('Editar perfil'), findsOneWidget);

      // Open live Profile Editor studio
      await tester.tap(find.text('Editar perfil'));
      await tester.pumpAndSettle();
      expect(find.text('Estudio de perfil'), findsOneWidget);

      // Level 3 already unlocks Plano cuadrado, Rosa Pastel, and Cuadrícula pastel
      await tester.tap(find.text('Plano cuadrado'));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('Rosa Pastel'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Rosa Pastel'));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('Cuadrícula pastel'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Cuadrícula pastel'));
      await tester.pumpAndSettle();

      expect(
        MeloopThemeController.instance.appStyle,
        MeloopAppStyle.flatSquare,
      );
      expect(
        MeloopThemeController.instance.colorTheme,
        MeloopColorTheme.sakuraPink,
      );
      expect(
        MeloopThemeController.instance.backgroundPattern,
        MeloopBackgroundPattern.pastelGrid,
      );

      // Hide friends card in Diseño tab (Mockup 2 behavior)
      await tester.tap(find.text('Diseño'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Mostrar lista de amigos'));
      await tester.pumpAndSettle();
      expect(find.text('Amigos:'), findsNothing);

      // Add a sticker in Stickers tab
      await tester.tap(find.text('Stickers'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Gatito curioso'));
      await tester.pumpAndSettle();
      expect(MeloopThemeController.instance.config.stickers.length, 1);
    },
  );

  test('ProfileCustomizationConfig serializes and enforces level limits', () {
    const config = ProfileCustomizationConfig(
      appStyle: MeloopAppStyle.frutigerAero,
      colorTheme: MeloopColorTheme.sakuraPink,
      backgroundPattern: MeloopBackgroundPattern.aeroBubbles,
      borderStyle: ProfileBorderStyle.goldenFrame,
      pinId: 'pin_sakura',
      mood: 'Inspirado',
      layout: ProfileLayoutConfig(
        preset: ProfileLayoutPreset.showcase,
        showFriends: false,
      ),
      stickers: [
        ProfileStickerPlacement(
          id: 's1',
          stickerId: 'cat_shy',
          x: 0.25,
          y: 0.35,
          scale: 1.15,
          rotation: 0.12,
        ),
        ProfileStickerPlacement(
          id: 's2',
          stickerId: 'cloud_blush',
          x: 0.72,
          y: 0.41,
        ),
      ],
    );

    final decoded = ProfileCustomizationConfig.fromJson(
      jsonDecode(jsonEncode(config.toJson())) as Map<String, dynamic>,
    );
    expect(decoded.schemaVersion, 1);
    expect(decoded.appStyle, MeloopAppStyle.frutigerAero);
    expect(decoded.colorTheme, MeloopColorTheme.sakuraPink);
    expect(decoded.layout.showFriends, isFalse);
    expect(decoded.stickers.length, 2);

    // Sanitizing for Level 3 strips level 10/6 unlocks & caps stickers to 1
    final sanitized = decoded.sanitizedForLevel(3);
    expect(sanitized.appStyle, MeloopAppStyle.paper);
    expect(sanitized.colorTheme, MeloopColorTheme.sakuraPink);
    expect(sanitized.backgroundPattern, MeloopBackgroundPattern.tealRadial);
    expect(sanitized.stickers.length, 1);
  });

  testWidgets(
    'viewing another user profile temporarily uses default theme and restores own theme on close',
    (tester) async {
      tester.view.physicalSize = const Size(1600, 1000);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final themeCtrl = MeloopThemeController.instance;
      themeCtrl.updateConfig(
        const ProfileCustomizationConfig(
          appStyle: MeloopAppStyle.neonNight,
          colorTheme: MeloopColorTheme.sakuraPink,
        ),
      );
      expect(themeCtrl.colorTheme, MeloopColorTheme.sakuraPink);
      expect(themeCtrl.appStyle, MeloopAppStyle.neonNight);

      await tester.pumpWidget(
        const MaterialApp(
          home: ProfileScreen(username: 'Vicente', insideDesktopShell: true),
        ),
      );
      await tester.pumpAndSettle();

      // Otro perfil muestra el tema por defecto de Meloop sin pisar el propio
      expect(themeCtrl.isViewingOtherProfile, isTrue);
      expect(themeCtrl.colorTheme, MeloopColorTheme.meloopTeal);
      expect(themeCtrl.appStyle, MeloopAppStyle.paper);
      expect(themeCtrl.ownConfig.colorTheme, MeloopColorTheme.sakuraPink);

      // Al salir del perfil ajeno se restaura el tema personalizado del usuario
      await tester.pumpWidget(const MaterialApp(home: SizedBox.shrink()));
      await tester.pumpAndSettle();
      expect(themeCtrl.isViewingOtherProfile, isFalse);
      expect(themeCtrl.colorTheme, MeloopColorTheme.sakuraPink);
      expect(themeCtrl.appStyle, MeloopAppStyle.neonNight);
    },
  );

  testWidgets(
    'falls back gracefully when /v1/users/:id/profile returns 502 social stats error',
    (tester) async {
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final dio = Dio();
      dio.httpClientAdapter = _ProfilePostsAdapter((options) {
        if (options.uri.path == '/v1/users/friend-7/profile') {
          return ResponseBody.fromString(
            jsonEncode({
              'success': false,
              'data': null,
              'error': {
                'code': 'INTERNAL_ERROR',
                'message': 'No fue posible consultar las estadísticas sociales',
              },
            }),
            502,
            headers: {
              Headers.contentTypeHeader: [Headers.jsonContentType],
            },
          );
        }
        if (options.uri.path == '/friends/friend-7/profile') {
          return ResponseBody.fromString(
            jsonEncode({
              'success': true,
              'data': {
                'id_usuario': 'friend-7',
                'username': 'Amanda',
                'id_nivel': 4,
                'experiencia': 640,
                'id_amistad': 'am-7',
              },
              'error': null,
            }),
            200,
            headers: {
              Headers.contentTypeHeader: [Headers.jsonContentType],
            },
          );
        }
        if (options.uri.path == '/api/v1/posts/author/friend-7') {
          return ResponseBody.fromString(
            jsonEncode([
              {
                'id': 'post-amanda-1',
                'author_id': 'friend-7',
                'content': 'Escuchando vinilos en vivo',
                'created_at': '2026-11-29T20:00:00Z',
              },
            ]),
            200,
            headers: {
              Headers.contentTypeHeader: [Headers.jsonContentType],
            },
          );
        }
        return ResponseBody.fromString(
          jsonEncode({'success': true, 'data': <Object>[]}),
          200,
          headers: {
            Headers.contentTypeHeader: [Headers.jsonContentType],
          },
        );
      });
      final client = ApiClient(dio: dio);
      addTearDown(client.close);

      await tester.pumpWidget(
        MaterialApp(
          home: ProfileScreen(
            userId: 'friend-7',
            username: 'Amanda',
            apiClient: client,
          ),
        ),
      );
      await tester.pumpAndSettle();

      // No dead error card: renders real fallback friend profile, level/XP, and posts
      expect(find.text('No se pudo cargar el perfil'), findsNothing);
      expect(find.text('Amanda'), findsWidgets);
      expect(find.text('Escuchando vinilos en vivo'), findsOneWidget);
      expect(find.text('640 / 1000 EXP'), findsOneWidget);
    },
  );

  test(
    'GamificationDemoController syncs real progress and persists gained XP',
    () async {
      final session = AuthSession(persistent: false);
      await session.establish(
        sessionToken: 'xp-token',
        expiresInSeconds: 3600,
        sessionUser: const AuthUser(
          id: 'user-xp-1',
          username: 'Jose',
          email: 'jose@example.test',
        ),
      );
      addTearDown(session.clear);

      final dio = Dio();
      dio.httpClientAdapter = _ProfilePostsAdapter((options) {
        if (options.method == 'GET' &&
            options.uri.path == '/api/v1/gamification/me/progress') {
          return ResponseBody.fromString(
            jsonEncode({
              'nivel_actual': 2,
              'experiencia_actual': 190,
              'experiencia_proximo': 250,
              'porcentaje_avance': 76.0,
              'recompensas_obtenidas': [],
              'proximas_recompensas': [],
            }),
            200,
            headers: {
              Headers.contentTypeHeader: [Headers.jsonContentType],
            },
          );
        }
        if (options.method == 'POST' &&
            options.uri.path == '/api/v1/gamification/xp') {
          expect(options.data, {'user_id': 'user-xp-1', 'xp': 10});
          return ResponseBody.fromString(
            jsonEncode({
              'progress': {
                'user_id': 'user-xp-1',
                'previous_xp': 190,
                'current_xp': 200,
                'previous_level': 2,
                'current_level': 2,
                'leveled_up': false,
              },
              'unlocked_rewards': [],
            }),
            200,
            headers: {
              Headers.contentTypeHeader: [Headers.jsonContentType],
            },
          );
        }
        fail('Unexpected request: ${options.method} ${options.uri.path}');
      });
      final client = ApiClient(dio: dio, session: session);
      addTearDown(client.close);

      final ctrl = GamificationDemoController.instance;
      final synced = await ctrl.syncFromBackend(client);
      expect(synced, isTrue);
      expect(ctrl.level, 2);
      expect(ctrl.xp, 190);
      expect(ctrl.experienceNeeded, 250);

      await ctrl.grantLikeXpWithBackend(apiClient: client);
      expect(ctrl.level, 2);
      expect(ctrl.xp, 200);
      expect(ctrl.experienceNeeded, 250);
    },
  );

  test('authenticated user starts at real Level 1 (0 XP) instead of demo Level 3 when progress endpoints fail', () async {
    final session = AuthSession(persistent: false);
    await session.establish(
      sessionToken: 'fresh-token',
      expiresInSeconds: 3600,
      sessionUser: const AuthUser(
        id: 'fresh-user-1',
        username: 'NuevoUsuario',
        email: 'nuevo@example.test',
      ),
    );
    addTearDown(session.clear);

    final dio = Dio();
    dio.httpClientAdapter = _ProfilePostsAdapter((options) {
      return ResponseBody.fromString(
        jsonEncode({'error': 'unavailable'}),
        502,
        headers: {
          Headers.contentTypeHeader: [Headers.jsonContentType],
        },
      );
    });
    final client = ApiClient(dio: dio, session: session);
    addTearDown(client.close);

    final ctrl = GamificationDemoController.instance;
    expect(ctrl.level, 3);
    expect(ctrl.xp, 70);

    final synced = await ctrl.syncFromBackend(client);
    expect(synced, isFalse);
    expect(ctrl.level, 1);
    expect(ctrl.xp, 0);
    expect(ctrl.experienceNeeded, 100);
  });

  test('universal appearance mode supports dark, light, and system across all styles from Level 1', () {
    final themeCtrl = MeloopThemeController.instance;
    expect(themeCtrl.appStyle, MeloopAppStyle.paper);
    expect(themeCtrl.appearanceMode, MeloopAppearanceMode.system);
    expect(themeCtrl.isDarkMode, isFalse);

    // System mode follows platform dark brightness
    themeCtrl.setPlatformBrightness(Brightness.dark);
    expect(themeCtrl.isDarkMode, isTrue);

    // Explicit light overrides dark system
    themeCtrl.setAppearanceMode(MeloopAppearanceMode.light);
    expect(themeCtrl.isDarkMode, isFalse);

    // Explicit dark overrides light system even on Level 1 paper style
    themeCtrl.setPlatformBrightness(Brightness.light);
    themeCtrl.setAppearanceMode(MeloopAppearanceMode.dark);
    expect(themeCtrl.isDarkMode, isTrue);

    // Serialization preserves appearance_mode cleanly
    final decoded = ProfileCustomizationConfig.fromJson(
      themeCtrl.ownConfig.toJson(),
    );
    expect(decoded.appearanceMode, MeloopAppearanceMode.dark);
    expect(
      decoded.sanitizedForLevel(1).appearanceMode,
      MeloopAppearanceMode.dark,
    );
  });

  testWidgets(
    'profile studio respects app style, locks profile buttons while editing, shows sticker hint only on Stickers tab, and switches dark mode at Level 1',
    (tester) async {
      tester.view.physicalSize = const Size(1600, 1000);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      GamificationDemoController.instance.level = 1;
      GamificationDemoController.instance.xp = 0;

      await tester.pumpWidget(
        const MaterialApp(home: ProfileScreen(insideDesktopShell: true)),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.text('Editar perfil'));
      await tester.pumpAndSettle();

      // Studio uses StackedPaperCard so it follows paper/user style
      expect(
        find.descendant(
          of: find.byType(ProfileEditorPanel),
          matching: find.byType(StackedPaperCard),
        ),
        findsOneWidget,
      );

      // Edit banner shows calm label without sticker hint on Estilo tab
      expect(find.text('Editando tu perfil'), findsOneWidget);
      expect(
        find.text('Arrastra tus stickers sobre cualquier parte del perfil'),
        findsNothing,
      );

      // Interactive profile canvas is wrapped with IgnorePointer(ignoring: true)
      final editButtonIgnorePointers = tester.widgetList<IgnorePointer>(
        find.ancestor(
          of: find.text('Editar perfil'),
          matching: find.byType(IgnorePointer),
        ),
      );
      expect(editButtonIgnorePointers.any((widget) => widget.ignoring), isTrue);

      // Dark mode works right from Level 1 inside Profile Studio
      await tester.tap(find.text('Oscuro'));
      await tester.pumpAndSettle();
      expect(
        MeloopThemeController.instance.appearanceMode,
        MeloopAppearanceMode.dark,
      );
      expect(MeloopThemeController.instance.isDarkMode, isTrue);

      // Sticker hint appears ONLY when user opens the Stickers tab
      await tester.tap(
        find.descendant(
          of: find.byType(ProfileEditorPanel),
          matching: find.text('Stickers'),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.text('Arrastra tus stickers sobre cualquier parte del perfil'),
        findsOneWidget,
      );
      expect(find.text('Editando tu perfil'), findsNothing);
    },
  );

  testWidgets('desktop navbar profile dropdown switches appearance mode live', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: DesktopAppHeader(
            activeSection: DesktopNavigationSection.home,
            onHomeTap: () {},
            onFriendsTap: () {},
            onArtistsTap: () {},
            onProfileTap: () {},
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('Perfil y opciones'));
    await tester.pumpAndSettle();

    expect(find.text('Apariencia'), findsOneWidget);
    expect(
      find.byKey(const ValueKey('profile_menu_appearance_dark')),
      findsOneWidget,
    );

    await tester.tap(
      find.byKey(const ValueKey('profile_menu_appearance_dark')),
    );
    await tester.pumpAndSettle();

    expect(
      MeloopThemeController.instance.appearanceMode,
      MeloopAppearanceMode.dark,
    );
    expect(MeloopThemeController.instance.isDarkMode, isTrue);
  });
}

class _ProfilePostsAdapter implements HttpClientAdapter {
  _ProfilePostsAdapter(this.respond);

  final ResponseBody Function(RequestOptions options) respond;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    return respond(options);
  }

  @override
  void close({bool force = false}) {}
}
