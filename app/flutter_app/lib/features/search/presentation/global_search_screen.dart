import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_app/core/navigation/artists_and_songs_screen.dart';
import 'package:flutter_app/core/navigation/desktop_navigation_shell.dart';
import 'package:flutter_app/core/navigation/responsive_navigation_shell.dart';
import 'package:flutter_app/features/gamification/presentation/gamification_demo_controller.dart';
import 'package:flutter_app/features/music/presentation/music_search_screen.dart';
import 'package:flutter_app/features/music/presentation/music_track_detail_screen.dart';
import 'package:flutter_app/features/profile/presentation/profile_screen.dart';
import 'package:flutter_app/models/global_search.dart';
import 'package:flutter_app/models/music_track.dart';
import 'package:flutter_app/screens/friends_screen.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/services/auth_session.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/theme/meloop_typography.dart';
import 'package:flutter_app/widgets/desktop_app_header.dart';
import 'package:flutter_app/widgets/meloop_pill_tabs.dart';
import 'package:flutter_app/widgets/meloop_toast_pill.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';
import 'package:flutter_app/widgets/post_card.dart';

enum _SearchSource { users, posts, music }

enum _DesktopLeftTab { all, posts, music }

enum _CompactSearchTab { posts, music, users }

class GlobalSearchScreen extends StatefulWidget {
  final ApiClient? apiClient;
  final TextEditingController? externalQueryController;
  final Listenable? externalSubmitTrigger;
  final MobileShellController? mobileShellController;

  const GlobalSearchScreen({
    super.key,
    this.apiClient,
    this.externalQueryController,
    this.externalSubmitTrigger,
    this.mobileShellController,
  });

  @override
  State<GlobalSearchScreen> createState() => _GlobalSearchScreenState();
}

class _GlobalSearchScreenState extends State<GlobalSearchScreen> {
  MeloopThemeController get _themeCtrl => MeloopThemeController.instance;
  Color get _tealAccent => _themeCtrl.primaryColor;
  Color get _pillTrackColor => _themeCtrl.pillTrackColor;
  Color get _softTint => _themeCtrl.colorTheme.softCardTint;
  Color get _gridBorder => _themeCtrl.colorTheme.gridLine;
  Color get _inkDark => _themeCtrl.cardTitleColor;
  Color get _inkMuted => _themeCtrl.cardMutedColor;
  Color get _accentLink => _themeCtrl.accentLinkColor;

  static const _filters = <String, String>{
    'Texto': 'text',
    'Canción': 'song',
    'Artista': 'artist',
    'Género': 'genre',
  };

  late final TextEditingController _queryController;
  late final bool _ownsQueryController;
  final List<String> _recentSearches = [];
  final Map<_SearchSource, CancelToken> _cancelTokens = {};
  late final ApiClient _apiClient;
  late final bool _ownsApiClient;

  _DesktopLeftTab _desktopLeftTab = _DesktopLeftTab.all;
  _CompactSearchTab _compactTab = _CompactSearchTab.posts;

  List<SearchUser> _users = const [];
  List<SearchPost> _posts = const [];
  List<MusicTrack> _tracks = const [];
  final Map<_SearchSource, String?> _errors = {
    for (final source in _SearchSource.values) source: null,
  };
  final Map<_SearchSource, bool> _loading = {
    for (final source in _SearchSource.values) source: false,
  };
  final Map<_SearchSource, bool> _hasResults = {
    for (final source in _SearchSource.values) source: false,
  };
  final Set<String> _sendingRequests = {};
  String _postFilter = 'text';
  String _activeQuery = '';
  bool _showMinLengthHint = false;

  @override
  void initState() {
    super.initState();
    _apiClient = widget.apiClient ?? ApiClient();
    _ownsApiClient = widget.apiClient == null;
    _ownsQueryController = widget.externalQueryController == null;
    _queryController =
        widget.externalQueryController ?? TextEditingController();
    _queryController.addListener(_onQueryChanged);
    widget.externalSubmitTrigger?.addListener(_onExternalSubmit);

    final initialQuery = _queryController.text.trim();
    if (initialQuery.length >= 2) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _queryController.text.trim() == initialQuery) {
          _searchAll(initialQuery);
        }
      });
    }
  }

  @override
  void didUpdateWidget(covariant GlobalSearchScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.externalSubmitTrigger != widget.externalSubmitTrigger) {
      oldWidget.externalSubmitTrigger?.removeListener(_onExternalSubmit);
      widget.externalSubmitTrigger?.addListener(_onExternalSubmit);
    }
  }

  @override
  void dispose() {
    for (final token in _cancelTokens.values) {
      token.cancel('La búsqueda cambió.');
    }
    widget.externalSubmitTrigger?.removeListener(_onExternalSubmit);
    _queryController.removeListener(_onQueryChanged);
    if (_ownsQueryController) _queryController.dispose();
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  void _onExternalSubmit() {
    _submitSearch();
  }

  void _onQueryChanged() {
    final query = _queryController.text.trim();
    if (query.isEmpty) {
      _cancelPendingRequests();
      setState(() {
        _activeQuery = '';
        _showMinLengthHint = false;
        _clearResults();
      });
      return;
    }
    if (_showMinLengthHint && query.length >= 2) {
      setState(() => _showMinLengthHint = false);
      return;
    }
    setState(() {});
  }

  void _submitSearch([String? rawQuery]) {
    final query = (rawQuery ?? _queryController.text).trim();
    if (query.length < 2) {
      _cancelPendingRequests();
      setState(() {
        _activeQuery = '';
        _showMinLengthHint = query.isNotEmpty;
        _clearResults();
      });
      return;
    }
    _cancelPendingRequests();
    setState(() => _showMinLengthHint = false);
    _searchAll(query);
  }

  void _cancelPendingRequests() {
    for (final token in _cancelTokens.values) {
      token.cancel('La búsqueda cambió.');
    }
    _cancelTokens.clear();
  }

  void _clearResults() {
    _users = const [];
    _posts = const [];
    _tracks = const [];
    for (final source in _SearchSource.values) {
      _errors[source] = null;
      _loading[source] = false;
      _hasResults[source] = false;
    }
  }

  void _searchAll(String query) {
    _activeQuery = query;
    _rememberSearch(query);
    setState(() {
      _users = const [];
      _posts = const [];
      _tracks = const [];
      for (final source in _SearchSource.values) {
        _errors[source] = null;
        _loading[source] = true;
        _hasResults[source] = true;
        _cancelTokens[source] = CancelToken();
      }
    });
    _searchUsers(query, _cancelTokens[_SearchSource.users]!);
    _searchPosts(query, _cancelTokens[_SearchSource.posts]!);
    _searchMusic(query, _cancelTokens[_SearchSource.music]!);
  }

  void _rememberSearch(String query) {
    _recentSearches.remove(query);
    _recentSearches.insert(0, query);
    if (_recentSearches.length > 5) _recentSearches.removeLast();
  }

  void _applyRecentQuery(String query) {
    _queryController.text = query;
    _queryController.selection = TextSelection.collapsed(offset: query.length);
    _submitSearch(query);
  }

  Future<void> _searchUsers(String query, CancelToken token) async {
    try {
      final response = await _apiClient.searchUsers(query, cancelToken: token);
      if (!mounted || token.isCancelled) return;
      setState(() {
        _users = response.data?.items ?? const [];
        _loading[_SearchSource.users] = false;
        _errors[_SearchSource.users] = response.data == null
            ? 'El servicio no devolvió resultados.'
            : null;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted) return;
      _setSourceError(_SearchSource.users, error.message);
    } on ApiException catch (error) {
      if (!mounted || token.isCancelled) return;
      _setSourceError(_SearchSource.users, error.message);
    }
  }

  Future<void> _searchPosts(String query, CancelToken token) async {
    try {
      final response = await _apiClient.searchPosts(
        query,
        filter: _postFilter,
        cancelToken: token,
      );
      if (!mounted || token.isCancelled) return;
      setState(() {
        _posts = response.data?.items ?? const [];
        _loading[_SearchSource.posts] = false;
        _errors[_SearchSource.posts] = response.data == null
            ? 'El servicio no devolvió resultados.'
            : null;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted) return;
      _setSourceError(_SearchSource.posts, error.message);
    } on ApiException catch (error) {
      if (!mounted || token.isCancelled) return;
      _setSourceError(_SearchSource.posts, error.message);
    }
  }

  Future<void> _searchMusic(String query, CancelToken token) async {
    try {
      final response = await _apiClient.searchMusicTracks(
        query,
        cancelToken: token,
      );
      if (!mounted || token.isCancelled) return;
      setState(() {
        _tracks = response.data?.items ?? const [];
        _loading[_SearchSource.music] = false;
        _errors[_SearchSource.music] = response.data == null
            ? 'El servicio de música no devolvió resultados.'
            : null;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted) return;
      _setSourceError(
        _SearchSource.music,
        error.message ?? 'Spotify no está disponible. Inténtalo de nuevo.',
      );
    } on ApiException catch (error) {
      if (!mounted || token.isCancelled) return;
      _setSourceError(_SearchSource.music, error.message);
    }
  }

  void _setSourceError(_SearchSource source, String? message) {
    setState(() {
      _loading[source] = false;
      _errors[source] = message ?? 'No se pudo completar la búsqueda.';
    });
  }

  Future<void> _retry(_SearchSource source) async {
    final query = _activeQuery;
    if (query.length < 2) return;
    _cancelTokens[source]?.cancel('Se reintentó la búsqueda.');
    final token = CancelToken();
    setState(() {
      _cancelTokens[source] = token;
      _errors[source] = null;
      _loading[source] = true;
    });
    switch (source) {
      case _SearchSource.users:
        await _searchUsers(query, token);
      case _SearchSource.posts:
        await _searchPosts(query, token);
      case _SearchSource.music:
        await _searchMusic(query, token);
    }
  }

  Future<void> _changePostFilter(String filter) async {
    if (filter == _postFilter) return;
    setState(() => _postFilter = filter);
    if (_activeQuery.length < 2) return;
    _cancelTokens[_SearchSource.posts]?.cancel('Cambió el filtro.');
    final token = CancelToken();
    setState(() {
      _cancelTokens[_SearchSource.posts] = token;
      _errors[_SearchSource.posts] = null;
      _loading[_SearchSource.posts] = true;
    });
    await _searchPosts(_activeQuery, token);
  }

  Future<void> _sendFriendRequest(SearchUser user) async {
    if (_sendingRequests.contains(user.id)) return;
    setState(() => _sendingRequests.add(user.id));
    try {
      final resp = await _apiClient.sendFriendRequest(user.id);
      final createdId = resp.data?['id_amistad']?.toString().trim();
      if (!mounted) return;
      setState(() {
        _users = _users
            .map(
              (result) => result.id == user.id
                  ? result.copyWith(
                      friendStatus: 'pending_sent',
                      friendshipId: createdId,
                    )
                  : result,
            )
            .toList();
        _sendingRequests.remove(user.id);
      });
      showMeloopToastPill(
        context,
        message: 'Solicitud enviada a ${user.name}',
        icon: Icons.person_add_alt_1_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _sendingRequests.remove(user.id));
      showMeloopToastPill(
        context,
        message: 'No se pudo enviar la solicitud: ${error.message}',
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _cancelFriendRequest(SearchUser user) async {
    final requestId = user.friendshipId;
    if (requestId == null ||
        requestId.isEmpty ||
        _sendingRequests.contains(user.id)) {
      return;
    }
    setState(() => _sendingRequests.add(user.id));
    try {
      await _apiClient.cancelFriendRequest(requestId);
      if (!mounted) return;
      setState(() {
        _users = _users
            .map(
              (result) => result.id == user.id
                  ? result.copyWith(
                      friendStatus: 'none',
                      clearFriendshipId: true,
                    )
                  : result,
            )
            .toList();
        _sendingRequests.remove(user.id);
      });
      showMeloopToastPill(
        context,
        message: 'Solicitud a ${user.name} cancelada',
        icon: Icons.undo_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _sendingRequests.remove(user.id));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  Future<void> _acceptFriendRequest(SearchUser user) async {
    final requestId = user.friendshipId;
    if (requestId == null ||
        requestId.isEmpty ||
        _sendingRequests.contains(user.id)) {
      return;
    }
    setState(() => _sendingRequests.add(user.id));
    try {
      await _apiClient.acceptFriendRequest(requestId);
      if (!mounted) return;
      setState(() {
        _users = _users
            .map(
              (result) => result.id == user.id
                  ? result.copyWith(friendStatus: 'friends')
                  : result,
            )
            .toList();
        _sendingRequests.remove(user.id);
      });
      showMeloopToastPill(
        context,
        message: 'Ahora tú y ${user.name} son amigos',
        icon: Icons.check_rounded,
      );
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _sendingRequests.remove(user.id));
      showMeloopToastPill(
        context,
        message: error.message,
        icon: Icons.error_outline_rounded,
      );
    }
  }

  void _openUserProfile(SearchUser user) {
    final desktopShell = DesktopShellScope.maybeOf(context);
    if (desktopShell != null) {
      desktopShell.openProfile(username: user.name, userId: user.id);
      return;
    }
    Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (_) => ProfileScreen(
          username: user.name,
          userId: user.id,
          apiClient: _apiClient,
        ),
      ),
    );
  }

  void _openMusicBrowser(String? query) {
    Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (_) => MusicSearchScreen(
          mode: MusicSearchMode.browse,
          initialQuery: query,
          apiClient: _apiClient,
        ),
      ),
    );
  }

  /// Abre la pestaña de "Amigos" con el nombre buscado para gestionar amistad
  /// o ver el detalle de ese usuario.
  void _openInFriendsTab(String? query) {
    final normalized = query?.trim();
    final desktopShell = DesktopShellScope.maybeOf(context);
    if (desktopShell != null) {
      desktopShell.openFriends(initialQuery: normalized);
      return;
    }
    final mobileShell =
        widget.mobileShellController ?? MobileShellScope.maybeOf(context);
    if (mobileShell != null) {
      Navigator.of(context).maybePop();
      mobileShell.openFriends(initialQuery: normalized);
      return;
    }
    Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (_) =>
            FriendsScreen(initialQuery: normalized, apiClient: _apiClient),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final isDesktop = MediaQuery.sizeOf(context).width > 900;
    final insideDesktopShell = DesktopShellScope.maybeOf(context) != null;

    return AnimatedBuilder(
      animation: MeloopThemeController.instance,
      builder: (context, _) => Scaffold(
        backgroundColor: Colors.transparent,
        appBar: insideDesktopShell ? null : _buildBrandedAppBar(isDesktop),
        body: SafeArea(
          top: false,
          child: isDesktop
              ? _buildDesktopLayout(insideDesktopShell: insideDesktopShell)
              : _buildCompactLayout(),
        ),
      ),
    );
  }

  // ---------------------------------------------------------------------------
  // ESCRITORIO WIDESCREEN: 2 hojas consistentes con Inicio / Amigos / Artistas
  // ---------------------------------------------------------------------------
  Widget _buildDesktopLayout({required bool insideDesktopShell}) {
    final gamification = GamificationDemoController.instance;
    final hasSubmittedQuery = _activeQuery.isNotEmpty;

    return Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 1460),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(28, 22, 28, 24),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Expanded(
                flex: 64,
                child: TapeCornerOverlay(
                  leftWidth: 148,
                  rightWidth: 132,
                  child: StackedPaperCard(
                    textureAsset: 'assets/textures/paper.png',
                    backAngleDegrees: -1.15,
                    padding: const EdgeInsets.fromLTRB(26, 22, 26, 18),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _buildDesktopLeftHeader(
                          hasSubmittedQuery: hasSubmittedQuery,
                        ),
                        if (hasSubmittedQuery &&
                            (_desktopLeftTab == _DesktopLeftTab.all ||
                                _desktopLeftTab == _DesktopLeftTab.posts)) ...[
                          const SizedBox(height: 12),
                          _buildPostFilterChips(),
                        ],
                        const SizedBox(height: 14),
                        Divider(height: 1, color: _themeCtrl.cardDividerColor),
                        const SizedBox(height: 10),
                        Expanded(
                          child: hasSubmittedQuery
                              ? _buildDesktopLeftContent()
                              : _buildRecentSearches(isDesktop: true),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              const SizedBox(width: 28),
              Expanded(
                flex: 36,
                child: AnimatedBuilder(
                  animation: gamification,
                  builder: (context, _) => Stack(
                    clipBehavior: Clip.none,
                    children: [
                      Positioned.fill(
                        child: StackedPaperCard(
                          textureAsset: 'assets/textures/paper.png',
                          tintColor: _softTint,
                          backAngleDegrees: 1.25,
                          padding: const EdgeInsets.fromLTRB(22, 26, 22, 18),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: [
                              _buildDesktopFriendsHeader(
                                hasSubmittedQuery: hasSubmittedQuery,
                              ),
                              const SizedBox(height: 12),
                              Divider(
                                height: 1,
                                color: _themeCtrl.cardDividerColor,
                              ),
                              const SizedBox(height: 10),
                              Expanded(
                                child: hasSubmittedQuery
                                    ? _buildUsersList(isDesktop: true)
                                    : _buildFriendsIdleCard(),
                              ),
                            ],
                          ),
                        ),
                      ),
                      Positioned(
                        top: -18,
                        left: 0,
                        right: 0,
                        child: Center(
                          child: CustomizablePin(
                            color: gamification.activePinColor,
                            size: 46,
                          ),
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
  }

  Widget _buildDesktopLeftHeader({required bool hasSubmittedQuery}) {
    final postsCount = _posts.length;
    final musicCount = _tracks.length;
    final typed = _queryController.text.trim();

    return Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Transform.rotate(
                angle: -0.025,
                alignment: Alignment.centerLeft,
                child: Text(
                  'Publicaciones y música',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: MeloopTypography.momoDisplay(
                    fontSize: 27,
                    color: _inkDark,
                    letterSpacing: -0.3,
                  ),
                ),
              ),
              const SizedBox(height: 2),
              Text(
                hasSubmittedQuery
                    ? 'Resultados para «$_activeQuery» · $postsCount publicaciones · $musicCount canciones'
                    : _showMinLengthHint
                    ? 'Escribe al menos 2 caracteres y presiona Enter para buscar'
                    : typed.length >= 2
                    ? 'Presiona Enter para buscar «$typed»'
                    : 'Búsqueda rápida · Escribe y presiona Enter para buscar',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: MeloopTypography.lexend(
                  fontSize: 12.5,
                  color: _showMinLengthHint
                      ? const Color(0xFFB4690E)
                      : _inkMuted,
                ),
              ),
            ],
          ),
        ),
        const SizedBox(width: 14),
        MeloopPillTabs<_DesktopLeftTab>(
          items: const [
            MeloopPillItem(value: _DesktopLeftTab.all, label: 'Todo'),
            MeloopPillItem(
              value: _DesktopLeftTab.posts,
              label: 'Publicaciones',
            ),
            MeloopPillItem(value: _DesktopLeftTab.music, label: 'Música'),
          ],
          selectedValue: _desktopLeftTab,
          onSelected: (tab) => setState(() => _desktopLeftTab = tab),
          height: 40,
          padding: 3.5,
          fontSize: 12.5,
          horizontalItemPadding: 14,
          fixedButtonWidth: 112,
          pillColor: _pillTrackColor,
        ),
      ],
    );
  }

  Widget _buildDesktopFriendsHeader({required bool hasSubmittedQuery}) {
    return Row(
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Amigos y personas',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: MeloopTypography.lexend(
                  fontSize: 19,
                  fontWeight: FontWeight.w700,
                  color: _inkDark,
                ),
              ),
              const SizedBox(height: 2),
              Text(
                hasSubmittedQuery
                    ? '${_users.length} perfiles encontrados'
                    : 'Toca un perfil para verlo en la pestaña Amigos',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: MeloopTypography.lexend(fontSize: 12, color: _inkMuted),
              ),
            ],
          ),
        ),
        TextButton(
          onPressed: () =>
              _openInFriendsTab(_activeQuery.isNotEmpty ? _activeQuery : null),
          style: TextButton.styleFrom(
            foregroundColor: _accentLink,
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                'Ir a Amigos',
                style: MeloopTypography.lexend(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(width: 4),
              const Icon(Icons.arrow_forward_rounded, size: 15),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildDesktopLeftContent() {
    switch (_desktopLeftTab) {
      case _DesktopLeftTab.posts:
        return _buildPostsList();
      case _DesktopLeftTab.music:
        return _buildMusicList();
      case _DesktopLeftTab.all:
        return ListView(
          padding: const EdgeInsets.only(top: 4, bottom: 20),
          children: [
            _buildCombinedSectionHeader(
              icon: Icons.album_rounded,
              title: 'Canciones y artistas',
              trailingLabel: 'Explorar música',
              onTrailingTap: () => _openMusicBrowser(_activeQuery),
            ),
            const SizedBox(height: 8),
            _buildInlineMusicSection(),
            const SizedBox(height: 20),
            _buildCombinedSectionHeader(
              icon: Icons.article_outlined,
              title: 'Publicaciones',
              subtitle: 'Puedes dar me gusta, comentar y leer aquí mismo',
            ),
            const SizedBox(height: 10),
            _buildInlinePostsSection(),
          ],
        );
    }
  }

  Widget _buildCombinedSectionHeader({
    required IconData icon,
    required String title,
    String? subtitle,
    String? trailingLabel,
    VoidCallback? onTrailingTap,
  }) {
    return Row(
      children: [
        Icon(icon, size: 18, color: _accentLink),
        const SizedBox(width: 8),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                style: MeloopTypography.lexend(
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                  color: _inkDark,
                ),
              ),
              if (subtitle != null)
                Text(
                  subtitle,
                  style: MeloopTypography.lexend(
                    fontSize: 11.5,
                    color: _inkMuted,
                  ),
                ),
            ],
          ),
        ),
        if (trailingLabel != null && onTrailingTap != null)
          TextButton(
            onPressed: onTrailingTap,
            style: TextButton.styleFrom(
              foregroundColor: _accentLink,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  trailingLabel,
                  style: MeloopTypography.lexend(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(width: 4),
                const Icon(Icons.arrow_forward_rounded, size: 14),
              ],
            ),
          ),
      ],
    );
  }

  Widget _buildInlineMusicSection() {
    final error = _errors[_SearchSource.music];
    if (_loading[_SearchSource.music] == true) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 20),
        child: Center(
          child: SizedBox(
            width: 24,
            height: 24,
            child: CircularProgressIndicator(
              strokeWidth: 2.4,
              color: _tealAccent,
            ),
          ),
        ),
      );
    }
    if (error != null) {
      return _buildCompactErrorBanner(
        message: error,
        onRetry: () => _retry(_SearchSource.music),
      );
    }
    if (_tracks.isEmpty) {
      return _buildCompactEmptyBanner(
        'No encontramos canciones para «$_activeQuery».',
        actionLabel: 'Explorar música',
        onAction: () => _openMusicBrowser(_activeQuery),
      );
    }
    final preview = _tracks.take(4).toList();
    return Column(
      children: [
        for (final track in preview)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: _buildMusicQuickCard(track),
          ),
      ],
    );
  }

  Widget _buildInlinePostsSection() {
    final error = _errors[_SearchSource.posts];
    if (_loading[_SearchSource.posts] == true) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 28),
        child: Center(child: CircularProgressIndicator(color: _tealAccent)),
      );
    }
    if (error != null) {
      return _buildCompactErrorBanner(
        message: error,
        onRetry: () => _retry(_SearchSource.posts),
      );
    }
    if (_posts.isEmpty) {
      return _buildCompactEmptyBanner(
        'Sin publicaciones para «$_activeQuery». Prueba cambiar el filtro.',
      );
    }
    return Column(
      children: [
        for (final post in _posts)
          Padding(
            padding: const EdgeInsets.only(bottom: 14),
            child: _buildInteractivePostCard(post),
          ),
      ],
    );
  }

  // ---------------------------------------------------------------------------
  // COMPACTO / ANDROID: hoja estilo papel sin alterar contratos de test
  // ---------------------------------------------------------------------------
  Widget _buildCompactLayout() {
    final hasSubmittedQuery = _activeQuery.isNotEmpty;

    return Center(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(14, 14, 14, 14),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 880),
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: _themeCtrl.isDarkCardStyle
                  ? const Color(0xFF131926)
                  : const Color(0xFFFAFBF9),
              border: Border.all(
                color: _themeCtrl.isDarkCardStyle
                    ? _themeCtrl.colorTheme.headerTop.withValues(alpha: 0.45)
                    : const Color(0xFFDCE7E5),
              ),
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.14),
                  blurRadius: 14,
                  offset: const Offset(0, 4),
                ),
              ],
            ),
            child: Column(
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 16, 16, 10),
                  child: _buildSearchInput(),
                ),
                if (_showMinLengthHint)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(20, 0, 20, 8),
                    child: Align(
                      alignment: Alignment.centerLeft,
                      child: Text(
                        'Escribe al menos 2 caracteres para buscar.',
                        style: MeloopTypography.lexend(
                          fontSize: 12,
                          color: const Color(0xFFB4690E),
                        ),
                      ),
                    ),
                  ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Center(
                    child: SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: MeloopPillTabs<_CompactSearchTab>(
                        items: const [
                          MeloopPillItem(
                            value: _CompactSearchTab.posts,
                            label: 'Publicaciones',
                          ),
                          MeloopPillItem(
                            value: _CompactSearchTab.music,
                            label: 'Música',
                          ),
                          MeloopPillItem(
                            value: _CompactSearchTab.users,
                            label: 'Usuarios',
                          ),
                        ],
                        selectedValue: _compactTab,
                        onSelected: (tab) => setState(() => _compactTab = tab),
                        height: 40,
                        padding: 3.5,
                        fontSize: 12.5,
                        horizontalItemPadding: 14,
                        fixedButtonWidth: 112,
                        pillColor: _pillTrackColor,
                      ),
                    ),
                  ),
                ),
                if (hasSubmittedQuery && _compactTab == _CompactSearchTab.posts)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 10, 16, 0),
                    child: _buildPostFilterChips(),
                  ),
                const SizedBox(height: 10),
                const Divider(height: 1, color: Color(0xFFE3ECEA)),
                Expanded(
                  child: hasSubmittedQuery
                      ? switch (_compactTab) {
                          _CompactSearchTab.posts => _buildPostsList(),
                          _CompactSearchTab.music => _buildMusicList(),
                          _CompactSearchTab.users => _buildUsersList(
                            isDesktop: false,
                          ),
                        }
                      : _buildRecentSearches(isDesktop: false),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  // ---------------------------------------------------------------------------
  // LISTAS DE RESULTADOS
  // ---------------------------------------------------------------------------
  Widget _buildPostsList() {
    final error = _errors[_SearchSource.posts];
    if (_loading[_SearchSource.posts] == true) {
      return Center(child: CircularProgressIndicator(color: _tealAccent));
    }
    if (error != null) {
      return Center(
        child: _StateCard(
          icon: Icons.cloud_off_rounded,
          title: 'No pudimos conectar',
          message: error,
          action: OutlinedButton.icon(
            onPressed: () => _retry(_SearchSource.posts),
            icon: const Icon(Icons.refresh),
            label: const Text('Reintentar'),
          ),
        ),
      );
    }
    if (_hasResults[_SearchSource.posts] != true) {
      return const _StateCard(
        icon: Icons.travel_explore_rounded,
        title: 'Todo empieza con una búsqueda',
        message: 'Encuentra personas, publicaciones y música en Meloop.',
      );
    }
    if (_posts.isEmpty) return _emptyResults();

    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 24),
      itemCount: _posts.length,
      itemBuilder: (context, index) => Padding(
        padding: const EdgeInsets.only(bottom: 14),
        child: _buildInteractivePostCard(_posts[index]),
      ),
    );
  }

  Widget _buildInteractivePostCard(SearchPost post) {
    final isDark = _themeCtrl.isDarkCardStyle;
    return Container(
      decoration: BoxDecoration(
        color: _themeCtrl.innerTileColor,
        border: Border.all(color: _themeCtrl.innerTileBorderColor),
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.05),
                  blurRadius: 8,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      padding: const EdgeInsets.all(14),
      child: PostCard(
        postData: post.cardData,
        tealAccent: _tealAccent,
        apiClient: _apiClient,
        compact: true,
      ),
    );
  }

  Widget _buildMusicList() {
    final error = _errors[_SearchSource.music];
    if (_loading[_SearchSource.music] == true) {
      return Center(child: CircularProgressIndicator(color: _tealAccent));
    }
    if (error != null) {
      return Center(
        child: _StateCard(
          icon: Icons.cloud_off_rounded,
          title: 'No pudimos conectar',
          message: error,
          action: OutlinedButton.icon(
            onPressed: () => _retry(_SearchSource.music),
            icon: const Icon(Icons.refresh),
            label: const Text('Reintentar'),
          ),
        ),
      );
    }
    if (_hasResults[_SearchSource.music] != true) {
      return const _StateCard(
        icon: Icons.music_note_rounded,
        title: 'Encuentra música al instante',
        message: 'Toca una canción para abrir su ficha musical.',
      );
    }
    if (_tracks.isEmpty) {
      return Center(
        child: _StateCard(
          icon: Icons.search_off_rounded,
          title: 'Sin resultados para «$_activeQuery»',
          message: 'Prueba buscarlo en el catálogo musical.',
          action: OutlinedButton.icon(
            onPressed: () => _openMusicBrowser(_activeQuery),
            icon: const Icon(Icons.graphic_eq_rounded, size: 18),
            label: const Text('Explorar música'),
          ),
        ),
      );
    }

    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 24),
      itemCount: _tracks.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) => _buildMusicQuickCard(_tracks[index]),
    );
  }

  Widget _buildMusicQuickCard(MusicTrack track) {
    final subtitleParts = <String>[
      if (track.artist.trim().isNotEmpty) track.artist.trim(),
      if (track.type.trim().isNotEmpty && track.type != 'track')
        track.type.trim(),
    ];
    return Material(
      color: _themeCtrl.innerTileColor,
      child: InkWell(
        onTap: () => Navigator.of(context).push<void>(
          MaterialPageRoute<void>(
            builder: (_) => MusicDetailScreen(
              type: track.type,
              spotifyId: track.id,
              apiClient: _apiClient,
            ),
          ),
        ),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            border: Border.all(color: _themeCtrl.innerTileBorderColor),
          ),
          child: Row(
            children: [
              if (track.artworkUrl != null && track.artworkUrl!.isNotEmpty)
                ClipRRect(
                  borderRadius: BorderRadius.circular(2),
                  child: Image.network(
                    track.artworkUrl!,
                    width: 46,
                    height: 46,
                    fit: BoxFit.cover,
                    errorBuilder: (_, _, _) => MeloopImagePlaceholder(
                      width: 46,
                      height: 46,
                      iconSize: 20,
                      borderColor: null,
                      backgroundColor: _themeCtrl.placeholderBgColor,
                      iconColor: _themeCtrl.placeholderIconColor,
                    ),
                  ),
                )
              else
                MeloopImagePlaceholder(
                  width: 46,
                  height: 46,
                  iconSize: 20,
                  borderColor: null,
                  backgroundColor: _themeCtrl.placeholderBgColor,
                  iconColor: _themeCtrl.placeholderIconColor,
                ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      track.title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: MeloopTypography.lexend(
                        fontSize: 14,
                        fontWeight: FontWeight.w700,
                        color: _inkDark,
                      ),
                    ),
                    if (subtitleParts.isNotEmpty) ...[
                      const SizedBox(height: 2),
                      Text(
                        subtitleParts.join(' · '),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: 12,
                          color: _inkMuted,
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: 10),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
                decoration: BoxDecoration(
                  color: _themeCtrl.softBadgeBgColor,
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      'Ver en música',
                      style: MeloopTypography.lexend(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                        color: _themeCtrl.softBadgeFgColor,
                      ),
                    ),
                    const SizedBox(width: 3),
                    Icon(
                      Icons.arrow_forward_rounded,
                      size: 13,
                      color: _themeCtrl.softBadgeFgColor,
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildUsersList({required bool isDesktop}) {
    final error = _errors[_SearchSource.users];
    if (_loading[_SearchSource.users] == true) {
      return Center(child: CircularProgressIndicator(color: _tealAccent));
    }
    if (error != null) {
      return Center(
        child: _StateCard(
          icon: Icons.cloud_off_rounded,
          title: 'No pudimos conectar',
          message: error,
          action: OutlinedButton.icon(
            onPressed: () => _retry(_SearchSource.users),
            icon: const Icon(Icons.refresh),
            label: const Text('Reintentar'),
          ),
        ),
      );
    }
    if (_hasResults[_SearchSource.users] != true) {
      return _buildFriendsIdleCard();
    }
    if (_users.isEmpty) {
      return Center(
        child: _StateCard(
          icon: Icons.person_search_rounded,
          title: 'Sin personas para «$_activeQuery»',
          message: 'Explora sugerencias y solicitudes en la pestaña Amigos.',
          action: OutlinedButton.icon(
            onPressed: () => _openInFriendsTab(_activeQuery),
            icon: const Icon(Icons.people_outline_rounded, size: 18),
            label: const Text('Ir a Amigos'),
          ),
        ),
      );
    }

    return ListView.separated(
      padding: EdgeInsets.fromLTRB(
        isDesktop ? 0 : 12,
        8,
        isDesktop ? 0 : 12,
        24,
      ),
      itemCount: _users.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) => _buildUserCard(_users[index]),
    );
  }

  Widget _buildUserCard(SearchUser user) {
    final status = user.friendStatus.toLowerCase();
    final currentUserId =
        _apiClient.currentUserId ?? AuthSession.shared.user?.id;
    final isSelf = currentUserId != null && user.id == currentUserId;
    final isFriend = status == 'friends' || status == 'accepted';
    final isPendingSent =
        status == 'pending_sent' ||
        status == 'pending' ||
        status == 'pendiente';
    final isPendingReceived = status == 'pending_received';
    final canCancel =
        isPendingSent &&
        user.friendshipId != null &&
        user.friendshipId!.isNotEmpty;
    final canAccept =
        isPendingReceived &&
        user.friendshipId != null &&
        user.friendshipId!.isNotEmpty;
    final isSending = _sendingRequests.contains(user.id);

    VoidCallback? actionHandler;
    String actionLabel;
    if (isFriend) {
      actionLabel = 'Amigos';
      actionHandler = null;
    } else if (canCancel) {
      actionLabel = 'Cancelar';
      actionHandler = () => _cancelFriendRequest(user);
    } else if (isPendingSent) {
      actionLabel = 'Pendiente';
      actionHandler = null;
    } else if (canAccept) {
      actionLabel = 'Aceptar';
      actionHandler = () => _acceptFriendRequest(user);
    } else if (isPendingReceived) {
      actionLabel = 'Ver solicitud';
      actionHandler = () => _openUserProfile(user);
    } else {
      actionLabel = 'Agregar';
      actionHandler = () => _sendFriendRequest(user);
    }

    final isMutedButton = isFriend || isPendingSent;

    return Material(
      color: _themeCtrl.innerTileColor,
      child: InkWell(
        onTap: () => _openUserProfile(user),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            border: Border.all(color: _themeCtrl.innerTileBorderColor),
          ),
          child: Row(
            children: [
              if (user.avatarUrl != null &&
                  user.avatarUrl!.isNotEmpty &&
                  (user.avatarUrl!.startsWith('http://') ||
                      user.avatarUrl!.startsWith('https://')))
                Container(
                  width: 44,
                  height: 44,
                  decoration: BoxDecoration(
                    border: Border.all(
                      color: _themeCtrl.placeholderBorderColor,
                    ),
                  ),
                  child: Image.network(
                    user.avatarUrl!,
                    fit: BoxFit.cover,
                    errorBuilder: (_, _, _) => MeloopImagePlaceholder(
                      width: 44,
                      height: 44,
                      iconSize: 20,
                      backgroundColor: _themeCtrl.placeholderBgColor,
                      iconColor: _themeCtrl.placeholderIconColor,
                      borderColor: _themeCtrl.placeholderBorderColor,
                    ),
                  ),
                )
              else
                MeloopImagePlaceholder(
                  width: 44,
                  height: 44,
                  iconSize: 20,
                  backgroundColor: _themeCtrl.placeholderBgColor,
                  iconColor: _themeCtrl.placeholderIconColor,
                  borderColor: _themeCtrl.placeholderBorderColor,
                ),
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
                        fontSize: 14.5,
                        fontWeight: FontWeight.w700,
                        color: _inkDark,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Row(
                      children: [
                        const Icon(
                          Icons.stars_rounded,
                          size: 14,
                          color: Color(0xFFD49D26),
                        ),
                        const SizedBox(width: 4),
                        Flexible(
                          child: Text(
                            'Nivel ${user.level > 0 ? user.level : 1}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: 12,
                              color: _inkMuted,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              if (!isSelf) ...[
                const SizedBox(width: 8),
                OutlinedButton(
                  style: OutlinedButton.styleFrom(
                    foregroundColor: isMutedButton
                        ? _inkMuted
                        : _themeCtrl.softBadgeFgColor,
                    backgroundColor: isMutedButton
                        ? _themeCtrl.inputFillColor
                        : _themeCtrl.softBadgeBgColor,
                    side: BorderSide(
                      color: isMutedButton
                          ? _themeCtrl.inputBorderColor
                          : (_themeCtrl.isDarkCardStyle
                                ? _themeCtrl.colorTheme.headerTop.withValues(
                                    alpha: 0.45,
                                  )
                                : _gridBorder),
                    ),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(18),
                    ),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 6,
                    ),
                    minimumSize: const Size(86, 34),
                  ),
                  onPressed: isSending ? null : actionHandler,
                  child: isSending
                      ? const SizedBox(
                          width: 15,
                          height: 15,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : Text(
                          actionLabel,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.lexend(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildFriendsIdleCard() {
    return Center(
      child: _StateCard(
        icon: Icons.people_alt_outlined,
        title: 'Busca amigos rápidamente',
        message: 'Escribe un nombre para encontrar personas o abre tu red completa en Amigos.',
        action: OutlinedButton.icon(
          onPressed: () => _openInFriendsTab(null),
          icon: const Icon(Icons.arrow_forward_rounded, size: 16),
          label: const Text('Explorar Amigos'),
        ),
      ),
    );
  }

  Widget _emptyResults() => Center(
    child: _StateCard(
      icon: Icons.search_off_rounded,
      title: 'Sin resultados para «$_activeQuery»',
      message: 'Prueba con otras palabras o cambia el filtro de búsqueda.',
    ),
  );

  Widget _buildCompactErrorBanner({
    required String message,
    required VoidCallback onRetry,
  }) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: const Color(0xFFFFF8EE),
        border: Border.all(color: const Color(0xFFF3DEC0)),
      ),
      child: Row(
        children: [
          const Icon(
            Icons.cloud_off_rounded,
            size: 18,
            color: Color(0xFFB4690E),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              message,
              style: MeloopTypography.lexend(
                fontSize: 12.5,
                color: const Color(0xFF6B4210),
              ),
            ),
          ),
          TextButton(onPressed: onRetry, child: const Text('Reintentar')),
        ],
      ),
    );
  }

  Widget _buildCompactEmptyBanner(
    String message, {
    String? actionLabel,
    VoidCallback? onAction,
  }) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      decoration: BoxDecoration(
        color: _themeCtrl.innerTileColor,
        border: Border.all(color: _themeCtrl.innerTileBorderColor),
      ),
      child: Row(
        children: [
          Icon(Icons.search_off_rounded, size: 18, color: _inkMuted),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              message,
              style: MeloopTypography.lexend(fontSize: 12.5, color: _inkMuted),
            ),
          ),
          if (actionLabel != null && onAction != null)
            TextButton(onPressed: onAction, child: Text(actionLabel)),
        ],
      ),
    );
  }

  Widget _buildRecentSearches({required bool isDesktop}) {
    if (_recentSearches.isEmpty) {
      return const _StateCard(
        icon: Icons.manage_search_rounded,
        title: '¿Qué tienes en mente?',
        message: 'Tus búsquedas recientes aparecerán aquí.',
      );
    }

    return ListView(
      padding: EdgeInsets.fromLTRB(
        isDesktop ? 0 : 16,
        8,
        isDesktop ? 0 : 16,
        20,
      ),
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(2, 4, 2, 10),
          child: Row(
            children: [
              Icon(Icons.history_rounded, size: 18, color: _accentLink),
              const SizedBox(width: 8),
              Text(
                'Búsquedas recientes',
                style: MeloopTypography.lexend(
                  color: _inkDark,
                  fontSize: 14.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const Spacer(),
              Text(
                '${_recentSearches.length}/5',
                style: MeloopTypography.lexend(color: _inkMuted, fontSize: 12),
              ),
            ],
          ),
        ),
        for (final query in _recentSearches)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Material(
              color: _themeCtrl.innerTileColor,
              shape: RoundedRectangleBorder(
                side: BorderSide(color: _themeCtrl.innerTileBorderColor),
              ),
              child: ListTile(
                dense: true,
                leading: Icon(
                  Icons.history_rounded,
                  size: 18,
                  color: _inkMuted,
                ),
                title: Text(
                  query,
                  style: MeloopTypography.lexend(
                    color: _inkDark,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                onTap: () => _applyRecentQuery(query),
                trailing: IconButton(
                  tooltip: 'Quitar búsqueda reciente',
                  icon: const Icon(Icons.close, size: 17),
                  color: _inkMuted,
                  onPressed: () =>
                      setState(() => _recentSearches.remove(query)),
                ),
              ),
            ),
          ),
      ],
    );
  }

  Widget _buildPostFilterChips() {
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Row(
        children: [
          Text(
            'Filtrar blogs:',
            style: MeloopTypography.lexend(
              fontSize: 12,
              fontWeight: FontWeight.w600,
              color: _inkMuted,
            ),
          ),
          const SizedBox(width: 8),
          for (final entry in _filters.entries) ...[
            Padding(
              padding: const EdgeInsets.only(right: 6),
              child: ChoiceChip(
                label: Text(
                  entry.key,
                  style: MeloopTypography.lexend(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                    color: _postFilter == entry.value ? Colors.white : _inkDark,
                  ),
                ),
                selected: _postFilter == entry.value,
                selectedColor: _tealAccent,
                backgroundColor: _themeCtrl.inputFillColor,
                showCheckmark: false,
                side: BorderSide(
                  color: _postFilter == entry.value
                      ? _tealAccent
                      : _themeCtrl.inputBorderColor,
                ),
                visualDensity: VisualDensity.compact,
                onSelected: (_) => _changePostFilter(entry.value),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildSearchInput() {
    return Row(
      children: [
        Expanded(
          child: Container(
            decoration: BoxDecoration(
              color: _themeCtrl.inputFillColor,
              borderRadius: BorderRadius.circular(24),
              border: Border.all(color: _themeCtrl.inputBorderColor),
            ),
            child: TextField(
              controller: _queryController,
              textInputAction: TextInputAction.search,
              onSubmitted: _submitSearch,
              style: MeloopTypography.lexend(fontSize: 14, color: _inkDark),
              decoration: InputDecoration(
                hintText: 'Publicaciones, canciones o amigos…',
                hintStyle: MeloopTypography.lexend(
                  color: _inkMuted,
                  fontSize: 13.5,
                ),
                prefixIcon: Icon(
                  Icons.search_rounded,
                  color: _accentLink,
                  size: 20,
                ),
                suffixIcon: _queryController.text.isEmpty
                    ? null
                    : IconButton(
                        tooltip: 'Limpiar búsqueda',
                        icon: const Icon(Icons.close_rounded, size: 19),
                        color: _inkMuted,
                        onPressed: () => _queryController.clear(),
                      ),
                border: InputBorder.none,
                contentPadding: const EdgeInsets.symmetric(
                  horizontal: 14,
                  vertical: 12,
                ),
              ),
            ),
          ),
        ),
        const SizedBox(width: 8),
        FilledButton(
          onPressed: _submitSearch,
          style: FilledButton.styleFrom(
            backgroundColor: _tealAccent,
            foregroundColor: Colors.white,
            elevation: 0,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(22),
            ),
          ),
          child: Text(
            'Buscar',
            style: MeloopTypography.lexend(
              fontSize: 13,
              fontWeight: FontWeight.w600,
              color: Colors.white,
            ),
          ),
        ),
      ],
    );
  }

  PreferredSizeWidget _buildBrandedAppBar(bool isDesktop) {
    if (isDesktop) {
      return PreferredSize(
        preferredSize: const Size.fromHeight(84),
        child: DesktopAppHeader(
          activeSection: DesktopNavigationSection.none,
          onHomeTap: () => navigateToDesktopHome(context),
          onFriendsTap: () =>
              navigateToDesktopSection(context, (_) => const FriendsScreen()),
          onArtistsTap: () => navigateToDesktopSection(
            context,
            (_) => const ArtistsAndSongsScreen(),
          ),
          onProfileTap: () => navigateToDesktopSection(
            context,
            (_) => ProfileScreen(apiClient: _apiClient),
          ),
          searchOpen: true,
          searchController: _queryController,
          onSearchSubmitted: _submitSearch,
          onSearchBack: () => navigateToDesktopHome(context),
        ),
      );
    }

    if (Theme.of(context).platform == TargetPlatform.android) {
      final topInset = MediaQuery.viewPaddingOf(context).top;
      return PreferredSize(
        preferredSize: Size.fromHeight(55 + topInset),
        child: Container(
          color: _tealAccent,
          child: SafeArea(
            bottom: false,
            child: Container(
              height: 55,
              color: _tealAccent,
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: Row(
                children: [
                  IconButton(
                    tooltip: 'Volver',
                    onPressed: () => Navigator.maybePop(context),
                    icon: const Icon(Icons.arrow_back, color: Colors.white),
                  ),
                  const Expanded(
                    child: Center(
                      child: MeloopLogoSticker(height: 24, whiteOnly: true),
                    ),
                  ),
                  const SizedBox(width: 48),
                ],
              ),
            ),
          ),
        ),
      );
    }

    return PreferredSize(
      preferredSize: const Size.fromHeight(55),
      child: Container(
        height: 55,
        color: _tealAccent,
        padding: const EdgeInsets.symmetric(horizontal: 20),
        child: Row(
          children: [
            IconButton(
              tooltip: 'Volver',
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(),
              onPressed: () => Navigator.maybePop(context),
              icon: const Icon(
                Icons.arrow_back_rounded,
                color: Colors.white,
                size: 20,
              ),
            ),
            const SizedBox(width: 16),
            const MeloopLogoSticker(height: 24, whiteOnly: true),
            const SizedBox(width: 18),
            Text(
              'Búsqueda rápida',
              style: MeloopTypography.lexend(
                color: Colors.white,
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
              ),
            ),
            const Spacer(),
            const Icon(Icons.graphic_eq_rounded, color: Colors.white, size: 20),
          ],
        ),
      ),
    );
  }
}

class _StateCard extends StatelessWidget {
  final IconData icon;
  final String title;
  final String message;
  final Widget? action;

  const _StateCard({
    required this.icon,
    required this.title,
    required this.message,
    this.action,
  });

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Container(
          constraints: const BoxConstraints(maxWidth: 360),
          padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 18),
          decoration: BoxDecoration(
            color: themeCtrl.innerTileColor,
            border: Border.all(color: themeCtrl.innerTileBorderColor),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                height: 48,
                width: 48,
                decoration: BoxDecoration(
                  color: themeCtrl.softBadgeBgColor,
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Icon(icon, color: themeCtrl.softBadgeFgColor, size: 26),
              ),
              const SizedBox(height: 12),
              Text(
                title,
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardTitleColor,
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 5),
              Text(
                message,
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardMutedColor,
                  fontSize: 12.5,
                  height: 1.45,
                ),
              ),
              if (action != null) ...[const SizedBox(height: 12), action!],
            ],
          ),
        ),
      ),
    );
  }
}
