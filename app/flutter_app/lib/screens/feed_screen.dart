import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../config/api_config.dart';
import '../core/navigation/artists_and_songs_screen.dart';
import '../core/navigation/desktop_navigation_shell.dart';
import '../core/navigation/responsive_navigation_shell.dart';
import '../features/gamification/presentation/gamification_demo_controller.dart';
import '../features/moderation/data/moderation_models.dart';
import '../features/moderation/presentation/moderation_queue_screen.dart';
import '../features/posts/presentation/post_editor_dialog.dart';
import '../features/profile/presentation/profile_screen.dart';
import '../features/search/presentation/global_search_route.dart';
import '../services/api_client.dart';
import '../services/auth_session.dart';
import '../services/spotify_playback_controller.dart';
import '../theme/meloop_theme_controller.dart';
import '../theme/meloop_typography.dart';
import '../widgets/app_settings_menu.dart';
import '../widgets/desktop_app_header.dart';
import '../widgets/friends_sidebar.dart';
import '../widgets/meloop_pill_tabs.dart';
import '../widgets/meloop_toast_pill.dart';
import '../widgets/mobile_app_header.dart';
import '../widgets/paper/stacked_paper_card.dart';
import '../widgets/post_card.dart';
import '../widgets/states/empty_state.dart';
import '../widgets/states/error_state.dart';
import '../widgets/states/loading_state.dart';
import 'friends_screen.dart';

class FeedScreen extends StatefulWidget {
  final ApiClient? apiClient;
  final ModerationRole userRole;

  const FeedScreen({
    super.key,
    this.apiClient,
    this.userRole = ModerationRole.user,
  });

  @override
  State<FeedScreen> createState() => FeedScreenState();
}

class FeedScreenState extends State<FeedScreen> {
  static const int _pageSize = 5;

  Color get _tealAccent => MeloopThemeController.instance.primaryColor;

  late final ApiClient _apiClient;
  late final bool _ownsApiClient;
  final ScrollController _scrollController = ScrollController();
  final ScrollController _mobileNestedScrollController = ScrollController();
  final List<Map<String, dynamic>> _posts = [];

  bool _isInitialLoading = true;
  bool _isLoadingMore = false;
  bool _hasMore = true;
  String _selectedCategory = 'recent';
  int _requestGeneration = 0;
  int _currentPage = 1;
  bool _hasError = false;
  String? _feedError;
  int _errorCode = 0;

  List<OnlineFriendPreview> _sidebarFriends = const [];
  bool _isLoadingSidebarFriends = false;

  @override
  void initState() {
    super.initState();
    _apiClient = widget.apiClient ?? ApiClient();
    _ownsApiClient = widget.apiClient == null;

    _fetchInitialPosts();
    _loadSidebarFriends();
    unawaited(GamificationDemoController.instance.syncFromBackend(_apiClient));
    _scrollController.addListener(_handleInfiniteScroll);
  }

  Future<void> _loadSidebarFriends() async {
    if (mounted) setState(() => _isLoadingSidebarFriends = true);
    try {
      final response = await _apiClient.getSocialFriends(limit: 10);
      if (!mounted) return;
      final friends = response.data ?? const [];
      setState(() {
        _sidebarFriends = friends
            .map(
              (f) => OnlineFriendPreview(
                userId: f.userId,
                username: f.username,
                subtitle: 'Amigo en Meloop',
                avatarUrl: f.avatarUrl,
              ),
            )
            .toList();
        _isLoadingSidebarFriends = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() => _isLoadingSidebarFriends = false);
    }
  }

  void _handleInfiniteScroll() {
    if (_scrollController.hasClients &&
        _scrollController.position.pixels >=
            _scrollController.position.maxScrollExtent - 280) {
      _maybeLoadMorePosts();
    }
  }

  void _maybeLoadMorePosts() {
    if (!_isInitialLoading && !_isLoadingMore && _hasMore && !_hasError) {
      _fetchMorePosts();
    }
  }

  bool _handleMobileScrollNotification(ScrollNotification notification) {
    if (notification.metrics.axis == Axis.vertical &&
        notification.metrics.maxScrollExtent > 0 &&
        notification.metrics.pixels >=
            notification.metrics.maxScrollExtent - 280) {
      _maybeLoadMorePosts();
    }
    return false;
  }

  @override
  void dispose() {
    _scrollController.removeListener(_handleInfiniteScroll);
    _scrollController.dispose();
    _mobileNestedScrollController.dispose();
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  Future<void> _fetchInitialPosts({String? category}) async {
    if (category != null) _selectedCategory = category;
    final requestGeneration = ++_requestGeneration;
    setState(() {
      _isInitialLoading = true;
      _isLoadingMore = false;
      _hasError = false;
      _feedError = null;
      _hasMore = true;
    });

    try {
      final response = await _apiClient.getFeedPage(
        category: _selectedCategory,
        page: 1,
        pageSize: _pageSize,
      );
      final page = response.data;
      if (page == null) {
        throw const ApiException(message: 'El API no devolvió publicaciones.');
      }
      if (!mounted || requestGeneration != _requestGeneration) return;
      setState(() {
        _posts
          ..clear()
          ..addAll(page.items.map((post) => post.toPostCardData()));
        _isInitialLoading = false;
        _currentPage = page.page;
        _hasMore = page.hasMore;
      });
      if (_scrollController.hasClients) {
        _scrollController.jumpTo(0);
      }
      if (_mobileNestedScrollController.hasClients) {
        _mobileNestedScrollController.jumpTo(0);
      }
    } on ApiException catch (error) {
      if (!mounted || requestGeneration != _requestGeneration) return;
      setState(() {
        _isInitialLoading = false;
        _hasError = true;
        _errorCode = error.statusCode ?? 0;
        _feedError = error.message;
      });
    }
  }

  Future<void> _fetchMorePosts() async {
    if (_isLoadingMore || !_hasMore || _isInitialLoading) return;
    final requestGeneration = _requestGeneration;
    setState(() => _isLoadingMore = true);

    try {
      final response = await _apiClient.getFeedPage(
        category: _selectedCategory,
        page: _currentPage + 1,
        pageSize: _pageSize,
      );
      final page = response.data;
      if (page == null) {
        throw const ApiException(message: 'El API no devolvió publicaciones.');
      }
      if (!mounted || requestGeneration != _requestGeneration) return;
      setState(() {
        _posts.addAll(page.items.map((post) => post.toPostCardData()));
        _currentPage = page.page;
        _hasMore = page.hasMore;
        _isLoadingMore = false;
      });
    } on ApiException catch (error) {
      if (!mounted || requestGeneration != _requestGeneration) return;
      setState(() => _isLoadingMore = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            'No se pudieron cargar más publicaciones: ${error.message}',
          ),
        ),
      );
    }
  }

  Future<void> _createPost() async {
    final result = await showDialog<PostEditorResult>(
      context: context,
      builder: (context) =>
          PostEditorDialog(tealAccent: _tealAccent, apiClient: _apiClient),
    );
    if (!mounted || result == null) return;

    final post = result.publishedPost ?? const <String, dynamic>{};
    final serverImages = post['images'];
    final firstServerImage = serverImages is List && serverImages.isNotEmpty
        ? serverImages.first
        : null;
    final firstServerImageUrl = firstServerImage is String
        ? firstServerImage
        : firstServerImage is Map<String, dynamic>
        ? firstServerImage['url'] as String?
        : null;
    setState(() {
      _posts.insert(0, {
        "id": post['id'] ?? DateTime.now().microsecondsSinceEpoch,
        "user":
            post['user'] ??
            post['username'] ??
            AuthSession.shared.user?.username ??
            "Tú",
        "user_id": post['user_id'],
        "time": "Hace un momento",
        "content": post['content'] ?? result.content,
        "image_bytes": result.imageBytes,
        "image_name": result.imageName,
        "image_url": post['image_url'] ?? firstServerImageUrl,
        "images": serverImages ?? result.images,
        "song": post['song_title'] ?? result.songTitle,
        "artist": post['artist_name'] ?? result.artistName,
        "song_id": post['song_id'] ?? post['spotify_track_id'] ?? result.songId,
        "audio_url": post['audio_url'],
        "audio_bytes": result.audioBytes,
        "audio_name": result.audioName,
        "likes": 0,
        "comments": 0,
        "isAuthor": true,
        "isEdited": false,
        "within24Hours": true,
      });
    });

    showMeloopToastPill(
      context,
      message: 'Blog publicado',
      xpAwarded: result.xpAwarded,
    );
  }

  Future<void> createPost() => _createPost();

  void _openModerationQueue() {
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ModerationQueueScreen(role: widget.userRole),
      ),
    );
  }

  void _openOwnProfile() {
    final shell = DesktopShellScope.maybeOf(context);
    if (shell != null) {
      shell.openProfile();
      return;
    }
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ProfileScreen(apiClient: _apiClient),
      ),
    );
  }

  void _openArtistsSection() {
    final shell = DesktopShellScope.maybeOf(context);
    if (shell != null) {
      shell.openArtists();
      return;
    }
    navigateToDesktopSection(context, (_) => const ArtistsAndSongsScreen());
  }

  void _openFriendsSection() {
    final shell = DesktopShellScope.maybeOf(context);
    if (shell != null) {
      shell.openFriends();
      return;
    }
    navigateToDesktopSection(
      context,
      (_) => FriendsScreen(apiClient: _apiClient),
    );
  }

  void _openUserProfile(String username, String? userId) {
    final shell = DesktopShellScope.maybeOf(context);
    if (shell != null) {
      shell.openProfile(username: username, userId: userId);
      return;
    }
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ProfileScreen(
          username: username,
          userId: userId,
          apiClient: _apiClient,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final double screenWidth = MediaQuery.sizeOf(context).width;
    final bool isDesktop = screenWidth > 900;
    final bool insideDesktopShell = DesktopShellScope.maybeOf(context) != null;
    final bool insideMobileShell = MobileShellScope.maybeOf(context) != null;

    return AnimatedBuilder(
      animation: MeloopThemeController.instance,
      builder: (context, _) => Scaffold(
        backgroundColor: Colors.transparent,
        body: Column(
          children: [
            if (!insideDesktopShell && !insideMobileShell)
              _buildTopBar(isDesktop),
            Expanded(
              child: isDesktop ? _buildDesktopLayout() : _buildMobileLayout(),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildTopBar(bool isDesktop) {
    final canModerate = widget.userRole != ModerationRole.user;
    if (isDesktop) {
      return DesktopAppHeader(
        activeSection: DesktopNavigationSection.home,
        onHomeTap: () {},
        onFriendsTap: () => navigateToDesktopSection(
          context,
          (_) => FriendsScreen(apiClient: _apiClient),
        ),
        onArtistsTap: _openArtistsSection,
        onProfileTap: _openOwnProfile,
        onModerationTap: canModerate ? _openModerationQueue : null,
        onSearchTap: () => openGlobalSearch(context, apiClient: _apiClient),
        apiClient: _apiClient,
      );
    }

    if (defaultTargetPlatform == TargetPlatform.android) {
      return MobileAppHeader(
        onSearchTap: () => openGlobalSearch(context, apiClient: _apiClient),
        onModerationTap: canModerate ? _openModerationQueue : null,
        apiClient: _apiClient,
      );
    }

    return Container(
      height: 55,
      color: _tealAccent,
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Image.asset(
            'assets/imagenes/meloop.png',
            height: 24,
            fit: BoxFit.contain,
          ),
          Row(
            children: [
              IconButton(
                tooltip: 'Búsqueda global',
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(),
                icon: const Icon(Icons.search, color: Colors.white, size: 20),
                onPressed: () => openGlobalSearch(context),
              ),
              const SizedBox(width: 16),
              AppSettingsMenu(apiClient: _apiClient),
              const SizedBox(width: 16),
              const Icon(Icons.notifications, color: Colors.white, size: 20),
              const SizedBox(width: 16),
              InkWell(
                onTap: _openOwnProfile,
                child: const CircleAvatar(
                  radius: 14,
                  backgroundColor: Colors.white,
                  child: Icon(Icons.person, color: Color(0xFF1ABC9C), size: 18),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildDesktopLayout() {
    return LayoutBuilder(
      builder: (context, constraints) {
        final bool showRightSidebar = constraints.maxWidth >= 1220;
        final double horizontalPadding = (constraints.maxWidth * 0.022).clamp(
          20.0,
          42.0,
        );
        final double contentWidth = math.min(
          constraints.maxWidth - horizontalPadding * 2,
          1840.0,
        );
        // Ancho simétrico en ambos paneles laterales para mantener el Feed
        // centrado debajo de la barra de navegación y con un ancho cómodo de
        // lectura en pantallas 1080p.
        final double sidebarWidth = showRightSidebar
            ? (contentWidth * 0.19).clamp(250.0, 345.0)
            : (contentWidth * 0.24).clamp(270.0, 360.0);
        final double columnGap = showRightSidebar
            ? (contentWidth * 0.022).clamp(22.0, 40.0)
            : (contentWidth * 0.03).clamp(26.0, 48.0);

        final noScrollbarBehavior = ScrollConfiguration.of(context)
            .copyWith(scrollbars: false);

        return Center(
          child: SizedBox(
            width: contentWidth,
            child: Padding(
              padding: const EdgeInsets.only(top: 34, bottom: 20),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  SizedBox(
                    width: sidebarWidth,
                    child: ScrollConfiguration(
                      behavior: noScrollbarBehavior,
                      child: SingleChildScrollView(
                        clipBehavior: Clip.none,
                        padding: const EdgeInsets.only(top: 14, bottom: 16),
                        child: AnimatedBuilder(
                          animation: SpotifyPlaybackController.shared,
                          builder: (context, _) {
                            final spotify = SpotifyPlaybackController.shared;
                            final activeTrack = spotify.isListening
                                ? spotify.currentTrack
                                : null;
                            return Column(
                              children: [
                                _buildPolaroidProfile(),
                                const SizedBox(height: 22),
                                // TODO(spotify-integration): Solo se muestra cuando
                                // `SpotifyPlaybackController.shared.isListening` es true
                                // (ver `lib/services/spotify_playback_controller.dart`).
                                if (activeTrack != null) ...[
                                  _buildListeningTo(activeTrack),
                                  const SizedBox(height: 22),
                                ],
                                _buildLevelCard(),
                                const SizedBox(height: 22),
                                _buildSuggestions(),
                              ],
                            );
                          },
                        ),
                      ),
                    ),
                  ),
                  SizedBox(width: columnGap),
                  Expanded(child: _buildFeedPaper()),
                  if (showRightSidebar) ...[
                    SizedBox(width: columnGap),
                    SizedBox(
                      width: sidebarWidth,
                      child: ScrollConfiguration(
                        behavior: noScrollbarBehavior,
                        child: SingleChildScrollView(
                          clipBehavior: Clip.none,
                          padding: const EdgeInsets.only(top: 2, bottom: 16),
                          child: DesktopFriendsSidebar(
                            onlineFriends: _sidebarFriends,
                            isLoadingFriends: _isLoadingSidebarFriends,
                            onRetryFriends: _loadSidebarFriends,
                            onSeeMoreOnlineTap: _openFriendsSection,
                            onSeeMoreRecommendedTap: _openFriendsSection,
                            onProfileTap: _openUserProfile,
                          ),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildMobileLayout() {
    final username = AuthSession.shared.user?.username ?? 'Nombre.de.usuario';
    final gamification = GamificationDemoController.instance;
    final spotify = SpotifyPlaybackController.shared;
    const collapseTravel =
        _MobileFeedCollapsibleHeader.expandedHeight -
        _MobileFeedCollapsibleHeader.collapsedHeight;

    return AnimatedBuilder(
      animation: Listenable.merge([gamification, spotify]),
      builder: (context, _) {
        final activeSpotifyTrack = spotify.isListening
            ? spotify.currentTrack
            : null;
        return Stack(
          children: [
            Positioned.fill(
              child: NestedScrollView(
                controller: _mobileNestedScrollController,
                headerSliverBuilder: (context, innerBoxIsScrolled) => const [
                  SliverToBoxAdapter(child: SizedBox(height: collapseTravel)),
                ],
                body: Padding(
                  padding: const EdgeInsets.fromLTRB(
                    10,
                    _MobileFeedCollapsibleHeader.collapsedHeight + 4,
                    10,
                    0,
                  ),
                  child: _buildFeedPaper(isMobile: true),
                ),
              ),
            ),
            Positioned(
              top: 0,
              left: 0,
              right: 0,
              child: AnimatedBuilder(
                animation: _mobileNestedScrollController,
                builder: (context, _) {
                  final offset = _mobileNestedScrollController.hasClients
                      ? _mobileNestedScrollController.offset.clamp(
                          0.0,
                          collapseTravel,
                        )
                      : 0.0;
                  return _MobileFeedCollapsibleHeader(
                    shrinkOffset: offset,
                    username: username,
                    level: gamification.level,
                    xp: gamification.xp,
                    xpNeeded: gamification.experienceNeeded,
                    levelLabel: _levelRankLabel(gamification.level),
                    activePinColor: gamification.activePinColor,
                    activeSpotifyTrack: activeSpotifyTrack,
                    onProfileTap: _openOwnProfile,
                  );
                },
              ),
            ),
          ],
        );
      },
    );
  }

  Widget _buildPolaroidProfile({double? compactPhotoHeight}) {
    final username = AuthSession.shared.user?.username ?? 'Nombre.de.usuario';
    final gamification = GamificationDemoController.instance;
    final themeCtrl = MeloopThemeController.instance;

    return AnimatedBuilder(
      animation: gamification,
      builder: (context, _) {
        return GestureDetector(
          onTap: _openOwnProfile,
          child: MouseRegion(
            cursor: SystemMouseCursors.click,
            child: Stack(
              alignment: Alignment.topCenter,
              clipBehavior: Clip.none,
              children: [
                StackedPaperCard(
                  textureAsset: 'assets/textures/photopaper.png',
                  padding: const EdgeInsets.fromLTRB(20, 26, 20, 22),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (compactPhotoHeight != null)
                        SizedBox(
                          height: compactPhotoHeight,
                          width: double.infinity,
                          child: MeloopImagePlaceholder(
                            iconSize: 42,
                            backgroundColor: themeCtrl.placeholderBgColor,
                            iconColor: themeCtrl.placeholderIconColor,
                            borderColor: themeCtrl.placeholderBorderColor,
                          ),
                        )
                      else
                        AspectRatio(
                          aspectRatio: 1.0,
                          child: MeloopImagePlaceholder(
                            iconSize: 48,
                            backgroundColor: themeCtrl.placeholderBgColor,
                            iconColor: themeCtrl.placeholderIconColor,
                            borderColor: themeCtrl.placeholderBorderColor,
                          ),
                        ),
                      const SizedBox(height: 18),
                      Transform.rotate(
                        angle: -2.0 * math.pi / 180.0,
                        child: Text(
                          username,
                          textAlign: TextAlign.center,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.username(
                            fontSize: 25,
                            fontWeight: FontWeight.w700,
                            color: themeCtrl.cardTitleColor,
                          ),
                        ),
                      ),
                      const SizedBox(height: 6),
                      Text(
                        'Me siento: Feliz',
                        textAlign: TextAlign.center,
                        style: MeloopTypography.lexend(
                          fontSize: 15,
                          color: themeCtrl.cardMutedColor,
                        ),
                      ),
                    ],
                  ),
                ),
                Positioned(
                  top: -22,
                  child: Transform.translate(
                    offset: const Offset(4, 0),
                    child: CustomizablePin(
                      color: gamification.activePinColor,
                      size: 54,
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  /// Tarjeta "Escuchando" del panel lateral de escritorio.
  /// Solo se construye cuando `SpotifyPlaybackController.shared.isListening`
  /// devuelve `true` con una pista activa.
  Widget _buildListeningTo(SpotifyNowPlaying track) {
    final themeCtrl = MeloopThemeController.instance;
    final trackColor = themeCtrl.pillTrackColor;
    final darkerTrack = Color.lerp(trackColor, Colors.black, 0.22)!;
    return StackedPaperCard(
      key: const ValueKey<String>('desktop-listening-card'),
      tintColor: const Color(0xFFF6F1D5),
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 16),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            'Escuchando',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 16,
              fontWeight: FontWeight.w700,
              color: themeCtrl.cardTitleColor,
            ),
          ),
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [trackColor, darkerTrack],
              ),
              borderRadius: BorderRadius.circular(10),
            ),
            child: Row(
              children: [
                if (track.artworkUrl != null && track.artworkUrl!.isNotEmpty)
                  ClipRRect(
                    borderRadius: const BorderRadius.all(Radius.circular(6)),
                    child: Image.network(
                      track.artworkUrl!,
                      width: 48,
                      height: 48,
                      fit: BoxFit.cover,
                      errorBuilder: (_, _, _) => MeloopImagePlaceholder(
                        width: 48,
                        height: 48,
                        iconSize: 22,
                        borderRadius: const BorderRadius.all(
                          Radius.circular(6),
                        ),
                        backgroundColor: Color.lerp(
                          trackColor,
                          Colors.black,
                          0.25,
                        )!,
                        iconColor: Colors.white.withValues(alpha: 0.78),
                        borderColor: Colors.white.withValues(alpha: 0.22),
                      ),
                    ),
                  )
                else
                  MeloopImagePlaceholder(
                    width: 48,
                    height: 48,
                    iconSize: 22,
                    borderRadius: const BorderRadius.all(Radius.circular(6)),
                    backgroundColor: Color.lerp(
                      trackColor,
                      Colors.black,
                      0.25,
                    )!,
                    iconColor: Colors.white.withValues(alpha: 0.78),
                    borderColor: Colors.white.withValues(alpha: 0.22),
                  ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        track.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.musicPlayer(
                          color: Colors.white,
                          fontSize: 16,
                          height: 1.1,
                        ),
                      ),
                      const SizedBox(height: 3),
                      Row(
                        children: [
                          if (track.album.isNotEmpty) ...[
                            Flexible(
                              child: Text(
                                track.album,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: MeloopTypography.musicPlayer(
                                  color: Colors.white.withValues(alpha: 0.9),
                                  fontSize: 13.5,
                                ),
                              ),
                            ),
                            const SizedBox(width: 8),
                          ],
                          Flexible(
                            child: Text(
                              track.artist,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: MeloopTypography.musicPlayer(
                                color: Colors.white.withValues(alpha: 0.68),
                                fontSize: 13,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 6),
                Align(
                  alignment: Alignment.topRight,
                  child: Container(
                    width: 20,
                    height: 20,
                    decoration: BoxDecoration(
                      color: Colors.white.withValues(alpha: 0.2),
                      shape: BoxShape.circle,
                    ),
                    child: const Icon(
                      Icons.graphic_eq_rounded,
                      color: Colors.white,
                      size: 13,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildLevelCard() {
    final progressController = GamificationDemoController.instance;
    final themeCtrl = MeloopThemeController.instance;
    final colorTheme = themeCtrl.colorTheme;
    return AnimatedBuilder(
      animation: progressController,
      builder: (context, _) {
        final level = progressController.level;
        final xp = progressController.xp;
        final xpNeeded = progressController.experienceNeeded;
        final fraction = xpNeeded == 0
            ? 0.0
            : (xp / xpNeeded).clamp(0.0, 1.0).toDouble();

        return StackedPaperCard(
          tintColor: colorTheme.xpCardTint,
          padding: const EdgeInsets.fromLTRB(18, 14, 18, 14),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Icon(
                    Icons.star_border_rounded,
                    color: themeCtrl.accentLinkColor,
                    size: 22,
                  ),
                  const SizedBox(width: 6),
                  Flexible(
                    child: Text(
                      'Nivel $level • ${_levelRankLabel(level)}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: MeloopTypography.lexend(
                        fontSize: 14.5,
                        fontWeight: FontWeight.w600,
                        color: themeCtrl.cardTitleColor,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              TweenAnimationBuilder<double>(
                tween: Tween<double>(end: fraction),
                duration: const Duration(milliseconds: 420),
                curve: Curves.easeOutCubic,
                builder: (context, value, _) {
                  return Container(
                    height: 20,
                    width: double.infinity,
                    decoration: BoxDecoration(
                      color: themeCtrl.isDarkCardStyle
                          ? Colors.white.withValues(alpha: 0.14)
                          : colorTheme.pillTrack,
                      borderRadius: BorderRadius.circular(12),
                    ),
                    child: Align(
                      alignment: Alignment.centerLeft,
                      child: FractionallySizedBox(
                        widthFactor: value.clamp(0.06, 1.0),
                        child: Container(
                          height: 20,
                          decoration: BoxDecoration(
                            color: colorTheme.headerTop,
                            borderRadius: BorderRadius.circular(12),
                            border: Border.all(
                              color: Color.lerp(
                                colorTheme.pillTrack,
                                Colors.black,
                                0.18,
                              )!,
                              width: 1.5,
                            ),
                          ),
                        ),
                      ),
                    ),
                  );
                },
              ),
              const SizedBox(height: 8),
              Text(
                '$xp / $xpNeeded EXP',
                style: MeloopTypography.lexend(
                  fontSize: 13,
                  fontWeight: FontWeight.w600,
                  color: themeCtrl.isDarkCardStyle
                      ? colorTheme.headerTop
                      : colorTheme.primary,
                ),
              ),
            ],
          ),
        );
      },
    );
  }

  static String _levelRankLabel(int level) {
    if (level <= 3) return 'Aun empezando';
    if (level <= 6) return 'En sintonía';
    if (level <= 9) return 'Melómano activo';
    return 'Leyenda musical';
  }

  /// Tarjeta de artistas recomendados en el panel lateral izquierdo.
  ///
  /// TODO(recommendations-ml): Conectar con `GET /recommendations/music/:userId`
  /// en `recommendation-service` + `ml-service` + `music-service` (Spotify)
  /// cuando:
  /// 1. `recommendation-service` y `ml-service` estén desplegados en el clúster.
  /// 2. `recommendation-service` acepte UUID de usuario (actualmente parsea
  ///    `user_id` como entero con `strconv.Atoi`).
  /// 3. `music-service` entregue metadatos reales del artista (géneros/portada).
  Widget _buildSuggestions() {
    final themeCtrl = MeloopThemeController.instance;
    return StackedPaperCard(
      padding: const EdgeInsets.fromLTRB(18, 16, 18, 18),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            'Artistas que te podrían gustar',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 15,
              fontWeight: FontWeight.w700,
              color: themeCtrl.cardTitleColor,
            ),
          ),
          const SizedBox(height: 18),
          Icon(
            Icons.auto_awesome_outlined,
            size: 34,
            color: themeCtrl.cardSubtleMutedColor,
          ),
          const SizedBox(height: 10),
          Text(
            'Esperando implementación',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 13.5,
              fontWeight: FontWeight.w600,
              color: themeCtrl.cardTitleColor,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            'Próximamente conectado a recomendaciones ML y Spotify.',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 11.5,
              color: themeCtrl.cardMutedColor,
              height: 1.4,
            ),
          ),
          const SizedBox(height: 14),
          ElevatedButton(
            style: ElevatedButton.styleFrom(
              backgroundColor: _tealAccent,
              foregroundColor: Colors.white,
              elevation: 0,
              padding: const EdgeInsets.symmetric(horizontal: 32, vertical: 10),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(20),
              ),
            ),
            onPressed: _openArtistsSection,
            child: Text(
              'Ver más',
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
  }

  Widget _buildFeedPaper({bool isMobile = false}) {
    final bool isAndroidMobile =
        isMobile && defaultTargetPlatform == TargetPlatform.android;
    final bool showMobileHeader =
        !isAndroidMobile || _apiClient.environment == Environment.development;
    final paper = StackedPaperCard(
      padding: EdgeInsets.fromLTRB(
        isMobile ? 10 : 44,
        isMobile ? (showMobileHeader ? 14 : 12) : 34,
        isMobile ? 10 : 44,
        isMobile ? 0 : 20,
      ),
      child: Column(
        children: [
          if (showMobileHeader) ...[
            _buildFeedHeader(isMobile: isMobile),
            SizedBox(height: isMobile ? 12 : 24),
          ],

          // Estados de carga, error, vacío y feed con scroll infinito
          Expanded(
            child: _isInitialLoading
                ? const LoadingState()
                : _hasError
                ? ErrorState(
                    errorCode: _errorCode,
                    onRetry: _fetchInitialPosts,
                    tealAccent: _tealAccent,
                    message: _feedError,
                  )
                : _posts.isEmpty
                ? const EmptyState(
                    title: "Feed vacío",
                    message: "Aún no hay publicaciones recientes. ¡Sé el primero en crear un blog!",
                    icon: Icons.post_add,
                  )
                : NotificationListener<ScrollNotification>(
                    onNotification: isMobile
                        ? _handleMobileScrollNotification
                        : null,
                    child: ListView.builder(
                      controller: isMobile ? null : _scrollController,
                      physics: isMobile
                          ? const AlwaysScrollableScrollPhysics()
                          : null,
                      padding: EdgeInsets.only(
                        right: isMobile ? 0 : 8,
                        bottom: isAndroidMobile ? 142 : 24,
                      ),
                      itemCount: _posts.length + (_isLoadingMore ? 1 : 0),
                      itemBuilder: (context, index) {
                        if (index == _posts.length) {
                          return Padding(
                            padding: const EdgeInsets.symmetric(vertical: 24.0),
                            child: Center(
                              child: CircularProgressIndicator(
                                color: _tealAccent,
                              ),
                            ),
                          );
                        }
                        return PostCard(
                          postData: _posts[index],
                          tealAccent: _tealAccent,
                          apiClient: _apiClient,
                          onDelete: () {
                            setState(() {
                              _posts.removeAt(index);
                            });
                          },
                        );
                      },
                    ),
                  ),
          ),
        ],
      ),
    );

    if (isMobile) {
      return TapeCornerOverlay(leftWidth: 96, rightWidth: 84, child: paper);
    }
    return TapeCornerOverlay(leftWidth: 175, rightWidth: 152, child: paper);
  }

  Widget _buildFeedHeader({required bool isMobile}) {
    final showCategoryFilters =
        _apiClient.environment == Environment.development;
    final themeCtrl = MeloopThemeController.instance;
    final titleWidget = Transform.rotate(
      // En Figma +2.66° inclina hacia arriba a la derecha (CCW = negativo en Flutter)
      angle: -2.66 * math.pi / 180.0,
      child: Text(
        'Feed',
        style: MeloopTypography.momoDisplay(
          fontSize: isMobile ? 24 : 34,
          color: themeCtrl.cardTitleColor,
        ),
      ),
    );

    final filterBar = MeloopPillTabs<String>(
      items: const [
        MeloopPillItem(value: 'recent', label: 'Recientes'),
        MeloopPillItem(value: 'suggested', label: 'Tendencia'),
        MeloopPillItem(value: 'friends', label: 'Amigos'),
      ],
      selectedValue: _selectedCategory,
      disabled: _isInitialLoading,
      onSelected: (category) {
        if (category == _selectedCategory) return;
        _fetchInitialPosts(category: category);
      },
      height: isMobile ? 38 : 44,
      padding: 4,
      fontSize: isMobile ? 12.5 : 14,
      horizontalItemPadding: isMobile ? 14 : 20,
      fixedButtonWidth: isMobile ? 96 : 120,
      pillColor: MeloopThemeController.instance.pillTrackColor,
      equalWidths: true,
    );

    final writeButton = DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [
            MeloopThemeController.instance.colorTheme.headerTop,
            MeloopThemeController.instance.primaryColor,
          ],
        ),
        borderRadius: BorderRadius.circular(24),
      ),
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: _createPost,
          borderRadius: BorderRadius.circular(24),
          child: Padding(
            padding: EdgeInsets.symmetric(
              horizontal: isMobile ? 16 : 24,
              vertical: isMobile ? 9 : 11,
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  'Escribir blog',
                  style: MeloopTypography.lexend(
                    color: Colors.white,
                    fontSize: isMobile ? 13 : 15,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(width: 10),
                const Icon(
                  Icons.edit_note_rounded,
                  color: Colors.white,
                  size: 20,
                ),
              ],
            ),
          ),
        ),
      ),
    );

    final topCornersRow = SizedBox(
      width: double.infinity,
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [titleWidget, const SizedBox(width: 12), writeButton],
      ),
    );

    if (isMobile) {
      final isAndroidMobile = defaultTargetPlatform == TargetPlatform.android;
      if (isAndroidMobile) {
        // En Android ya existe el botón flotante de "Crear blog" en la barra
        // inferior, así que el papel del feed prioriza las pestañas de filtro
        // (igual que en el mockup) o el título compacto si no hay filtros.
        if (showCategoryFilters) {
          return Center(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: filterBar,
            ),
          );
        }
        return SizedBox(
          width: double.infinity,
          child: Align(alignment: Alignment.centerLeft, child: titleWidget),
        );
      }
      if (!showCategoryFilters) return topCornersRow;
      return Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          topCornersRow,
          const SizedBox(height: 12),
          Center(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: filterBar,
            ),
          ),
        ],
      );
    }

    return LayoutBuilder(
      builder: (context, constraints) {
        if (!showCategoryFilters) {
          return SizedBox(
            height: 52,
            width: double.infinity,
            child: topCornersRow,
          );
        }

        if (constraints.maxWidth < 700) {
          return Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              topCornersRow,
              const SizedBox(height: 14),
              Center(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: filterBar,
                ),
              ),
            ],
          );
        }

        return SizedBox(
          height: 52,
          width: double.infinity,
          child: Stack(
            alignment: Alignment.center,
            children: [
              Align(alignment: Alignment.centerLeft, child: titleWidget),
              Center(child: filterBar),
              Align(alignment: Alignment.centerRight, child: writeButton),
            ],
          ),
        );
      },
    );
  }
}

/// Cabecera colapsable de la vista móvil del Feed:
/// - Al inicio del scroll (`t = 0`) muestra el diseño de dos columnas del mockup:
///   polaroid con pin a la izquierda y tarjetas de Nivel/XP + Escuchando a la derecha.
/// - Al bajar (`t -> 1`) escala la foto de perfil, retira suavemente el pin,
///   oculta la sección "Escuchando" y expande/destaca la tarjeta de Nivel y XP.
class _MobileFeedCollapsibleHeader extends StatelessWidget {
  const _MobileFeedCollapsibleHeader({
    required this.shrinkOffset,
    required this.username,
    required this.level,
    required this.xp,
    required this.xpNeeded,
    required this.levelLabel,
    required this.activePinColor,
    required this.activeSpotifyTrack,
    required this.onProfileTap,
  });

  final double shrinkOffset;
  final String username;
  final int level;
  final int xp;
  final int xpNeeded;
  final String levelLabel;
  final Color? activePinColor;
  final SpotifyNowPlaying? activeSpotifyTrack;
  final VoidCallback onProfileTap;

  static const double expandedHeight = 228.0;
  static const double collapsedHeight = 80.0;

  @override
  Widget build(BuildContext context) {
    final travel = expandedHeight - collapsedHeight;
    final rawT = (shrinkOffset / travel).clamp(0.0, 1.0);
    final currentHeight = ui.lerpDouble(expandedHeight, collapsedHeight, rawT)!;
    final t = Curves.easeOutCubic.transform(rawT);
    final pinT = (1.0 - (rawT / 0.35)).clamp(0.0, 1.0);
    final polaroidTextT = (1.0 - (rawT / 0.36)).clamp(0.0, 1.0);
    final listeningT = (1.0 - (rawT / 0.45)).clamp(0.0, 1.0);
    final xpExpandedOpacity = (1.0 - ((rawT - 0.04) / 0.36)).clamp(0.0, 1.0);
    final xpCompactOpacity = Curves.easeOut.transform(
      ((rawT - 0.28) / 0.44).clamp(0.0, 1.0),
    );
    final xpFraction = xpNeeded == 0
        ? 0.0
        : (xp / xpNeeded).clamp(0.0, 1.0).toDouble();

    return SizedBox(
      height: currentHeight,
      child: LayoutBuilder(
        builder: (context, constraints) {
          final width = constraints.maxWidth;
          const hPad = 12.0;
          const gap = 10.0;
          final innerWidth = math.max(0.0, width - hPad * 2);

          final expandedLeftW = (innerWidth * 0.40).clamp(128.0, 168.0);
          const collapsedLeftW = 60.0;
          final leftW = ui.lerpDouble(expandedLeftW, collapsedLeftW, t)!;
          final leftH = ui.lerpDouble(200.0, 60.0, t)!;
          final leftTop = ui.lerpDouble(18.0, 10.0, t)!;
          final polaroidPad = ui.lerpDouble(9.0, 4.0, t)!;

          final rightLeft = hPad + leftW + gap;
          final rightW = math.max(0.0, innerWidth - leftW - gap);

          final hasSpotifyTrack = activeSpotifyTrack != null;
          final xpTop = ui.lerpDouble(hasSpotifyTrack ? 18.0 : 52.0, 10.0, t)!;
          final xpH = ui.lerpDouble(hasSpotifyTrack ? 95.0 : 126.0, 60.0, t)!;

          final expandedRightLeft = hPad + expandedLeftW + gap;
          final expandedRightW = math.max(
            0.0,
            innerWidth - expandedLeftW - gap,
          );
          final listeningTop = ui.lerpDouble(123.0, 76.0, 1.0 - listeningT)!;
          final listeningScale = ui.lerpDouble(0.92, 1.0, listeningT)!;

          return Stack(
            clipBehavior: Clip.none,
            children: [
              // Fondo sutil al colapsar para separar la barra fija del feed
              Positioned.fill(
                child: IgnorePointer(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: [
                          const Color(0xFF0A4754)
                              .withValues(alpha: 0.92 * rawT),
                          const Color(0xFF0A4754)
                              .withValues(alpha: 0.72 * rawT),
                          const Color(0xFF0A4754).withValues(alpha: 0.0),
                        ],
                        stops: const [0.0, 0.78, 1.0],
                      ),
                    ),
                  ),
                ),
              ),

              // 1. Tarjeta "Escuchando" (solo visible si Spotify reproduce una pista real)
              if (activeSpotifyTrack != null && listeningT > 0.01)
                Positioned(
                  key: const ValueKey<String>('mobile-header-listening'),
                  left: expandedRightLeft,
                  top: listeningTop,
                  width: expandedRightW,
                  height: 95.0,
                  child: IgnorePointer(
                    ignoring: listeningT < 0.25,
                    child: Opacity(
                      opacity: listeningT,
                      child: Transform.scale(
                        scale: listeningScale,
                        alignment: Alignment.topCenter,
                        child: _buildMobileListeningCard(activeSpotifyTrack!),
                      ),
                    ),
                  ),
                ),

              // 2. Tarjeta Nivel / XP (se expande y gana protagonismo al bajar)
              Positioned(
                key: const ValueKey<String>('mobile-header-xp'),
                left: rightLeft,
                top: xpTop,
                width: rightW,
                height: xpH,
                child: _buildMobileXpCard(
                  xpFraction: xpFraction,
                  expandedOpacity: xpExpandedOpacity,
                  compactOpacity: xpCompactOpacity,
                ),
              ),

              // 3. Polaroid del perfil (escala a mini avatar al bajar)
              Positioned(
                key: const ValueKey<String>('mobile-header-pfp'),
                left: hPad,
                top: leftTop,
                width: leftW,
                height: leftH,
                child: GestureDetector(
                  onTap: onProfileTap,
                  child: _buildMobilePolaroid(
                    width: leftW,
                    height: leftH,
                    padding: polaroidPad,
                    textOpacity: polaroidTextT,
                    collapseT: t,
                  ),
                ),
              ),

              // 4. Pin superior de la polaroid (se retira suavemente al bajar)
              if (pinT > 0.01)
                Positioned(
                  key: const ValueKey<String>('mobile-header-pin'),
                  left: hPad + leftW / 2 - 19,
                  top: ui.lerpDouble(-8.0, 2.0, pinT)!,
                  child: IgnorePointer(
                    child: Opacity(
                      opacity: pinT,
                      child: Transform.scale(
                        scale: ui.lerpDouble(0.35, 1.0, pinT)!,
                        child: CustomizablePin(color: activePinColor, size: 38),
                      ),
                    ),
                  ),
                ),
            ],
          );
        },
      ),
    );
  }

  Widget _buildMobilePolaroid({
    required double width,
    required double height,
    required double padding,
    required double textOpacity,
    required double collapseT,
  }) {
    final innerW = math.max(0.0, width - padding * 2);
    final innerH = math.max(0.0, height - padding * 2);
    final expandedPhotoH = math.min(innerW, 114.0);
    final photoH = ui
        .lerpDouble(expandedPhotoH, innerH, collapseT)!
        .clamp(0.0, innerH);
    final photoW = ui.lerpDouble(innerW, innerH, collapseT)!.clamp(0.0, innerW);
    final iconSize = ui.lerpDouble(34.0, 24.0, collapseT)!;

    return StackedPaperCard(
      textureAsset: 'assets/textures/photopaper.png',
      backAngleDegrees: ui.lerpDouble(-1.5, 0.0, collapseT),
      paperShadowBlur: ui.lerpDouble(12.0, 8.0, collapseT)!,
      padding: EdgeInsets.all(padding),
      child: ClipRect(
        child: Stack(
          alignment: Alignment.topCenter,
          children: [
            Align(
              alignment: Alignment.topCenter,
              child: SizedBox(
                width: photoW,
                height: photoH,
                child: MeloopImagePlaceholder(
                  iconSize: iconSize,
                  backgroundColor: const Color(0xFFE7ECEB),
                  iconColor: const Color(0xFF7B8E8C),
                  borderColor: const Color(0xFFD0DADA),
                ),
              ),
            ),
            if (textOpacity > 0.01 && innerH - photoH > 24)
              Positioned(
                left: 0,
                right: 0,
                top: photoH + 8,
                child: Opacity(
                  opacity: textOpacity,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Transform.rotate(
                        angle: -2.0 * math.pi / 180.0,
                        child: Text(
                          username,
                          textAlign: TextAlign.center,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.username(
                            fontSize: 18.5,
                            fontWeight: FontWeight.w700,
                            color:
                                MeloopThemeController.instance.cardTitleColor,
                            height: 1.15,
                          ),
                        ),
                      ),
                      const SizedBox(height: 3),
                      Text(
                        'Me siento: Feliz',
                        textAlign: TextAlign.center,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: 11.5,
                          color: MeloopThemeController.instance.cardMutedColor,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildMobileXpCard({
    required double xpFraction,
    required double expandedOpacity,
    required double compactOpacity,
  }) {
    final colorTheme = MeloopThemeController.instance.colorTheme;
    final borderGlowAlpha = 0.55 * compactOpacity;
    return DecoratedBox(
      decoration: BoxDecoration(
        boxShadow: compactOpacity > 0.05
            ? [
                BoxShadow(
                  color: colorTheme.headerTop.withValues(
                    alpha: 0.24 * compactOpacity,
                  ),
                  blurRadius: 14 * compactOpacity,
                  offset: const Offset(0, 3),
                ),
              ]
            : null,
      ),
      child: StackedPaperCard(
        tintColor: Color.lerp(
          colorTheme.xpCardTint,
          colorTheme.softCardTint,
          compactOpacity,
        ),
        backAngleDegrees: 1.3,
        paperShadowBlur: ui.lerpDouble(12.0, 9.0, compactOpacity)!,
        child: Container(
          decoration: BoxDecoration(
            border: Border.all(
              color: colorTheme.primary.withValues(alpha: borderGlowAlpha),
              width: 1.5,
            ),
          ),
          padding: EdgeInsets.symmetric(
            horizontal: ui.lerpDouble(12.0, 14.0, compactOpacity)!,
            vertical: ui.lerpDouble(8.0, 6.0, compactOpacity)!,
          ),
          child: ClipRect(
            child: Stack(
              fit: StackFit.expand,
              children: [
                // Vista expandida (mockup superior derecho) dentro de OverflowBox
                // para evitar desbordes durante la transición intermedia de altura.
                if (expandedOpacity > 0.01)
                  OverflowBox(
                    minHeight: 0,
                    maxHeight: 110,
                    alignment: Alignment.center,
                    child: Opacity(
                      opacity: expandedOpacity,
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Row(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              Icon(
                                Icons.star_border_rounded,
                                color: colorTheme.pillTrack,
                                size: 17,
                              ),
                              const SizedBox(width: 4),
                              Flexible(
                                child: Text(
                                  'Nivel $level • $levelLabel',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: MeloopTypography.lexend(
                                    fontSize: 12,
                                    fontWeight: FontWeight.w600,
                                    color: MeloopThemeController
                                        .instance
                                        .cardTitleColor,
                                  ),
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 6),
                          _buildXpProgressBar(
                            fraction: xpFraction,
                            height: 15,
                            emphasized: false,
                          ),
                          const SizedBox(height: 4),
                          Text(
                            '$xp / $xpNeeded EXP',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: colorTheme.primary,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),

                // Vista colapsada con énfasis en Nivel y XP
                if (compactOpacity > 0.01)
                  OverflowBox(
                    minHeight: 0,
                    maxHeight: 80,
                    alignment: Alignment.center,
                    child: Opacity(
                      opacity: compactOpacity,
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Row(
                            children: [
                              Icon(
                                Icons.star_rounded,
                                color: colorTheme.primary,
                                size: 17,
                              ),
                              const SizedBox(width: 4),
                              Expanded(
                                child: Text(
                                  'Nivel $level • $levelLabel',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: MeloopTypography.lexend(
                                    fontSize: 12,
                                    fontWeight: FontWeight.w700,
                                    color: MeloopThemeController
                                        .instance
                                        .cardTitleColor,
                                  ),
                                ),
                              ),
                              const SizedBox(width: 6),
                              Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 8,
                                  vertical: 2,
                                ),
                                decoration: BoxDecoration(
                                  color: colorTheme.pillTrack,
                                  borderRadius: BorderRadius.circular(12),
                                ),
                                child: Text(
                                  '$xp / $xpNeeded EXP',
                                  style: MeloopTypography.lexend(
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w700,
                                    color: Colors.white,
                                  ),
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 6),
                          _buildXpProgressBar(
                            fraction: xpFraction,
                            height: 14,
                            emphasized: true,
                          ),
                        ],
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

  Widget _buildXpProgressBar({
    required double fraction,
    required double height,
    required bool emphasized,
  }) {
    final colorTheme = MeloopThemeController.instance.colorTheme;
    return TweenAnimationBuilder<double>(
      tween: Tween<double>(end: fraction),
      duration: const Duration(milliseconds: 420),
      curve: Curves.easeOutCubic,
      builder: (context, value, _) {
        return Container(
          height: height,
          width: double.infinity,
          decoration: BoxDecoration(
            color: colorTheme.pillTrack,
            borderRadius: BorderRadius.circular(height / 2),
          ),
          child: Align(
            alignment: Alignment.centerLeft,
            child: FractionallySizedBox(
              widthFactor: value.clamp(0.06, 1.0),
              child: Container(
                height: height,
                decoration: BoxDecoration(
                  gradient: emphasized
                      ? LinearGradient(
                          colors: [colorTheme.headerTop, colorTheme.primary],
                        )
                      : null,
                  color: emphasized ? null : colorTheme.headerTop,
                  borderRadius: BorderRadius.circular(height / 2),
                  border: Border.all(
                    color: Color.lerp(
                      colorTheme.pillTrack,
                      Colors.black,
                      0.18,
                    )!,
                    width: 1.4,
                  ),
                ),
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildMobileListeningCard(SpotifyNowPlaying track) {
    final trackColor = MeloopThemeController.instance.pillTrackColor;
    final darkerTrack = Color.lerp(trackColor, Colors.black, 0.22)!;
    final subtitle = track.album.isNotEmpty
        ? '${track.album} · ${track.artist}'
        : track.artist;
    return StackedPaperCard(
      tintColor: const Color(0xFFF6F1D5),
      backAngleDegrees: -1.1,
      paperShadowBlur: 11,
      padding: const EdgeInsets.fromLTRB(10, 7, 10, 9),
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Text(
            'Escuchando',
            textAlign: TextAlign.center,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: MeloopTypography.lexend(
              fontSize: 13,
              fontWeight: FontWeight.w700,
              color: MeloopThemeController.instance.cardTitleColor,
            ),
          ),
          const SizedBox(height: 6),
          Expanded(
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: [trackColor, darkerTrack],
                ),
                borderRadius: BorderRadius.circular(10),
              ),
              child: Row(
                children: [
                  MeloopImagePlaceholder(
                    width: 34,
                    height: 34,
                    iconSize: 16,
                    borderRadius: const BorderRadius.all(Radius.circular(5)),
                    backgroundColor: Color.lerp(
                      trackColor,
                      Colors.black,
                      0.25,
                    )!,
                    iconColor: Colors.white.withValues(alpha: 0.78),
                    borderColor: Colors.white.withValues(alpha: 0.22),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Text(
                          track.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.musicPlayer(
                            color: Colors.white,
                            fontSize: 13.5,
                            height: 1.1,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          subtitle,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: MeloopTypography.musicPlayer(
                            color: Colors.white.withValues(alpha: 0.78),
                            fontSize: 11.5,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 4),
                  Container(
                    width: 18,
                    height: 18,
                    decoration: BoxDecoration(
                      color: Colors.white.withValues(alpha: 0.2),
                      shape: BoxShape.circle,
                    ),
                    child: const Icon(
                      Icons.graphic_eq_rounded,
                      color: Colors.white,
                      size: 11,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}
