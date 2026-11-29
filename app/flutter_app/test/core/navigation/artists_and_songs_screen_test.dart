import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_app/core/navigation/artists_and_songs_screen.dart';
import 'package:flutter_app/features/music/presentation/music_search_screen.dart';
import 'package:flutter_app/features/music/presentation/music_track_detail_screen.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets('explicit demo mode keeps examples labeled', (tester) async {
    tester.view.physicalSize = const Size(1600, 960);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(const MaterialApp(home: ArtistsAndSongsScreen()));
    await tester.tap(find.text('Recomendados'));
    await tester.pumpAndSettle();
    expect(find.text('Recomendaciones y tendencias: ejemplos'), findsOneWidget);
    expect(find.text('Actividad de ejemplo'), findsOneWidget);
    expect(find.text('Graduation'), findsWidgets);
  }, skip: !const bool.fromEnvironment('MUSIC_DEMO'));

  testWidgets('searches the real catalog in the artists and songs screen', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1600, 960);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final adapter = _CatalogAdapter();
    final client = ApiClient(dio: Dio()..httpClientAdapter = adapter);
    addTearDown(client.close);
    await tester.pumpWidget(
      MaterialApp(
        home: ArtistsAndSongsScreen(
          initialQuery: 'Radiohead',
          apiClient: client,
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();

    expect(adapter.searches.single.queryParameters['q'], 'Radiohead');
    expect(adapter.searches.single.queryParameters['type'], 'track');
    expect(find.text('Canción de prueba'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(MusicSearchScreen),
        matching: find.text('Graduation'),
      ),
      findsNothing,
    );
    await tester.tap(find.text('Álbumes'));
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(adapter.searches.last.queryParameters['type'], 'album');
    expect(find.text('Álbum de prueba'), findsOneWidget);
    await tester.tap(find.text('Álbum de prueba'));
    await tester.pumpAndSettle();
    expect(find.byType(MusicDetailScreen), findsOneWidget);
    expect(adapter.paths, contains('/v1/music/albums/album-1'));
  });

  testWidgets('shows errors and retries without falling back to examples', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1600, 960);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final adapter = _CatalogAdapter()..unavailable = true;
    final client = ApiClient(dio: Dio()..httpClientAdapter = adapter);
    addTearDown(client.close);
    await tester.pumpWidget(
      MaterialApp(home: ArtistsAndSongsScreen(apiClient: client)),
    );
    await tester.enterText(find.byType(TextField), 'Radiohead');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(find.text('No pudimos conectar'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(MusicSearchScreen),
        matching: find.text('Graduation'),
      ),
      findsNothing,
    );

    adapter.unavailable = false;
    await tester.tap(find.text('Reintentar'));
    await tester.pumpAndSettle();
    expect(find.text('Canción de prueba'), findsOneWidget);
  });

  testWidgets('pending sections are not presented as real data', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(412, 915);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final adapter = _CatalogAdapter();
    final client = ApiClient(dio: Dio()..httpClientAdapter = adapter);
    addTearDown(client.close);
    await tester.pumpWidget(
      MaterialApp(home: ArtistsAndSongsScreen(apiClient: client)),
    );
    await tester.tap(find.text('Recomendados'));
    await tester.pumpAndSettle();
    expect(
      find.text('Las recomendaciones musicales aún no están disponibles.'),
      findsOneWidget,
    );
    await tester.tap(find.text('Tendencia'));
    await tester.pumpAndSettle();
    expect(
      find.text('Las tendencias musicales aún no están disponibles.'),
      findsOneWidget,
    );
    await tester.ensureVisible(find.text('De amigos'));
    await tester.tap(find.text('De amigos'));
    await tester.pumpAndSettle();
    expect(
      find.text('La actividad musical de amigos aún no está disponible.'),
      findsOneWidget,
    );
    expect(adapter.paths, isEmpty);
    expect(find.text('Skrillex'), findsNothing);
  });

  testWidgets(
    'external search selects the live catalog and updates the query',
    (tester) async {
      final key = GlobalKey<ArtistsAndSongsScreenState>();
      final adapter = _CatalogAdapter();
      final client = ApiClient(dio: Dio()..httpClientAdapter = adapter);
      addTearDown(client.close);
      await tester.pumpWidget(
        MaterialApp(
          home: ArtistsAndSongsScreen(key: key, apiClient: client),
        ),
      );
      key.currentState!.applySearchQuery('Radiohead');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pumpAndSettle();
      expect(adapter.searches.single.queryParameters['q'], 'Radiohead');
      expect(find.text('Canción de prueba'), findsOneWidget);
    },
  );
}

class _CatalogAdapter implements HttpClientAdapter {
  final List<RequestOptions> searches = [];
  final List<String> paths = [];
  bool unavailable = false;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    paths.add(options.path);
    if (options.path == '/v1/music/search') {
      searches.add(options);
      if (unavailable) {
        return _response({
          'success': false,
          'error': {'code': 'MUSIC_UNAVAILABLE', 'message': 'No disponible'},
        }, 503);
      }
      final type = options.queryParameters['type'];
      return _response({
        'success': true,
        'data': {
          'results': [
            {
              'spotify_id': type == 'album' ? 'album-1' : 'track-1',
              'name': type == 'album' ? 'Álbum de prueba' : 'Canción de prueba',
            },
          ],
          'offset': 0,
          'total': 1,
        },
      }, 200);
    }
    if (options.path == '/v1/music/albums/album-1') {
      return _response({
        'success': true,
        'data': {'spotify_id': 'album-1', 'name': 'Álbum de prueba'},
      }, 200);
    }
    throw StateError('Unexpected request: ${options.path}');
  }

  ResponseBody _response(Object data, int status) => ResponseBody.fromString(
    jsonEncode(data),
    status,
    headers: {
      Headers.contentTypeHeader: [Headers.jsonContentType],
    },
  );

  @override
  void close({bool force = false}) {}
}
