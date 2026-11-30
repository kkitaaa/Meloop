import 'dart:async';
import 'dart:math' as math;

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../core/navigation/artists_and_songs_screen.dart';
import '../core/navigation/desktop_navigation_shell.dart';
import '../core/navigation/responsive_navigation_shell.dart';
import '../features/gamification/presentation/gamification_demo_controller.dart';
import '../features/profile/presentation/profile_screen.dart';
import '../features/search/presentation/global_search_route.dart';
import '../models/global_search.dart';
import '../models/social_profile.dart';
import '../services/api_client.dart';
import '../theme/meloop_theme_controller.dart';
import '../theme/meloop_typography.dart';
import '../widgets/desktop_app_header.dart';
import '../widgets/meloop_pill_tabs.dart';
import '../widgets/meloop_toast_pill.dart';
import '../widgets/mobile_app_header.dart';
import '../widgets/paper/stacked_paper_card.dart';

enum _FriendsTab { friends, requests, discover }

class FriendsScreen extends StatefulWidget {
  const FriendsScreen({super.key, this.initialQuery, this.apiClient});

  final String? initialQuery;
  final ApiClient? apiClient;

  @override
  State<FriendsScreen> createState() => FriendsScreenState();
}

class FriendsScreenState extends State<FriendsScreen> {
  Color get _tealAccent => MeloopThemeController.instance.primaryColor;
  Color get _pillTrackColor => MeloopThemeController.instance.pillTrackColor;

  late final ApiClient _apiClient;
  late final bool _ownsApiClient;

  final TextEditingController _friendsFilterController =
      TextEditingController();
  final TextEditingController _peopleSearchController = TextEditingController();

  _FriendsTab _activeTab = _FriendsTab.friends;
  String _friendsFilterQuery = '';
  String _peopleSearchQuery = '';

  List<SocialFriend> _friends = const [];
  List<SocialFriendRequest> _receivedRequests = const [];
  List<SocialFriendRequest> _sentRequests = const [];
  List<SearchUser> _discoveredUsers = const [];

  bool _isLoadingSocial = true;
  String? _socialError;

  bool _isSearchingPeople = false;
  String? _peopleError;
  CancelToken? _peopleSearchToken;
  Timer? _searchDebounce;

  final Set<String> _busyActions = <String>{};
  final Map<String, ({String username, String? avatarUrl})> _profileCache = {};

  int get _pendingRequestsCount =>
      _receivedRequests.length + _sentRequests.length;

  @override
  void initState() {
    super.initState();
    _ownsApiClient = widget.apiClient == null;
    _apiClient = widget.apiClient ?? ApiClient();

    final initial = widget.initialQuery?.trim();
    if (initial != null && initial.isNotEmpty) {
      _friendsFilterController.text = initial;
      _friendsFilterQuery = initial;
      _peopleSearchController.text = initial;
      _peopleSearchQuery = initial;
    }

    _loadSocialData();
    if (_peopleSearchQuery.trim().length >= 2) {
      _searchPeople(_peopleSearchQuery);
    }
  }

  void applySearchQuery(String query) {
    final trimmed = query.trim();
    setState(() {
      _friendsFilterController.text = trimmed;
      _friendsFilterQuery = trimmed;
      _peopleSearchController.text = trimmed;
      _peopleSearchQuery = trimmed;
    });
    _searchPeople(trimmed);
  }

  Future<void> refreshData() async {
    await Future.wait([
      _loadSocialData(),
      if (_peopleSearchQuery.trim().length >= 2)
        _searchPeople(_peopleSearchQuery),
    ]);
  }

  @override
  void dispose() {
    _searchDebounce?.cancel();
    _peopleSearchToken?.cancel('Pantalla cerrada');
    _friendsFilterController.dispose();
    _peopleSearchController.dispose();
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  List<SearchUser> _hydrateDiscoveredUsers(List<SearchUser> users) {
    if (users.isEmpty) return users;
    return users.map((user) {
      final status = user.friendStatus.toLowerCase();
      if (status != 'none' && status.isNotEmpty && user.friendshipId != null) {
        return user;
      }
      final friend = _friends.where((f) => f.userId == user.id).firstOrNull;
      if (friend != null) {
        return user.copyWith(
          friendStatus: 'friends',
          friendshipId: friend.friendshipId,
        );
      }
      final sent = _sentRequests
          .where((r) => r.receiverId == user.id)
          .firstOrNull;
      if (sent != null) {
        return user.copyWith(
          friendStatus: 'pending_sent',
          friendshipId: sent.id,
        );
      }
      final received = _receivedRequests
          .where((r) => r.senderId == user.id)
          .firstOrNull;
      if (received != null) {
        return user.copyWith(
          friendStatus: 'pending_received',
          friendshipId: received.id,
        );
      }
      return user;
    }).toList();
  }

  Future<void> _hydrateRequestUsernames() async {
    final missingIds = <String>{};
    for (final r in _receivedRequests) {
      if (r.username.trim().isEmpty && r.senderId.isNotEmpty) {
        missingIds.add(r.senderId);
      }
    }
    for (final r in _sentRequests) {
      if (r.username.trim().isEmpty && r.receiverId.isNotEmpty) {
        missingIds.add(r.receiverId);
      }
    }
    if (missingIds.isEmpty) return;

    await Future.wait(
      missingIds.map((userId) async {
        if (_profileCache.containsKey(userId)) return;
        try {
          final resp = await _apiClient.getUserProfile(userId);
          final profile = resp.data;
          if (profile != null && profile.username.trim().isNotEmpty) {
            _profileCache[userId] = (
              username: profile.username.trim(),
              avatarUrl: profile.avatarUrl,
            );
          }
        } catch (_) {
          // Si falla la hidratación de un perfil puntual, conservamos el fallback.
        }
      }),
    );

    if (!mounted) return;
    setState(() {
      _receivedRequests = _receivedRequests.map((r) {
        if (r.username.trim().isNotEmpty) return r;
        final cached = _profileCache[r.senderId];
        if (cached == null) return r;
        return r.copyWith(
          username: cached.username,
          avatarUrl: r.avatarUrl ?? cached.avatarUrl,
        );
      }).toList();
      _sentRequests = _sentRequests.map((r) {
        if (r.username.trim().isNotEmpty) return r;
        final cached = _profileCache[r.receiverId];
        if (cached == null) return r;
        return r.copyWith(
          username: cached.username,
          avatarUrl: r.avatarUrl ?? cached.avatarUrl,
        );
      }).toList();
    });
  }

  Future<void> _loadSocialData() async {
    if (!mounted) return;
    setState(() {
      _isLoadingSocial = true;
      _socialError = null;
    });

    try {
      final results = await Future.wait<Object>([
        _apiClient.getSocialFriends(),
        _apiClient.getReceivedFriendRequests(),
        _apiClient.getSentFriendRequests(),
      ]);
      if (!mounted) return;

      final friendsResp = results[0] as dynamic;
      final receivedResp = results[1] as dynamic;
      final sentResp = results[2] as dynamic;

      setState(() {
        _friends =
            (friendsResp.data as List<SocialFriend>?) ?? const <SocialFriend>[];
        _receivedRequests =
            (receivedResp.data as List<SocialFriendRequest>?) ??
            const <SocialFriendRequest>[];
        _sentRequests =
            (sentResp.data as List<SocialFriendRequest>?) ??
            const <SocialFriendRequest>[];
        _discoveredUsers = _hydrateDiscoveredUsers(_discoveredUsers);
        _isLoadingSocial = false;
        _socialError = null;
      });
      unawaited(_hydrateRequestUsernames());
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _isLoadingSocial = false;
        _socialError = error.message;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _isLoadingSocial = false;
        _socialError = 'No se pudo cargar tu red de amigos.';
      });
    }
  }

  void _onPeopleQueryChanged(String value) {
    setState(() => _peopleSearchQuery = value);
    _searchDebounce?.cancel();
    if (value.trim().length < 2) {
      _peopleSearchToken?.cancel('Búsqueda corta');
      setState(() {
        _discoveredUsers = const [];
        _isSearchingPeople = false;
        _peopleError = null;
      });
      return;
    }
    _searchDebounce = Timer(const Duration(milliseconds: 280), () {
      if (mounted) _searchPeople(value);
    });
  }

  Future<void> _searchPeople(String rawQuery) async {
    final trimmed = rawQuery.trim();
    _peopleSearchToken?.cancel('Nueva búsqueda');
    if (trimmed.length < 2) {
      _peopleSearchToken = null;
      if (!mounted) return;
      setState(() {
        _discoveredUsers = const [];
        _isSearchingPeople = false;
        _peopleError = null;
      });
      return;
    }

    final token = CancelToken();
    _peopleSearchToken = token;

    if (!mounted) return;
    setState(() {
      _isSearchingPeople = true;
      _peopleError = null;
    });

    try {
      final response = await _apiClient.searchUsers(
        trimmed,
        limit: 20,
        cancelToken: token,
      );
      if (!mounted || token.isCancelled) return;
      final selfId = _apiClient.currentUserId;
      final items = (response.data?.items ?? const <SearchUser>[])
          .where((u) => selfId == null || u.id != selfId)
          .toList();
      setState(() {
        _discoveredUsers = _hydrateDiscoveredUsers(items);
        _isSearchingPeople = false;
        _peopleError = null;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted) return;
      setState(() {
        _isSearchingPeople = false;
        _peopleError = 'No se pudo buscar personas. Inténtalo de nuevo.';
      });
    } on ApiException catch (error) {
      if (!mounted || token.isCancelled) return;
      setState(() {
        _isSearchingPeople = false;
        _peopleError = error.message;
      });
    } catch (_) {
      if (!mounted || token.isCancelled) return;
      setState(() {
        _isSearchingPeople = false;
        _peopleError = 'No se pudo buscar personas. Inténtalo de nuevo.';
      });
    }
  }

  List<SocialFriend> get _filteredFriends {
    final query = _friendsFilterQuery.trim().toLowerCase();
    if (query.isEmpty) return _friends;
    return _friends
        .where((friend) => friend.username.toLowerCase().contains(query))
        .toList();
  }

  Future<void> _openUserProfile(String username, String userId) async {
    final shell = DesktopShellScope.maybeOf(context);
    if (shell != null) {
      shell.openProfile(username: username, userId: userId);
      return;
    }
    await Navigator.push<void>(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ProfileScreen(
          username: username,
          userId: userId,
          apiClient: _apiClient,
        ),
      ),
    );
    if (mounted) {
      await refreshData();
    }
  }

  Future<void> _confirmRemoveFriend(SocialFriend friend) async {
    final themeCtrl = MeloopThemeController.instance;
    final isDark = themeCtrl.isDarkCardStyle;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: isDark ? const Color(0xFF1A2230) : Colors.white,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(18)),
        title: Row(
          children: [
            Container(
              width: 38,
              height: 38,
              decoration: BoxDecoration(
                color: isDark
                    ? const Color(0xFFE04848).withValues(alpha: 0.22)
                    : const Color(0xFFFFEAEA),
                borderRadius: BorderRadius.circular(10),
              ),
              child: const Icon(
                Icons.person_remove_rounded,
                color: Color(0xFFE04848),
                size: 20,
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Text(
                'Eliminar amigo',
                style: MeloopTypography.lexend(
                  fontSize: 17,
                  fontWeight: FontWeight.w700,
                  color: themeCtrl.cardTitleColor,
                ),
              ),
            ),
          ],
        ),
        content: Text(
          '¿Seguro que quieres eliminar a ${friend.username} de tu red de amigos? Tendrás que enviar una nueva solicitud si quieres volver a conectarte.',
          style: MeloopTypography.lexend(
            fontSize: 13.5,
            color: themeCtrl.cardMutedColor,
            height: 1.45,
          ),
        ),
        actionsPadding: const EdgeInsets.fromLTRB(18, 0, 18, 16),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext, false),
            child: Text(
              'Cancelar',
              style: MeloopTypography.lexend(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
                color: themeCtrl.cardMutedColor,
              ),
            ),
          ),
          ElevatedButton(
            style: ElevatedButton.styleFrom(
              backgroundColor: const Color(0xFFE04848),
              foregroundColor: Colors.white,
              elevation: 0,
              padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 10),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(20),
              ),
            ),
            onPressed: () => Navigator.pop(dialogContext, true),
            child: Text(
              'Eliminar',
              style: MeloopTypography.lexend(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
                color: Colors.white,
              ),
            ),
          ),
        ],
      ),
    );

    if (confirmed != true || !mounted) return;
    final busyKey = 'remove:${friend.friendshipId}';
    if (_busyActions.contains(busyKey)) return;

    setState(() => _busyActions.add(busyKey));
    try {
      await _apiClient.removeFriend(friend.friendshipId);
      if (!mounted) return;
      setState(() {
        _busyActions.remove(busyKey);
        _friends = _friends
            .where((item) => item.friendshipId != friend.friendshipId)
            .toList();
        _discoveredUsers = _discoveredUsers
            .map(
              (u) => u.id == friend.userId
                  ? u.copyWith(friendStatus: 'none', clearFriendshipId: true)
                  : u,
            )
            .toList();
      });
      showMeloopToastPill(
        context,
        message: '${friend.username} eliminado de amigos',
        icon: Icons.person_remove_outlined,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _busyActions.remove(busyKey));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _handleReceivedRequest(
    SocialFriendRequest request, {
    required bool accepted,
  }) async {
    final busyKey = 'req:${request.id}';
    if (_busyActions.contains(busyKey)) return;
    setState(() => _busyActions.add(busyKey));
    final displayName = request.displayName(isReceived: true);

    try {
      if (accepted) {
        await _apiClient.acceptFriendRequest(request.id);
      } else {
        await _apiClient.rejectFriendRequest(request.id);
      }
      if (!mounted) return;
      setState(() {
        _busyActions.remove(busyKey);
        _receivedRequests = _receivedRequests
            .where((item) => item.id != request.id)
            .toList();
        if (accepted) {
          final alreadyPresent = _friends.any(
            (f) => f.userId == request.senderId,
          );
          if (!alreadyPresent) {
            _friends = [
              SocialFriend(
                friendshipId: request.id,
                userId: request.senderId,
                username: displayName,
                avatarUrl: request.avatarUrl,
              ),
              ..._friends,
            ];
          }
        }
        _discoveredUsers = _discoveredUsers
            .map(
              (u) => u.id == request.senderId
                  ? u.copyWith(
                      friendStatus: accepted ? 'friends' : 'none',
                      friendshipId: accepted ? request.id : null,
                      clearFriendshipId: !accepted,
                    )
                  : u,
            )
            .toList();
      });
      showMeloopToastPill(
        context,
        message: accepted
            ? 'Aceptaste a $displayName'
            : 'Solicitud de $displayName rechazada',
        icon: accepted ? Icons.check_rounded : Icons.close_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _busyActions.remove(busyKey));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _cancelSentRequest(SocialFriendRequest request) async {
    final busyKey = 'req:${request.id}';
    if (_busyActions.contains(busyKey)) return;
    setState(() => _busyActions.add(busyKey));
    final displayName = request.displayName(isReceived: false);

    try {
      await _apiClient.cancelFriendRequest(request.id);
      if (!mounted) return;
      setState(() {
        _busyActions.remove(busyKey);
        _sentRequests = _sentRequests
            .where((item) => item.id != request.id)
            .toList();
        _discoveredUsers = _discoveredUsers
            .map(
              (u) => u.id == request.receiverId
                  ? u.copyWith(friendStatus: 'none', clearFriendshipId: true)
                  : u,
            )
            .toList();
      });
      showMeloopToastPill(
        context,
        message: 'Solicitud a $displayName cancelada',
        icon: Icons.undo_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _busyActions.remove(busyKey));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _sendFriendRequestToUser(SearchUser user) async {
    final busyKey = 'user:${user.id}';
    if (_busyActions.contains(busyKey)) return;
    setState(() => _busyActions.add(busyKey));

    try {
      final resp = await _apiClient.sendFriendRequest(user.id);
      final createdId = resp.data?['id_amistad']?.toString().trim();
      if (!mounted) return;
      setState(() {
        _busyActions.remove(busyKey);
        _discoveredUsers = _discoveredUsers
            .map(
              (item) => item.id == user.id
                  ? item.copyWith(
                      friendStatus: 'pending_sent',
                      friendshipId: createdId,
                    )
                  : item,
            )
            .toList();
        if (createdId != null &&
            createdId.isNotEmpty &&
            !_sentRequests.any((r) => r.id == createdId)) {
          _sentRequests = [
            SocialFriendRequest(
              id: createdId,
              senderId: _apiClient.currentUserId ?? '',
              receiverId: user.id,
              status: 'PENDIENTE',
              username: user.name,
              avatarUrl: user.avatarUrl,
            ),
            ..._sentRequests,
          ];
        }
      });
      showMeloopToastPill(
        context,
        message: 'Solicitud enviada a ${user.name}',
        icon: Icons.person_add_alt_1_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _busyActions.remove(busyKey));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _handleDiscoveredUserAction(SearchUser user) async {
    final status = user.friendStatus.toLowerCase();
    if (status == 'pending_sent' || status == 'pending') {
      final matchingSent = _sentRequests
          .where((r) => r.receiverId == user.id)
          .firstOrNull;
      final requestId = user.friendshipId ?? matchingSent?.id;
      if (requestId == null || requestId.isEmpty) return;
      await _cancelSentRequest(
        matchingSent ??
            SocialFriendRequest(
              id: requestId,
              senderId: _apiClient.currentUserId ?? '',
              receiverId: user.id,
              status: 'PENDIENTE',
              username: user.name,
              avatarUrl: user.avatarUrl,
            ),
      );
      return;
    }

    if (status == 'pending_received') {
      final matchingReceived = _receivedRequests
          .where((r) => r.senderId == user.id)
          .firstOrNull;
      final requestId = user.friendshipId ?? matchingReceived?.id;
      if (requestId == null || requestId.isEmpty) return;
      await _handleReceivedRequest(
        matchingReceived ??
            SocialFriendRequest(
              id: requestId,
              senderId: user.id,
              receiverId: _apiClient.currentUserId ?? '',
              status: 'PENDIENTE',
              username: user.name,
              avatarUrl: user.avatarUrl,
            ),
        accepted: true,
      );
      return;
    }

    if (status == 'none' || status.isEmpty) {
      await _sendFriendRequestToUser(user);
    }
  }

  @override
  Widget build(BuildContext context) {
    final double screenWidth = MediaQuery.sizeOf(context).width;
    final bool isDesktop = screenWidth > 900;
    final bool insideDesktopShell = DesktopShellScope.maybeOf(context) != null;
    final bool insideMobileShell = MobileShellScope.maybeOf(context) != null;

    if (isDesktop && _activeTab == _FriendsTab.discover) {
      _activeTab = _FriendsTab.friends;
    }

    return AnimatedBuilder(
      animation: MeloopThemeController.instance,
      builder: (context, _) => Scaffold(
        backgroundColor: Colors.transparent,
        body: Column(
          children: [
            if (!insideDesktopShell && !insideMobileShell)
              _buildTopBar(isDesktop, context),
            Expanded(
              child: isDesktop ? _buildDesktopLayout() : _buildMobileLayout(),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildTopBar(bool isDesktop, BuildContext context) {
    if (!isDesktop && defaultTargetPlatform == TargetPlatform.android) {
      return MobileAppHeader(
        onSearchTap: () => openGlobalSearch(context, apiClient: _apiClient),
        apiClient: _apiClient,
      );
    }

    return DesktopAppHeader(
      activeSection: DesktopNavigationSection.friends,
      onHomeTap: () => navigateToDesktopHome(context),
      onFriendsTap: () {},
      onArtistsTap: () => navigateToDesktopSection(
        context,
        (_) => ArtistsAndSongsScreen(apiClient: _apiClient),
      ),
      onProfileTap: () => navigateToDesktopSection(
        context,
        (_) => ProfileScreen(apiClient: _apiClient),
      ),
      onSearchTap: () => openGlobalSearch(context, apiClient: _apiClient),
      apiClient: _apiClient,
    );
  }

  Widget _buildDesktopLayout() {
    final gamification = GamificationDemoController.instance;

    return LayoutBuilder(
      builder: (context, constraints) {
        final double horizontalPadding = (constraints.maxWidth * 0.032).clamp(
          24.0,
          56.0,
        );
        final double contentWidth = math.min(
          constraints.maxWidth - horizontalPadding * 2,
          1560.0,
        );
        final double columnGap = (contentWidth * 0.026).clamp(24.0, 42.0);
        final double rightPanelWidth = (contentWidth * 0.34).clamp(
          330.0,
          470.0,
        );

        return Center(
          child: SizedBox(
            width: contentWidth,
            child: Padding(
              padding: const EdgeInsets.only(top: 32, bottom: 22),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Expanded(
                    child: TapeCornerOverlay(
                      leftWidth: 162,
                      rightWidth: 140,
                      child: StackedPaperCard(
                        textureAsset: 'assets/textures/paper.png',
                        padding: const EdgeInsets.fromLTRB(38, 30, 38, 22),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            _buildDesktopLeftHeader(),
                            const SizedBox(height: 18),
                            if (_activeTab == _FriendsTab.friends) ...[
                              _buildFriendsToolbar(isMobile: false),
                              const SizedBox(height: 16),
                            ],
                            Expanded(
                              child: AnimatedSwitcher(
                                duration: const Duration(milliseconds: 220),
                                switchInCurve: Curves.easeOutCubic,
                                switchOutCurve: Curves.easeInCubic,
                                child: _activeTab == _FriendsTab.friends
                                    ? _buildFriendsList(
                                        key: const ValueKey('desktop-friends'),
                                        isMobile: false,
                                      )
                                    : _buildRequestsList(
                                        key: const ValueKey('desktop-requests'),
                                        isMobile: false,
                                      ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                  SizedBox(width: columnGap),
                  SizedBox(
                    width: rightPanelWidth,
                    child: AnimatedBuilder(
                      animation: gamification,
                      builder: (context, _) => Stack(
                        alignment: Alignment.topCenter,
                        clipBehavior: Clip.none,
                        children: [
                          Positioned.fill(
                            child: StackedPaperCard(
                              textureAsset: 'assets/textures/paper.png',
                              tintColor: MeloopThemeController
                                  .instance
                                  .colorTheme
                                  .softCardTint,
                              padding: const EdgeInsets.fromLTRB(
                                24,
                                28,
                                24,
                                20,
                              ),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.stretch,
                                children: [
                                  Text(
                                    'Buscar personas',
                                    textAlign: TextAlign.center,
                                    style: MeloopTypography.lexend(
                                      fontSize: 18.5,
                                      fontWeight: FontWeight.w700,
                                      color: MeloopThemeController
                                          .instance
                                          .cardTitleColor,
                                    ),
                                  ),
                                  const SizedBox(height: 4),
                                  Text(
                                    'Encuentra cuentas reales y abre su perfil',
                                    textAlign: TextAlign.center,
                                    style: MeloopTypography.lexend(
                                      fontSize: 12,
                                      color: MeloopThemeController
                                          .instance
                                          .cardMutedColor,
                                    ),
                                  ),
                                  const SizedBox(height: 12),
                                  _buildPeopleSearchBar(isMobile: false),
                                  const SizedBox(height: 12),
                                  Divider(
                                    height: 1,
                                    thickness: 1,
                                    color: MeloopThemeController
                                        .instance
                                        .cardDividerColor,
                                  ),
                                  const SizedBox(height: 12),
                                  Expanded(
                                    child: _buildPeopleResultsList(
                                      isMobile: false,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                          Positioned(
                            top: -20,
                            child: CustomizablePin(
                              color: gamification.activePinColor,
                              size: 48,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildDesktopLeftHeader() {
    final requestsLabel = _pendingRequestsCount == 0
        ? 'Solicitudes'
        : 'Solicitudes ($_pendingRequestsCount)';

    final subtitle = _isLoadingSocial
        ? 'Cargando tu red de amigos...'
        : '${_friends.length} ${_friends.length == 1 ? 'amigo' : 'amigos'} · '
              '${_receivedRequests.length} recibidas · ${_sentRequests.length} enviadas';

    final titleBlock = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Transform.rotate(
          angle: -2.2 * math.pi / 180.0,
          child: Text(
            'Red de amigos',
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: MeloopTypography.momoDisplay(
              fontSize: 30,
              color: MeloopThemeController.instance.cardTitleColor,
            ),
          ),
        ),
        const SizedBox(height: 2),
        Text(
          subtitle,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: MeloopTypography.lexend(
            fontSize: 12.5,
            color: MeloopThemeController.instance.cardMutedColor,
          ),
        ),
      ],
    );

    final pillTabs = MeloopPillTabs<_FriendsTab>(
      items: [
        const MeloopPillItem(value: _FriendsTab.friends, label: 'Amigos'),
        MeloopPillItem(value: _FriendsTab.requests, label: requestsLabel),
      ],
      selectedValue: _activeTab == _FriendsTab.discover
          ? _FriendsTab.friends
          : _activeTab,
      onSelected: (tab) => setState(() => _activeTab = tab),
      height: 44,
      padding: 4,
      fontSize: 14,
      horizontalItemPadding: 18,
      fixedButtonWidth: 154,
      pillColor: _pillTrackColor,
      equalWidths: true,
    );

    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth < 660) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              titleBlock,
              const SizedBox(height: 14),
              Center(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: pillTabs,
                ),
              ),
            ],
          );
        }

        return Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Expanded(child: titleBlock),
            const SizedBox(width: 16),
            pillTabs,
          ],
        );
      },
    );
  }

  Widget _buildMobileLayout() {
    final isAndroid = defaultTargetPlatform == TargetPlatform.android;
    final requestsLabel = _pendingRequestsCount == 0
        ? 'Solicitudes'
        : 'Solicitudes ($_pendingRequestsCount)';

    return Padding(
      padding: const EdgeInsets.fromLTRB(10, 12, 10, 0),
      child: TapeCornerOverlay(
        leftWidth: 96,
        rightWidth: 84,
        child: StackedPaperCard(
          textureAsset: 'assets/textures/paper.png',
          padding: const EdgeInsets.fromLTRB(14, 16, 14, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  Expanded(
                    child: Align(
                      alignment: Alignment.centerLeft,
                      child: Transform.rotate(
                        angle: -2.0 * math.pi / 180.0,
                        child: Text(
                          'Red de amigos',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.momoDisplay(
                            fontSize: 22,
                            color:
                                MeloopThemeController.instance.cardTitleColor,
                          ),
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 4,
                    ),
                    decoration: BoxDecoration(
                      color: MeloopThemeController.instance.softBadgeBgColor,
                      borderRadius: BorderRadius.circular(14),
                    ),
                    child: Text(
                      '${_friends.length} ${_friends.length == 1 ? 'amigo' : 'amigos'}',
                      style: MeloopTypography.lexend(
                        fontSize: 11.5,
                        fontWeight: FontWeight.w600,
                        color: MeloopThemeController.instance.softBadgeFgColor,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              LayoutBuilder(
                builder: (context, tabConstraints) {
                  final buttonWidth = ((tabConstraints.maxWidth - 8) / 3).clamp(
                    84.0,
                    140.0,
                  );
                  return Center(
                    child: MeloopPillTabs<_FriendsTab>(
                      items: [
                        const MeloopPillItem(
                          value: _FriendsTab.friends,
                          label: 'Amigos',
                        ),
                        MeloopPillItem(
                          value: _FriendsTab.requests,
                          label: requestsLabel,
                        ),
                        const MeloopPillItem(
                          value: _FriendsTab.discover,
                          label: 'Buscar',
                        ),
                      ],
                      selectedValue: _activeTab,
                      onSelected: (tab) => setState(() => _activeTab = tab),
                      height: 38,
                      padding: 4,
                      fontSize: 12,
                      horizontalItemPadding: 8,
                      fixedButtonWidth: buttonWidth,
                      pillColor: _pillTrackColor,
                      equalWidths: true,
                    ),
                  );
                },
              ),
              const SizedBox(height: 12),
              if (_activeTab == _FriendsTab.friends) ...[
                _buildFriendsToolbar(isMobile: true),
                const SizedBox(height: 10),
              ] else if (_activeTab == _FriendsTab.discover) ...[
                _buildPeopleSearchBar(isMobile: true),
                const SizedBox(height: 10),
              ],
              Expanded(
                child: AnimatedSwitcher(
                  duration: const Duration(milliseconds: 200),
                  child: switch (_activeTab) {
                    _FriendsTab.friends => _buildFriendsList(
                      key: const ValueKey('mobile-friends'),
                      isMobile: true,
                      bottomPadding: isAndroid ? 142 : 24,
                    ),
                    _FriendsTab.requests => _buildRequestsList(
                      key: const ValueKey('mobile-requests'),
                      isMobile: true,
                      bottomPadding: isAndroid ? 142 : 24,
                    ),
                    _FriendsTab.discover => _buildPeopleResultsList(
                      key: const ValueKey('mobile-discover'),
                      isMobile: true,
                      bottomPadding: isAndroid ? 142 : 24,
                    ),
                  },
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildFriendsToolbar({required bool isMobile}) {
    final themeCtrl = MeloopThemeController.instance;
    final barHeight = isMobile ? 38.0 : 40.0;
    final searchField = Container(
      height: barHeight,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: themeCtrl.inputFillColor,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: themeCtrl.inputBorderColor),
      ),
      child: TextField(
        controller: _friendsFilterController,
        textAlignVertical: TextAlignVertical.center,
        onChanged: (value) => setState(() => _friendsFilterQuery = value),
        style: MeloopTypography.lexend(
          fontSize: isMobile ? 12.5 : 13.5,
          color: themeCtrl.cardTitleColor,
        ),
        decoration: InputDecoration(
          hintText: 'Filtrar en tus amigos...',
          hintStyle: MeloopTypography.lexend(
            fontSize: isMobile ? 12.5 : 13.5,
            color: themeCtrl.cardSubtleMutedColor,
          ),
          prefixIcon: Icon(
            Icons.search_rounded,
            size: 19,
            color: themeCtrl.cardMutedColor,
          ),
          prefixIconConstraints: BoxConstraints(
            minWidth: 40,
            minHeight: barHeight - 2,
          ),
          suffixIcon: _friendsFilterQuery.isNotEmpty
              ? IconButton(
                  tooltip: 'Limpiar filtro',
                  padding: EdgeInsets.zero,
                  icon: Icon(
                    Icons.close_rounded,
                    size: 17,
                    color: themeCtrl.cardMutedColor,
                  ),
                  onPressed: () {
                    _friendsFilterController.clear();
                    setState(() => _friendsFilterQuery = '');
                  },
                )
              : null,
          suffixIconConstraints: BoxConstraints(
            minWidth: 36,
            minHeight: barHeight - 2,
          ),
          border: InputBorder.none,
          isCollapsed: true,
          contentPadding: const EdgeInsets.only(right: 12),
        ),
      ),
    );

    return Row(
      children: [
        Expanded(child: searchField),
        const SizedBox(width: 8),
        Tooltip(
          message: 'Actualizar amigos',
          child: Material(
            color: themeCtrl.inputFillColor,
            shape: CircleBorder(
              side: BorderSide(color: themeCtrl.inputBorderColor),
            ),
            child: InkWell(
              customBorder: const CircleBorder(),
              onTap: _isLoadingSocial ? null : refreshData,
              child: SizedBox(
                width: barHeight,
                height: barHeight,
                child: Icon(
                  Icons.refresh_rounded,
                  size: 19,
                  color: themeCtrl.cardMutedColor,
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildPeopleSearchBar({required bool isMobile}) {
    final themeCtrl = MeloopThemeController.instance;
    final barHeight = isMobile ? 38.0 : 40.0;
    return Container(
      height: barHeight,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: themeCtrl.inputFillColor,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: themeCtrl.inputBorderColor),
      ),
      child: TextField(
        controller: _peopleSearchController,
        textAlignVertical: TextAlignVertical.center,
        textInputAction: TextInputAction.search,
        onChanged: _onPeopleQueryChanged,
        onSubmitted: _searchPeople,
        style: MeloopTypography.lexend(
          fontSize: isMobile ? 12.5 : 13.5,
          color: themeCtrl.cardTitleColor,
        ),
        decoration: InputDecoration(
          hintText: 'Buscar usuarios por nombre...',
          hintStyle: MeloopTypography.lexend(
            fontSize: isMobile ? 12.5 : 13.5,
            color: themeCtrl.cardSubtleMutedColor,
          ),
          prefixIcon: Icon(
            Icons.person_search_rounded,
            size: 19,
            color: themeCtrl.cardMutedColor,
          ),
          prefixIconConstraints: BoxConstraints(
            minWidth: 40,
            minHeight: barHeight - 2,
          ),
          suffixIcon: _peopleSearchQuery.isNotEmpty
              ? IconButton(
                  tooltip: 'Limpiar búsqueda',
                  padding: EdgeInsets.zero,
                  icon: Icon(
                    Icons.close_rounded,
                    size: 17,
                    color: themeCtrl.cardMutedColor,
                  ),
                  onPressed: () {
                    _peopleSearchController.clear();
                    setState(() => _peopleSearchQuery = '');
                    _searchPeople('');
                  },
                )
              : null,
          suffixIconConstraints: BoxConstraints(
            minWidth: 36,
            minHeight: barHeight - 2,
          ),
          border: InputBorder.none,
          isCollapsed: true,
          contentPadding: const EdgeInsets.only(right: 12),
        ),
      ),
    );
  }

  Widget _buildFriendsList({
    Key? key,
    required bool isMobile,
    double bottomPadding = 16,
  }) {
    if (_isLoadingSocial) {
      return _buildLoadingPanel(key: key, label: 'Cargando amigos...');
    }
    if (_socialError != null) {
      return _buildErrorPanel(
        key: key,
        message: _socialError!,
        onRetry: _loadSocialData,
      );
    }

    final visibleFriends = _filteredFriends;
    if (_friends.isEmpty) {
      return _buildEmptyPanel(
        key: key,
        icon: Icons.people_outline_rounded,
        title: 'Aún no tienes amigos',
        subtitle: 'Busca a otras personas para visitar sus perfiles y enviar solicitudes de amistad.',
      );
    }

    if (visibleFriends.isEmpty) {
      return _buildEmptyPanel(
        key: key,
        icon: Icons.search_off_rounded,
        title: 'Sin resultados',
        subtitle: 'No encontramos amigos que coincidan con tu filtro actual.',
      );
    }

    return ListView.builder(
      key: key,
      padding: EdgeInsets.only(bottom: bottomPadding, right: isMobile ? 0 : 4),
      itemCount: visibleFriends.length,
      itemBuilder: (context, index) {
        final friend = visibleFriends[index];
        return _FriendProfileTile(
          friend: friend,
          isMobile: isMobile,
          isBusy: _busyActions.contains('remove:${friend.friendshipId}'),
          onTap: () => _openUserProfile(friend.username, friend.userId),
          onDeleteTap: () => _confirmRemoveFriend(friend),
        );
      },
    );
  }

  Widget _buildRequestsList({
    Key? key,
    required bool isMobile,
    double bottomPadding = 16,
  }) {
    if (_isLoadingSocial) {
      return _buildLoadingPanel(key: key, label: 'Cargando solicitudes...');
    }
    if (_socialError != null) {
      return _buildErrorPanel(
        key: key,
        message: _socialError!,
        onRetry: _loadSocialData,
      );
    }
    if (_receivedRequests.isEmpty && _sentRequests.isEmpty) {
      return _buildEmptyPanel(
        key: key,
        icon: Icons.mark_email_read_outlined,
        title: 'No tienes solicitudes pendientes',
        subtitle: 'Cuando recibas o envíes solicitudes de amistad, podrás aceptarlas, rechazarlas o cancelarlas aquí.',
      );
    }

    final themeCtrl = MeloopThemeController.instance;
    return ListView(
      key: key,
      padding: EdgeInsets.only(bottom: bottomPadding, right: isMobile ? 0 : 4),
      children: [
        if (_receivedRequests.isNotEmpty) ...[
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Text(
              'Recibidas (${_receivedRequests.length})',
              style: MeloopTypography.lexend(
                fontSize: 12.5,
                fontWeight: FontWeight.w700,
                color: themeCtrl.cardMutedColor,
              ),
            ),
          ),
          for (final request in _receivedRequests)
            _FriendRequestTile(
              request: request,
              isReceived: true,
              isMobile: isMobile,
              isBusy: _busyActions.contains('req:${request.id}'),
              onTap: () => _openUserProfile(
                request.displayName(isReceived: true),
                request.senderId,
              ),
              onAccept: () => _handleReceivedRequest(request, accepted: true),
              onReject: () => _handleReceivedRequest(request, accepted: false),
            ),
        ],
        if (_sentRequests.isNotEmpty) ...[
          Padding(
            padding: EdgeInsets.only(
              top: _receivedRequests.isNotEmpty ? 10 : 0,
              bottom: 8,
            ),
            child: Text(
              'Enviadas (${_sentRequests.length})',
              style: MeloopTypography.lexend(
                fontSize: 12.5,
                fontWeight: FontWeight.w700,
                color: themeCtrl.cardMutedColor,
              ),
            ),
          ),
          for (final request in _sentRequests)
            _FriendRequestTile(
              request: request,
              isReceived: false,
              isMobile: isMobile,
              isBusy: _busyActions.contains('req:${request.id}'),
              onTap: () => _openUserProfile(
                request.displayName(isReceived: false),
                request.receiverId,
              ),
              onCancel: () => _cancelSentRequest(request),
            ),
        ],
      ],
    );
  }

  Widget _buildPeopleResultsList({
    Key? key,
    required bool isMobile,
    double bottomPadding = 16,
  }) {
    if (_isSearchingPeople) {
      return _buildLoadingPanel(key: key, label: 'Buscando personas...');
    }
    if (_peopleError != null) {
      return _buildErrorPanel(
        key: key,
        message: _peopleError!,
        onRetry: () => _searchPeople(_peopleSearchQuery),
      );
    }
    if (_discoveredUsers.isEmpty) {
      final trimmed = _peopleSearchQuery.trim();
      final needsMoreChars = trimmed.length < 2;
      return _buildEmptyPanel(
        key: key,
        icon: needsMoreChars
            ? Icons.person_search_rounded
            : Icons.search_off_rounded,
        title: trimmed.isEmpty
            ? 'Busca personas por nombre'
            : needsMoreChars
            ? 'Escribe al menos 2 caracteres'
            : 'Sin resultados para «$trimmed»',
        subtitle: needsMoreChars
            ? 'Escribe al menos 2 caracteres para encontrar cuentas reales en Meloop.'
            : 'Prueba con otro nombre de usuario.',
      );
    }

    return ListView.builder(
      key: key,
      padding: EdgeInsets.only(bottom: bottomPadding, right: isMobile ? 0 : 2),
      itemCount: _discoveredUsers.length,
      itemBuilder: (context, index) {
        final user = _discoveredUsers[index];
        final isBusy =
            _busyActions.contains('user:${user.id}') ||
            (user.friendshipId != null &&
                _busyActions.contains('req:${user.friendshipId}'));
        return _DiscoverUserTile(
          user: user,
          isMobile: isMobile,
          isBusy: isBusy,
          onTap: () => _openUserProfile(user.name, user.id),
          onActionTap: () => _handleDiscoveredUserAction(user),
        );
      },
    );
  }

  Widget _buildLoadingPanel({Key? key, required String label}) {
    final themeCtrl = MeloopThemeController.instance;
    return Center(
      key: key,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              width: 28,
              height: 28,
              child: CircularProgressIndicator(
                strokeWidth: 2.6,
                color: _tealAccent,
              ),
            ),
            const SizedBox(height: 12),
            Text(
              label,
              style: MeloopTypography.lexend(
                fontSize: 13,
                color: themeCtrl.cardMutedColor,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildErrorPanel({
    Key? key,
    required String message,
    required VoidCallback onRetry,
  }) {
    final themeCtrl = MeloopThemeController.instance;
    return Center(
      key: key,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              Icons.cloud_off_rounded,
              size: 42,
              color: themeCtrl.cardSubtleMutedColor,
            ),
            const SizedBox(height: 10),
            Text(
              message,
              textAlign: TextAlign.center,
              style: MeloopTypography.lexend(
                fontSize: 13,
                color: themeCtrl.cardMutedColor,
                height: 1.4,
              ),
            ),
            const SizedBox(height: 12),
            OutlinedButton.icon(
              onPressed: onRetry,
              style: OutlinedButton.styleFrom(
                foregroundColor: _tealAccent,
                side: BorderSide(color: _tealAccent.withValues(alpha: 0.5)),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(18),
                ),
              ),
              icon: const Icon(Icons.refresh_rounded, size: 16),
              label: Text(
                'Reintentar',
                style: MeloopTypography.lexend(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildEmptyPanel({
    Key? key,
    required IconData icon,
    required String title,
    required String subtitle,
  }) {
    final themeCtrl = MeloopThemeController.instance;
    return Center(
      key: key,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 46, color: themeCtrl.cardSubtleMutedColor),
            const SizedBox(height: 12),
            Text(
              title,
              textAlign: TextAlign.center,
              style: MeloopTypography.lexend(
                fontSize: 15.5,
                fontWeight: FontWeight.w600,
                color: themeCtrl.cardTitleColor,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              subtitle,
              textAlign: TextAlign.center,
              style: MeloopTypography.lexend(
                fontSize: 12.5,
                color: themeCtrl.cardMutedColor,
                height: 1.4,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _FriendProfileTile extends StatelessWidget {
  const _FriendProfileTile({
    required this.friend,
    required this.isMobile,
    required this.isBusy,
    required this.onTap,
    required this.onDeleteTap,
  });

  final SocialFriend friend;
  final bool isMobile;
  final bool isBusy;
  final VoidCallback onTap;
  final VoidCallback onDeleteTap;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    final isDark = themeCtrl.isDarkCardStyle;
    return Container(
      margin: EdgeInsets.only(bottom: isMobile ? 10 : 12),
      decoration: BoxDecoration(
        color: themeCtrl.innerTileColor,
        border: Border.all(color: themeCtrl.innerTileBorderColor),
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.055),
                  blurRadius: 8,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: onTap,
          child: Padding(
            padding: EdgeInsets.symmetric(
              horizontal: isMobile ? 12 : 16,
              vertical: isMobile ? 11 : 13,
            ),
            child: Row(
              children: [
                _FramedAvatar(
                  size: isMobile ? 46 : 54,
                  avatarUrl: friend.avatarUrl,
                ),
                SizedBox(width: isMobile ? 12 : 16),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        friend.username,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: isMobile ? 15 : 16,
                          fontWeight: FontWeight.w700,
                          color: themeCtrl.cardTitleColor,
                          height: 1.2,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        'Amigo en Meloop',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: isMobile ? 12 : 13,
                          color: themeCtrl.cardMutedColor,
                        ),
                      ),
                    ],
                  ),
                ),
                SizedBox(width: isMobile ? 6 : 12),
                if (!isMobile) ...[
                  OutlinedButton(
                    style: OutlinedButton.styleFrom(
                      foregroundColor: themeCtrl.accentLinkColor,
                      side: BorderSide(
                        color: isDark
                            ? themeCtrl.colorTheme.headerTop.withValues(
                                alpha: 0.45,
                              )
                            : themeCtrl.colorTheme.gridLine,
                      ),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 14,
                        vertical: 9,
                      ),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(20),
                      ),
                    ),
                    onPressed: onTap,
                    child: Text(
                      'Ver perfil',
                      style: MeloopTypography.lexend(
                        fontSize: 12.5,
                        fontWeight: FontWeight.w600,
                        color: themeCtrl.accentLinkColor,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                ],
                Tooltip(
                  message: 'Eliminar amigo',
                  child: Material(
                    color: isDark
                        ? const Color(0xFFE04848).withValues(alpha: 0.20)
                        : const Color(0xFFFFF1F1),
                    borderRadius: BorderRadius.circular(20),
                    child: InkWell(
                      onTap: isBusy ? null : onDeleteTap,
                      borderRadius: BorderRadius.circular(20),
                      child: Padding(
                        padding: EdgeInsets.symmetric(
                          horizontal: isMobile ? 9 : 12,
                          vertical: 8,
                        ),
                        child: isBusy
                            ? const SizedBox(
                                width: 16,
                                height: 16,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                ),
                              )
                            : Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  Icon(
                                    Icons.person_remove_outlined,
                                    color: isDark
                                        ? const Color(0xFFFF7A7A)
                                        : const Color(0xFFD94444),
                                    size: 18,
                                  ),
                                  if (!isMobile) ...[
                                    const SizedBox(width: 6),
                                    Text(
                                      'Eliminar',
                                      style: MeloopTypography.lexend(
                                        fontSize: 12.5,
                                        fontWeight: FontWeight.w600,
                                        color: isDark
                                            ? const Color(0xFFFF7A7A)
                                            : const Color(0xFFD94444),
                                      ),
                                    ),
                                  ],
                                ],
                              ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _FriendRequestTile extends StatelessWidget {
  const _FriendRequestTile({
    required this.request,
    required this.isReceived,
    required this.isMobile,
    required this.isBusy,
    required this.onTap,
    this.onAccept,
    this.onReject,
    this.onCancel,
  });

  final SocialFriendRequest request;
  final bool isReceived;
  final bool isMobile;
  final bool isBusy;
  final VoidCallback onTap;
  final VoidCallback? onAccept;
  final VoidCallback? onReject;
  final VoidCallback? onCancel;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    final isDark = themeCtrl.isDarkCardStyle;
    final displayName = request.displayName(isReceived: isReceived);

    final Widget actions = isBusy
        ? const Padding(
            padding: EdgeInsets.symmetric(horizontal: 12),
            child: SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          )
        : isReceived
        ? Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              OutlinedButton(
                style: OutlinedButton.styleFrom(
                  foregroundColor: themeCtrl.cardMutedColor,
                  side: BorderSide(color: themeCtrl.inputBorderColor),
                  padding: EdgeInsets.symmetric(
                    horizontal: isMobile ? 12 : 16,
                    vertical: isMobile ? 7 : 9,
                  ),
                  minimumSize: isMobile ? const Size(0, 34) : null,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(20),
                  ),
                ),
                onPressed: onReject,
                child: Text(
                  'Rechazar',
                  style: MeloopTypography.lexend(
                    fontSize: isMobile ? 12 : 12.5,
                    fontWeight: FontWeight.w600,
                    color: themeCtrl.cardMutedColor,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              ElevatedButton(
                style: ElevatedButton.styleFrom(
                  backgroundColor: themeCtrl.primaryColor,
                  foregroundColor: Colors.white,
                  elevation: 0,
                  padding: EdgeInsets.symmetric(
                    horizontal: isMobile ? 14 : 18,
                    vertical: isMobile ? 7 : 9,
                  ),
                  minimumSize: isMobile ? const Size(0, 34) : null,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(20),
                  ),
                ),
                onPressed: onAccept,
                child: Text(
                  'Aceptar',
                  style: MeloopTypography.lexend(
                    fontSize: isMobile ? 12 : 12.5,
                    fontWeight: FontWeight.w600,
                    color: Colors.white,
                  ),
                ),
              ),
            ],
          )
        : OutlinedButton(
            style: OutlinedButton.styleFrom(
              foregroundColor: themeCtrl.cardMutedColor,
              side: BorderSide(color: themeCtrl.inputBorderColor),
              padding: EdgeInsets.symmetric(
                horizontal: isMobile ? 12 : 16,
                vertical: isMobile ? 7 : 9,
              ),
              minimumSize: isMobile ? const Size(0, 34) : null,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(20),
              ),
            ),
            onPressed: onCancel,
            child: Text(
              'Cancelar solicitud',
              style: MeloopTypography.lexend(
                fontSize: isMobile ? 12 : 12.5,
                fontWeight: FontWeight.w600,
                color: themeCtrl.cardMutedColor,
              ),
            ),
          );

    return Container(
      margin: EdgeInsets.only(bottom: isMobile ? 10 : 12),
      decoration: BoxDecoration(
        color: themeCtrl.innerTileColor,
        border: Border.all(color: themeCtrl.innerTileBorderColor),
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.055),
                  blurRadius: 8,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: onTap,
          child: Padding(
            padding: EdgeInsets.symmetric(
              horizontal: isMobile ? 12 : 16,
              vertical: isMobile ? 11 : 13,
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    _FramedAvatar(
                      size: isMobile ? 44 : 52,
                      avatarUrl: request.avatarUrl,
                    ),
                    SizedBox(width: isMobile ? 12 : 16),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            displayName,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: isMobile ? 15 : 16,
                              fontWeight: FontWeight.w700,
                              color: themeCtrl.cardTitleColor,
                              height: 1.2,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            isReceived
                                ? 'Te ha enviado una solicitud de amistad'
                                : 'Solicitud de amistad enviada',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: isMobile ? 12 : 13,
                              color: themeCtrl.cardMutedColor,
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (!isMobile) ...[const SizedBox(width: 12), actions],
                  ],
                ),
                if (isMobile) ...[
                  const SizedBox(height: 10),
                  Align(alignment: Alignment.centerRight, child: actions),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _DiscoverUserTile extends StatelessWidget {
  const _DiscoverUserTile({
    required this.user,
    required this.isMobile,
    required this.isBusy,
    required this.onTap,
    required this.onActionTap,
  });

  final SearchUser user;
  final bool isMobile;
  final bool isBusy;
  final VoidCallback onTap;
  final VoidCallback onActionTap;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    final isDark = themeCtrl.isDarkCardStyle;
    final status = user.friendStatus.toLowerCase();
    final isFriend = status == 'friends' || status == 'accepted';
    final isPendingSent = status == 'pending_sent' || status == 'pending';
    final isPendingReceived = status == 'pending_received';

    return Container(
      margin: const EdgeInsets.only(bottom: 12),
      decoration: BoxDecoration(
        color: themeCtrl.innerTileColor,
        border: Border.all(color: themeCtrl.innerTileBorderColor),
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.05),
                  blurRadius: 6,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.center,
                  children: [
                    _FramedAvatar(size: 46, avatarUrl: user.avatarUrl),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            user.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                              color: themeCtrl.cardTitleColor,
                              height: 1.2,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Row(
                            children: [
                              const Icon(
                                Icons.stars_rounded,
                                size: 13.5,
                                color: Color(0xFFD49D26),
                              ),
                              const SizedBox(width: 4),
                              Text(
                                'Nivel ${user.level > 0 ? user.level : 1}',
                                style: MeloopTypography.lexend(
                                  fontSize: 11.5,
                                  color: themeCtrl.cardMutedColor,
                                ),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Row(
                  children: [
                    TextButton(
                      style: TextButton.styleFrom(
                        foregroundColor: themeCtrl.accentLinkColor,
                        padding: const EdgeInsets.symmetric(
                          horizontal: 8,
                          vertical: 4,
                        ),
                        minimumSize: const Size(0, 30),
                      ),
                      onPressed: onTap,
                      child: Text(
                        'Ver perfil',
                        style: MeloopTypography.lexend(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    const Spacer(),
                    if (isFriend)
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 5,
                        ),
                        decoration: BoxDecoration(
                          color: themeCtrl.softBadgeBgColor,
                          borderRadius: BorderRadius.circular(14),
                        ),
                        child: Text(
                          'Amigos',
                          style: MeloopTypography.lexend(
                            fontSize: 11.5,
                            fontWeight: FontWeight.w600,
                            color: themeCtrl.softBadgeFgColor,
                          ),
                        ),
                      )
                    else if (isPendingSent)
                      OutlinedButton(
                        style: OutlinedButton.styleFrom(
                          foregroundColor: themeCtrl.cardMutedColor,
                          side: BorderSide(color: themeCtrl.inputBorderColor),
                          minimumSize: const Size(0, 32),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 12,
                            vertical: 6,
                          ),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(18),
                          ),
                        ),
                        onPressed: isBusy ? null : onActionTap,
                        child: isBusy
                            ? const SizedBox(
                                width: 14,
                                height: 14,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                ),
                              )
                            : Text(
                                'Cancelar',
                                style: MeloopTypography.lexend(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                  color: themeCtrl.cardMutedColor,
                                ),
                              ),
                      )
                    else
                      ElevatedButton.icon(
                        style: ElevatedButton.styleFrom(
                          backgroundColor: themeCtrl.primaryColor,
                          foregroundColor: Colors.white,
                          elevation: 0,
                          minimumSize: const Size(0, 32),
                          padding: EdgeInsets.symmetric(
                            horizontal: isMobile ? 12 : 14,
                            vertical: 6,
                          ),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(18),
                          ),
                        ),
                        onPressed: isBusy ? null : onActionTap,
                        icon: isBusy
                            ? const SizedBox(
                                width: 14,
                                height: 14,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                  color: Colors.white,
                                ),
                              )
                            : Icon(
                                isPendingReceived
                                    ? Icons.check_rounded
                                    : Icons.person_add_alt_1_rounded,
                                size: 15,
                              ),
                        label: Text(
                          isPendingReceived ? 'Aceptar' : 'Agregar',
                          style: MeloopTypography.lexend(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                            color: Colors.white,
                          ),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _FramedAvatar extends StatelessWidget {
  const _FramedAvatar({required this.size, this.avatarUrl});

  final double size;
  final String? avatarUrl;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    final isDark = themeCtrl.isDarkCardStyle;
    final url = avatarUrl?.trim();
    final isNetworkUrl =
        url != null &&
        (url.startsWith('http://') || url.startsWith('https://'));

    final placeholder = ColoredBox(
      color: themeCtrl.placeholderBgColor,
      child: Icon(
        Icons.person,
        size: size * 0.56,
        color: themeCtrl.placeholderIconColor,
      ),
    );

    return Container(
      width: size,
      height: size,
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: isDark ? Colors.white.withValues(alpha: 0.14) : Colors.white,
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.14),
                  blurRadius: 4,
                  offset: const Offset(0, 1),
                ),
              ],
      ),
      child: isNetworkUrl
          ? Image.network(
              url,
              fit: BoxFit.cover,
              errorBuilder: (_, _, _) => placeholder,
            )
          : placeholder,
    );
  }
}
