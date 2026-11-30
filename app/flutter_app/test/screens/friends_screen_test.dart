import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_app/features/profile/presentation/profile_screen.dart';
import 'package:flutter_app/screens/friends_screen.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/services/auth_session.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

http.Client _emptyMutualFriendsHttpClient() => MockClient(
  (_) async => http.Response(
    jsonEncode({
      'success': true,
      'data': {
        'items': <Object>[],
        'totalCount': 0,
        'hidden': false,
        'hasMore': false,
      },
      'error': null,
    }),
    200,
    headers: {'content-type': 'application/json; charset=utf-8'},
  ),
);

void main() {
  testWidgets(
    'desktop layout manages real friends, received/sent requests, and user search without X-User-ID',
    (tester) async {
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final backend = _FakeSocialBackend();
      final sessionA = AuthSession(persistent: false);
      await sessionA.establish(
        sessionToken: 'token-alice',
        expiresInSeconds: 3600,
        sessionUser: const AuthUser(
          id: 'user-a',
          username: 'Alicia',
          email: 'alicia@example.test',
        ),
      );
      addTearDown(sessionA.clear);

      // Seed: Alicia is already friends with Vicente, has 1 received request from Bruno,
      // and can discover Camila via search.
      backend.seedFriendship('am-1', 'user-a', 'user-v', 'ACEPTADA');
      backend.seedFriendship('req-in-1', 'user-b', 'user-a', 'PENDIENTE');

      final clientA = ApiClient(
        dio: Dio()..httpClientAdapter = backend.adapterFor('token-alice'),
        session: sessionA,
      );
      addTearDown(clientA.close);

      await tester.pumpWidget(
        MaterialApp(home: FriendsScreen(apiClient: clientA)),
      );
      await tester.pumpAndSettle();

      // Security check: client NEVER sends X-User-ID header
      expect(backend.sawClientXUserIdHeader, isFalse);

      // Left sheet shows real friend Vicente; right sheet prompts for >= 2 chars
      expect(find.text('Red de amigos'), findsOneWidget);
      expect(find.text('Buscar personas'), findsOneWidget);
      expect(find.text('Vicente'), findsWidgets);
      expect(find.text('Busca personas por nombre'), findsOneWidget);

      // Type "ca" in the people search bar -> discovers Camila via /v1/users/search
      await tester.enterText(
        find.widgetWithText(TextField, 'Buscar usuarios por nombre...'),
        'ca',
      );
      await tester.pump(const Duration(milliseconds: 350));
      await tester.pumpAndSettle();
      expect(find.text('Camila'), findsOneWidget);

      // Cancel delete dialog keeps friend
      await tester.tap(find.byTooltip('Eliminar amigo').first);
      await tester.pumpAndSettle();
      expect(find.text('Eliminar amigo'), findsOneWidget);
      await tester.tap(find.text('Cancelar'));
      await tester.pumpAndSettle();
      expect(backend.areFriends('user-a', 'user-v'), isTrue);

      // Confirm delete removes friend from backend and UI
      await tester.tap(find.byTooltip('Eliminar amigo').first);
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(ElevatedButton, 'Eliminar'));
      await tester.pumpAndSettle();
      expect(backend.areFriends('user-a', 'user-v'), isFalse);

      // Switch to Solicitudes, verify Bruno's username was hydrated via /v1/users/:id/profile, and accept
      await tester.tap(find.text('Solicitudes (1)'));
      await tester.pumpAndSettle();
      expect(find.text('Bruno'), findsWidgets);
      await tester.tap(find.widgetWithText(ElevatedButton, 'Aceptar').first);
      await tester.pumpAndSettle();
      expect(backend.areFriends('user-a', 'user-b'), isTrue);

      // Send a friend request to Camila from right panel -> becomes "Cancelar"
      final camilaAdd = find.widgetWithText(ElevatedButton, 'Agregar').first;
      await tester.tap(camilaAdd);
      await tester.pumpAndSettle();
      expect(backend.hasPendingRequest('user-a', 'user-c'), isTrue);

      // Cancel the sent request from Solicitudes tab
      expect(find.text('Solicitudes (1)'), findsOneWidget);
      expect(find.text('Cancelar solicitud'), findsOneWidget);
      await tester.tap(find.text('Cancelar solicitud'));
      await tester.pumpAndSettle();
      expect(backend.hasPendingRequest('user-a', 'user-c'), isFalse);

      await tester.pump(const Duration(seconds: 3));
      await tester.pumpAndSettle();
    },
  );

  testWidgets(
    'mobile layout shows error with retry and 3 tabs (Amigos, Solicitudes, Buscar)',
    (tester) async {
      tester.view.physicalSize = const Size(412, 915);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final backend = _FakeSocialBackend()..failSocialOnce = true;
      final sessionA = AuthSession(persistent: false);
      await sessionA.establish(
        sessionToken: 'token-alice',
        expiresInSeconds: 3600,
        sessionUser: const AuthUser(
          id: 'user-a',
          username: 'Alicia',
          email: 'alicia@example.test',
        ),
      );
      addTearDown(sessionA.clear);

      final clientA = ApiClient(
        dio: Dio()..httpClientAdapter = backend.adapterFor('token-alice'),
        session: sessionA,
      );
      addTearDown(clientA.close);

      await tester.pumpWidget(
        MaterialApp(home: FriendsScreen(apiClient: clientA)),
      );
      await tester.pumpAndSettle();

      // Error state appears with retry button
      expect(
        find.text('Servicio social temporalmente no disponible'),
        findsOneWidget,
      );
      await tester.tap(find.text('Reintentar'));
      await tester.pumpAndSettle();

      // Empty state after retry succeeds with 0 friends
      expect(find.text('Aún no tienes amigos'), findsOneWidget);
      expect(find.text('Amigos'), findsOneWidget);
      expect(find.text('Solicitudes'), findsOneWidget);
      expect(find.text('Buscar'), findsOneWidget);

      await tester.tap(find.text('Buscar'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.widgetWithText(TextField, 'Buscar usuarios por nombre...'),
        'br',
      );
      await tester.pump(const Duration(milliseconds: 350));
      await tester.pumpAndSettle();
      expect(find.text('Bruno'), findsOneWidget);
    },
  );

  testWidgets(
    'two-account end-to-end flow: search, view profile, send, duplicate 409, accept, reload persistence, and block',
    (tester) async {
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final backend = _FakeSocialBackend();

      final sessionA = AuthSession(persistent: false);
      await sessionA.establish(
        sessionToken: 'token-alice',
        expiresInSeconds: 3600,
        sessionUser: const AuthUser(
          id: 'user-a',
          username: 'Alicia',
          email: 'alicia@example.test',
        ),
      );
      addTearDown(sessionA.clear);

      final sessionB = AuthSession(persistent: false);
      await sessionB.establish(
        sessionToken: 'token-bruno',
        expiresInSeconds: 3600,
        sessionUser: const AuthUser(
          id: 'user-b',
          username: 'Bruno',
          email: 'bruno@example.test',
        ),
      );
      addTearDown(sessionB.clear);

      final clientA = ApiClient(
        dio: Dio()..httpClientAdapter = backend.adapterFor('token-alice'),
        httpClient: _emptyMutualFriendsHttpClient(),
        session: sessionA,
      );
      final clientB = ApiClient(
        dio: Dio()..httpClientAdapter = backend.adapterFor('token-bruno'),
        httpClient: _emptyMutualFriendsHttpClient(),
        session: sessionB,
      );
      addTearDown(clientA.close);
      addTearDown(clientB.close);

      // 1. Account A opens Account B's profile and sends a friend request
      await tester.pumpWidget(
        MaterialApp(
          home: ProfileScreen(
            userId: 'user-b',
            username: 'Bruno',
            apiClient: clientA,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Bruno'), findsWidgets);
      expect(find.text('Añadir amigo'), findsOneWidget);
      await tester.tap(find.text('Añadir amigo'));
      await tester.pumpAndSettle();
      expect(find.text('Cancelar solicitud'), findsOneWidget);

      // Duplicate request against API returns 409 Conflict
      await tester.runAsync(() async {
        await expectLater(
          () => clientA.sendFriendRequest('user-b'),
          throwsA(
            isA<ApiException>().having((e) => e.statusCode, 'statusCode', 409),
          ),
        );
      });

      // 2. Account B opens FriendsScreen, sees Alicia's received request, and accepts it
      await tester.pumpWidget(
        MaterialApp(home: FriendsScreen(apiClient: clientB)),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Solicitudes (1)'));
      await tester.pumpAndSettle();
      expect(find.text('Alicia'), findsWidgets);
      await tester.tap(find.widgetWithText(ElevatedButton, 'Aceptar').first);
      await tester.pumpAndSettle();

      // 3. Persistence across reload/restart: mount brand new FriendsScreen for Account A
      await tester.pumpWidget(
        MaterialApp(
          home: FriendsScreen(key: UniqueKey(), apiClient: clientA),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Bruno'), findsWidgets);
      expect(find.textContaining('1 amigo'), findsWidgets);

      // 4. Account A blocks Account B -> profile becomes unavailable & excluded from search
      await tester.runAsync(() async {
        await clientA.blockUser('user-b');
        final searchAfterBlock = await clientA.searchUsers('Bruno');
        expect(searchAfterBlock.data?.items, isEmpty);
      });

      await tester.pumpWidget(
        MaterialApp(
          home: ProfileScreen(
            key: UniqueKey(),
            userId: 'user-b',
            username: 'Bruno',
            apiClient: clientA,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Esta cuenta no está disponible'), findsOneWidget);
      expect(backend.sawClientXUserIdHeader, isFalse);

      await tester.pump(const Duration(seconds: 3));
      await tester.pumpAndSettle();
    },
  );
}

class _FakeFriendship {
  _FakeFriendship({
    required this.id,
    required this.senderId,
    required this.receiverId,
    required this.status,
  });

  final String id;
  final String senderId;
  final String receiverId;
  String status;
}

class _FakeSocialBackend {
  final Map<String, String> _tokens = {
    'token-alice': 'user-a',
    'token-bruno': 'user-b',
  };

  final Map<String, ({String username, String bio, int level, bool isPrivate})>
  _users = {
    'user-a': (
      username: 'Alicia',
      bio: 'Amo el synthpop',
      level: 4,
      isPrivate: false,
    ),
    'user-b': (
      username: 'Bruno',
      bio: 'Coleccionista de vinilos',
      level: 3,
      isPrivate: false,
    ),
    'user-c': (
      username: 'Camila',
      bio: 'Perfil privado de Camila',
      level: 5,
      isPrivate: true,
    ),
    'user-v': (
      username: 'Vicente',
      bio: 'Productor indie',
      level: 6,
      isPrivate: false,
    ),
  };

  final List<_FakeFriendship> _friendships = [];
  final Set<String> _blocks = {}; // "blocker:blocked"
  int _nextId = 100;
  bool failSocialOnce = false;
  bool sawClientXUserIdHeader = false;

  void seedFriendship(
    String id,
    String sender,
    String receiver,
    String status,
  ) {
    _friendships.add(
      _FakeFriendship(
        id: id,
        senderId: sender,
        receiverId: receiver,
        status: status,
      ),
    );
  }

  bool isBlocked(String u1, String u2) =>
      _blocks.contains('$u1:$u2') || _blocks.contains('$u2:$u1');

  bool areFriends(String u1, String u2) => _friendships.any(
    (f) =>
        f.status == 'ACEPTADA' &&
        ((f.senderId == u1 && f.receiverId == u2) ||
            (f.senderId == u2 && f.receiverId == u1)),
  );

  bool hasPendingRequest(String sender, String receiver) => _friendships.any(
    (f) =>
        f.status == 'PENDIENTE' &&
        f.senderId == sender &&
        f.receiverId == receiver,
  );

  HttpClientAdapter adapterFor(String expectedToken) =>
      _SocialBackendAdapter(this, expectedToken);

  ResponseBody handle(RequestOptions options) {
    if (options.headers.keys.any((k) => k.toLowerCase() == 'x-user-id')) {
      sawClientXUserIdHeader = true;
    }
    final auth = options.headers['Authorization']?.toString() ?? '';
    final token = auth.startsWith('Bearer ') ? auth.substring(7) : '';
    final viewerId = _tokens[token];
    if (viewerId == null) {
      return _json(401, {
        'success': false,
        'error': {'code': 'UNAUTHORIZED', 'message': 'Sesión inválida'},
      });
    }

    final path = options.path;
    final method = options.method.toUpperCase();

    if (failSocialOnce && path.startsWith('/friends')) {
      failSocialOnce = false;
      return _json(503, {
        'success': false,
        'error': {
          'code': 'SERVICE_UNAVAILABLE',
          'message': 'Servicio social temporalmente no disponible',
        },
      });
    }

    if (method == 'GET' && path == '/v1/users/search') {
      final q = (options.queryParameters['q'] ?? '')
          .toString()
          .trim()
          .toLowerCase();
      if (q.length < 2) {
        return _json(400, {
          'success': false,
          'error': {
            'code': 'VALIDATION_ERROR',
            'message': 'La búsqueda debe tener al menos 2 caracteres',
          },
        });
      }
      final users = <Map<String, dynamic>>[];
      for (final entry in _users.entries) {
        if (entry.key == viewerId) continue;
        if (isBlocked(viewerId, entry.key)) continue;
        if (!entry.value.username.toLowerCase().contains(q)) {
          continue;
        }
        users.add({
          'id_usuario': entry.key,
          'username': entry.value.username,
          'foto_perfil': '',
          'biografia': entry.value.bio,
        });
      }
      return _json(200, {
        'success': true,
        'data': {
          'query': q,
          'users': users,
          'limit': 20,
          'offset': 0,
          'has_more': false,
          'next_offset': null,
        },
      });
    }

    if (method == 'GET' && path == '/v1/users/me/profile') {
      final me = _users[viewerId]!;
      return _json(200, {
        'success': true,
        'data': {
          'id_usuario': viewerId,
          'username': me.username,
          'biografia': me.bio,
          'nivel': me.level,
          'experiencia': 120,
          'estadisticas': {
            'amigos': _friendsOf(viewerId).length,
            'publicaciones': 0,
          },
        },
      });
    }

    if (method == 'GET' &&
        path.startsWith('/v1/users/') &&
        path.endsWith('/profile')) {
      final targetId = path.split('/')[3];
      if (isBlocked(viewerId, targetId) || !_users.containsKey(targetId)) {
        return _json(404, {
          'success': false,
          'error': {'code': 'NOT_FOUND', 'message': 'Perfil no disponible'},
        });
      }
      final target = _users[targetId]!;
      final rel = _relation(viewerId, targetId);
      final isFriend = rel.status == 'friends';
      final isPrivate = target.isPrivate && !isFriend;
      // Mirrors deployed origin/main response (omits estado_amistad & id_amistad)
      return _json(200, {
        'success': true,
        'data': {
          'id_usuario': targetId,
          'username': target.username,
          'biografia': isPrivate ? '' : target.bio,
          'nivel': target.level,
          'experiencia': 80,
          'es_amigo': isFriend,
          'perfil_privado': isPrivate,
          if (!isPrivate)
            'estadisticas': {
              'amigos': _friendsOf(targetId).length,
              'publicaciones': 0,
            },
        },
      });
    }

    if (method == 'GET' && path == '/friends') {
      return _json(200, {
        'success': true,
        'data': _friendsOf(viewerId),
        'error': null,
        'next_cursor': '',
      });
    }

    if (method == 'GET' && path == '/friends/requests/received') {
      // Mirrors deployed origin/main response (no username field -> Flutter hydrates it)
      final list = _friendships
          .where((f) => f.status == 'PENDIENTE' && f.receiverId == viewerId)
          .map(
            (f) => {
              'id_amistad': f.id,
              'id_usuario_1': f.senderId,
              'id_usuario_2': f.receiverId,
              'estado': f.status,
            },
          )
          .toList();
      return _json(200, {'success': true, 'data': list});
    }

    if (method == 'GET' && path == '/friends/requests/sent') {
      // Mirrors deployed origin/main response (no username field -> Flutter hydrates it)
      final list = _friendships
          .where((f) => f.status == 'PENDIENTE' && f.senderId == viewerId)
          .map(
            (f) => {
              'id_amistad': f.id,
              'id_usuario_1': f.senderId,
              'id_usuario_2': f.receiverId,
              'estado': f.status,
            },
          )
          .toList();
      return _json(200, {'success': true, 'data': list});
    }

    if (method == 'POST' && path == '/friends/requests') {
      final body = options.data as Map<String, dynamic>;
      final targetId = body['id_usuario'] as String;
      if (isBlocked(viewerId, targetId)) {
        return _json(403, {
          'success': false,
          'error': {'code': 'FORBIDDEN', 'message': 'Usuario bloqueado'},
        });
      }
      final existing = _relation(viewerId, targetId);
      if (existing.status != 'none') {
        return _json(409, {
          'success': false,
          'error': {
            'code': 'CONFLICT',
            'message': 'Ya existe una solicitud o amistad entre estos usuarios',
          },
        });
      }
      final created = _FakeFriendship(
        id: 'req-${_nextId++}',
        senderId: viewerId,
        receiverId: targetId,
        status: 'PENDIENTE',
      );
      _friendships.add(created);
      return _json(201, {
        'success': true,
        'data': {
          'id_amistad': created.id,
          'id_usuario_1': created.senderId,
          'id_usuario_2': created.receiverId,
          'estado': created.status,
        },
      });
    }

    if (method == 'POST' &&
        path.startsWith('/friends/requests/') &&
        (path.endsWith('/accept') ||
            path.endsWith('/reject') ||
            path.endsWith('/cancel'))) {
      final segments = path.split('/');
      final reqId = segments[3];
      final action = segments[4];
      final match = _friendships.where((f) => f.id == reqId).firstOrNull;
      if (match == null) {
        return _json(404, {
          'success': false,
          'error': {'code': 'NOT_FOUND', 'message': 'Solicitud no encontrada'},
        });
      }
      match.status = switch (action) {
        'accept' => 'ACEPTADA',
        'reject' => 'RECHAZADA',
        _ => 'CANCELADA',
      };
      return _json(200, {
        'success': true,
        'data': {
          'id_amistad': match.id,
          'id_usuario_1': match.senderId,
          'id_usuario_2': match.receiverId,
          'estado': match.status,
        },
      });
    }

    if (method == 'DELETE' && path.startsWith('/friends/')) {
      final target = path.split('/').last;
      final match = _friendships
          .where(
            (f) =>
                f.status == 'ACEPTADA' &&
                (f.id == target ||
                    (f.senderId == viewerId && f.receiverId == target) ||
                    (f.receiverId == viewerId && f.senderId == target)),
          )
          .firstOrNull;
      if (match == null) {
        return _json(404, {
          'success': false,
          'error': {'code': 'NOT_FOUND', 'message': 'Amistad no encontrada'},
        });
      }
      match.status = 'ELIMINADA';
      return _json(200, {
        'success': true,
        'data': {'mensaje': 'Amistad eliminada correctamente'},
      });
    }

    if (method == 'POST' && path == '/friends/blocks') {
      final body = options.data as Map<String, dynamic>;
      final blockedId = body['id_usuario'] as String;
      _blocks.add('$viewerId:$blockedId');
      for (final f in _friendships) {
        if (((f.senderId == viewerId && f.receiverId == blockedId) ||
                (f.senderId == blockedId && f.receiverId == viewerId)) &&
            (f.status == 'PENDIENTE' || f.status == 'ACEPTADA')) {
          f.status = 'ELIMINADA';
        }
      }
      return _json(200, {
        'success': true,
        'data': {'mensaje': 'Usuario bloqueado correctamente'},
      });
    }

    if (method == 'GET' && path.startsWith('/api/v1/posts/author/')) {
      return _json(200, <Object>[]);
    }

    return _json(200, {
      'success': true,
      'data': {'items': []},
    });
  }

  List<Map<String, dynamic>> _friendsOf(String userId) {
    return _friendships
        .where(
          (f) =>
              f.status == 'ACEPTADA' &&
              (f.senderId == userId || f.receiverId == userId) &&
              !isBlocked(f.senderId, f.receiverId),
        )
        .map((f) {
          final otherId = f.senderId == userId ? f.receiverId : f.senderId;
          return {
            'id_amistad': f.id,
            'id_usuario': otherId,
            'username': _users[otherId]?.username ?? otherId,
            'estado': f.status,
          };
        })
        .toList();
  }

  ({String status, String? id}) _relation(String viewerId, String targetId) {
    for (final f in _friendships) {
      final matches =
          (f.senderId == viewerId && f.receiverId == targetId) ||
          (f.senderId == targetId && f.receiverId == viewerId);
      if (!matches) continue;
      if (f.status == 'ACEPTADA') return (status: 'friends', id: f.id);
      if (f.status == 'PENDIENTE') {
        return f.senderId == viewerId
            ? (status: 'pending_sent', id: f.id)
            : (status: 'pending_received', id: f.id);
      }
    }
    return (status: 'none', id: null);
  }

  ResponseBody _json(int status, Object payload) {
    return ResponseBody.fromString(
      jsonEncode(payload),
      status,
      headers: {
        Headers.contentTypeHeader: [Headers.jsonContentType],
      },
    );
  }
}

class _SocialBackendAdapter implements HttpClientAdapter {
  _SocialBackendAdapter(this.backend, this.expectedToken);

  final _FakeSocialBackend backend;
  final String expectedToken;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    return backend.handle(options);
  }

  @override
  void close({bool force = false}) {}
}
