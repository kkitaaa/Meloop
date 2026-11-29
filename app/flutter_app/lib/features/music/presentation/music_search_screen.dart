import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';

import 'package:flutter_app/core/navigation/desktop_navigation_shell.dart';
import 'package:flutter_app/features/music/presentation/music_track_detail_screen.dart';
import 'package:flutter_app/features/music/presentation/music_track_tile.dart';
import 'package:flutter_app/models/music_track.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/theme/meloop_typography.dart';
import 'package:flutter_app/widgets/app_background.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';

enum MusicSearchMode { pickForPost, pickForPreference, browse }

class MusicSearchScreen extends StatefulWidget {
  final MusicSearchMode mode;
  final ApiClient? apiClient;
  final String initialType;
  final String? initialQuery;
  final bool embedded;
  final ValueChanged<String>? onQueryChanged;
  final double resultsBottomPadding;

  const MusicSearchScreen({
    super.key,
    required this.mode,
    this.apiClient,
    this.initialType = 'track',
    this.initialQuery,
    this.embedded = false,
    this.onQueryChanged,
    this.resultsBottomPadding = 20,
  });

  @override
  State<MusicSearchScreen> createState() => _MusicSearchScreenState();
}

class _MusicSearchScreenState extends State<MusicSearchScreen> {
  static const _searchDelay = Duration(milliseconds: 400);
  static const _minimumQueryLength = 2;
  static const _types = <_MusicSearchType>[
    _MusicSearchType('Canciones', 'track', Icons.music_note_rounded),
    _MusicSearchType('Artistas', 'artist', Icons.people_alt_outlined),
    _MusicSearchType('Álbumes', 'album', Icons.album_rounded),
    _MusicSearchType('Géneros', 'genre', Icons.category_outlined),
  ];

  static const _vinylPalette = <Color>[
    Color(0xFFB556C9),
    Color(0xFF00AF92),
    Color(0xFFD4A037),
    Color(0xFF3E6F8C),
    Color(0xFFD9534F),
    Color(0xFF5A65D8),
    Color(0xFFE69D2E),
    Color(0xFFE07EA6),
  ];

  List<_MusicSearchType> get _availableTypes => switch (widget.mode) {
    MusicSearchMode.pickForPost =>
      _types.where((type) => type.apiType == 'track').toList(),
    MusicSearchMode.pickForPreference =>
      _types
          .where((type) => type.apiType == 'track' || type.apiType == 'artist')
          .toList(),
    MusicSearchMode.browse => _types,
  };

  final TextEditingController _queryController = TextEditingController();
  late final ApiClient _apiClient;
  late final bool _ownsApiClient;
  Timer? _debounce;
  CancelToken? _activeRequest;
  int _requestId = 0;
  int _selectedTypeIndex = 0;
  List<MusicTrack> _items = const [];
  int _nextOffset = 0;
  bool _isLoading = false;
  bool _isLoadingMore = false;
  bool _hasMore = false;
  bool _hasSearched = false;
  String? _errorMessage;

  _MusicSearchType get _selectedType => _availableTypes[_selectedTypeIndex];

  @override
  void initState() {
    super.initState();
    _apiClient = widget.apiClient ?? ApiClient();
    _ownsApiClient = widget.apiClient == null;
    final initialIndex = _availableTypes.indexWhere(
      (type) => type.apiType == widget.initialType,
    );
    _selectedTypeIndex = initialIndex < 0 ? 0 : initialIndex;
    final initialQuery = widget.initialQuery?.trim() ?? '';
    _queryController.text = initialQuery;
    if (initialQuery.length >= _minimumQueryLength) _scheduleSearch();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _activeRequest?.cancel('La pantalla de búsqueda se cerró.');
    _queryController.dispose();
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  void _onQueryChanged(String query) {
    widget.onQueryChanged?.call(query);
    _debounce?.cancel();
    _invalidateRequest();
    setState(() {
      _items = const [];
      _nextOffset = 0;
      _isLoading = false;
      _isLoadingMore = false;
      _hasMore = false;
      _hasSearched = false;
      _errorMessage = null;
    });
    if (query.trim().length < _minimumQueryLength) return;
    _scheduleSearch();
  }

  void _onTypeSelected(int index) {
    if (index == _selectedTypeIndex) return;
    _debounce?.cancel();
    _invalidateRequest();
    setState(() {
      _selectedTypeIndex = index;
      _items = const [];
      _nextOffset = 0;
      _isLoading = false;
      _isLoadingMore = false;
      _hasMore = false;
      _hasSearched = false;
      _errorMessage = null;
    });
    if (_queryController.text.trim().length >= _minimumQueryLength) {
      _scheduleSearch();
    }
  }

  void _scheduleSearch() {
    _debounce = Timer(_searchDelay, () => _loadResults(reset: true));
  }

  void _invalidateRequest() {
    _requestId++;
    _activeRequest?.cancel('La búsqueda cambió.');
    _activeRequest = null;
  }

  Future<void> _loadResults({required bool reset}) async {
    final query = _queryController.text.trim();
    if (query.length < _minimumQueryLength ||
        _isLoading ||
        _isLoadingMore ||
        (!reset && !_hasMore)) {
      return;
    }

    _activeRequest?.cancel('Se inició una búsqueda más reciente.');
    final token = CancelToken();
    _activeRequest = token;
    final requestId = ++_requestId;
    final requestedOffset = reset ? 0 : _nextOffset;
    final selectedType = _selectedType;
    setState(() {
      _isLoading = reset;
      _isLoadingMore = !reset;
      _hasSearched = true;
      _errorMessage = null;
      if (reset) {
        _items = const [];
        _nextOffset = 0;
        _hasMore = false;
      }
    });

    try {
      final response = await _apiClient.searchMusicTracks(
        query,
        type: selectedType.apiType,
        offset: requestedOffset,
        cancelToken: token,
      );
      final page = response.data;
      if (page == null) {
        throw const ApiException(
          message: 'El servicio de música no devolvió resultados válidos.',
        );
      }
      if (!mounted || token.isCancelled || requestId != _requestId) return;

      final existingIds = _items.map((item) => item.id).toSet();
      final uniqueItems = page.items
          .where((item) => existingIds.add(item.id))
          .toList();
      final pageOffset = page.offset < requestedOffset
          ? requestedOffset
          : page.offset;
      setState(() {
        _items = [..._items, ...uniqueItems];
        _nextOffset = pageOffset + page.items.length;
        _hasMore = page.hasMore && page.items.isNotEmpty && _nextOffset <= 1000;
        _isLoading = false;
        _isLoadingMore = false;
        _errorMessage = null;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted || requestId != _requestId) {
        return;
      }
      _setError(
        error.message ??
            'No pudimos conectar con Spotify. Intenta nuevamente en unos minutos.',
      );
    } on ApiException catch (error) {
      if (!mounted || requestId != _requestId) return;
      _setError(
        error.errorCode == 'MUSIC_UNAVAILABLE'
            ? 'No pudimos conectar con Spotify. Intenta nuevamente en unos minutos.'
            : error.message,
      );
    } finally {
      if (mounted && requestId == _requestId) {
        setState(() {
          _isLoading = false;
          _isLoadingMore = false;
        });
      }
    }
  }

  void _setError(String message) {
    setState(() {
      _isLoading = false;
      _isLoadingMore = false;
      _errorMessage = message;
    });
  }

  String get _appBarTitle => switch (widget.mode) {
    MusicSearchMode.pickForPost => 'Elegir canción',
    MusicSearchMode.pickForPreference => 'Agregar preferencia',
    MusicSearchMode.browse => 'Explorar música',
  };

  void _handleItemTap(BuildContext context, MusicTrack item) {
    final isSelectionMode = widget.mode != MusicSearchMode.browse;
    if (isSelectionMode) {
      Navigator.pop(context, item);
      return;
    }
    if (item.type == 'genre') {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Los géneros no tienen una ficha individual.'),
        ),
      );
      return;
    }
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => MusicDetailScreen(
          type: item.type,
          spotifyId: item.id,
          apiClient: _apiClient,
        ),
      ),
    );
  }

  PreferredSizeWidget _buildBrandedAppBar(MeloopThemeController themeCtrl) {
    return PreferredSize(
      preferredSize: const Size.fromHeight(55),
      child: Container(
        height: 55,
        color: themeCtrl.primaryColor,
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
            const SizedBox(width: 20),
            Text(
              _appBarTitle,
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

  Widget _buildSearchInput(MeloopThemeController themeCtrl) {
    return Container(
      height: 44,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: themeCtrl.inputFillColor,
        borderRadius: BorderRadius.circular(22),
        border: Border.all(color: themeCtrl.inputBorderColor),
        boxShadow: themeCtrl.isDarkCardStyle
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.03),
                  blurRadius: 6,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: TextField(
        controller: _queryController,
        textInputAction: TextInputAction.search,
        textAlignVertical: TextAlignVertical.center,
        onChanged: _onQueryChanged,
        style: MeloopTypography.lexend(
          fontSize: 13.5,
          color: themeCtrl.cardTitleColor,
        ),
        decoration: InputDecoration(
          hintText: widget.mode == MusicSearchMode.pickForPost
              ? 'Buscar canciones…'
              : 'Buscar por canción, artista, álbum o género…',
          hintStyle: MeloopTypography.lexend(
            color: themeCtrl.cardSubtleMutedColor,
            fontSize: 13.5,
          ),
          prefixIcon: Icon(
            Icons.search_rounded,
            size: 20,
            color: themeCtrl.cardMutedColor,
          ),
          prefixIconConstraints: const BoxConstraints(
            minWidth: 44,
            minHeight: 42,
          ),
          suffixIcon: _queryController.text.isEmpty
              ? null
              : IconButton(
                  tooltip: 'Limpiar búsqueda',
                  padding: EdgeInsets.zero,
                  icon: Icon(
                    Icons.close_rounded,
                    size: 18,
                    color: themeCtrl.cardMutedColor,
                  ),
                  onPressed: () {
                    _queryController.clear();
                    _onQueryChanged('');
                  },
                ),
          suffixIconConstraints: const BoxConstraints(
            minWidth: 40,
            minHeight: 42,
          ),
          border: InputBorder.none,
          isCollapsed: true,
          contentPadding: const EdgeInsets.only(right: 12),
        ),
      ),
    );
  }

  Widget _buildTypePills(MeloopThemeController themeCtrl) {
    final accent = themeCtrl.primaryColor;
    return SizedBox(
      height: 36,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        itemCount: _availableTypes.length,
        separatorBuilder: (_, _) => const SizedBox(width: 8),
        itemBuilder: (context, index) {
          final type = _availableTypes[index];
          final selected = index == _selectedTypeIndex;
          return Material(
            color: Colors.transparent,
            child: InkWell(
              onTap: () => _onTypeSelected(index),
              borderRadius: BorderRadius.circular(18),
              child: AnimatedContainer(
                duration: const Duration(milliseconds: 160),
                padding: const EdgeInsets.symmetric(
                  horizontal: 13,
                  vertical: 7,
                ),
                decoration: BoxDecoration(
                  color: selected ? accent : themeCtrl.inputFillColor,
                  borderRadius: BorderRadius.circular(18),
                  border: Border.all(
                    color: selected ? accent : themeCtrl.inputBorderColor,
                  ),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      type.icon,
                      size: 15,
                      color: selected ? Colors.white : themeCtrl.cardMutedColor,
                    ),
                    const SizedBox(width: 6),
                    Text(
                      type.label,
                      style: MeloopTypography.lexend(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: selected
                            ? Colors.white
                            : themeCtrl.cardBodyColor,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final insideDesktopShell = DesktopShellScope.maybeOf(context) != null;
    final themeCtrl = MeloopThemeController.instance;

    return AnimatedBuilder(
      animation: themeCtrl,
      builder: (context, _) {
        final searchBody = Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _buildSearchInput(themeCtrl),
            const SizedBox(height: 12),
            _buildTypePills(themeCtrl),
            const SizedBox(height: 10),
            if (_isLoading)
              LinearProgressIndicator(
                color: themeCtrl.primaryColor,
                backgroundColor: themeCtrl.primaryColor.withValues(alpha: 0.14),
                minHeight: 2.5,
              ),
            Expanded(child: _buildResults(context, themeCtrl)),
          ],
        );

        if (widget.embedded) {
          return searchBody;
        }

        final framedBody = Center(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 22, 20, 22),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 960),
              child: TapeCornerOverlay(
                leftWidth: 140,
                rightWidth: 124,
                child: StackedPaperCard(
                  textureAsset: 'assets/textures/paper.png',
                  padding: const EdgeInsets.fromLTRB(24, 20, 24, 16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (insideDesktopShell) ...[
                        DesktopSubPageBar(title: _appBarTitle),
                        const SizedBox(height: 14),
                      ],
                      Expanded(child: searchBody),
                    ],
                  ),
                ),
              ),
            ),
          ),
        );

        final scaffold = Scaffold(
          backgroundColor: Colors.transparent,
          appBar: insideDesktopShell ? null : _buildBrandedAppBar(themeCtrl),
          body: framedBody,
        );

        return insideDesktopShell
            ? scaffold
            : Stack(
                children: [
                  const Positioned.fill(child: AppBackground()),
                  scaffold,
                ],
              );
      },
    );
  }

  Widget _buildResults(BuildContext context, MeloopThemeController themeCtrl) {
    if (_isLoading && _items.isEmpty) {
      return Center(
        child: CircularProgressIndicator(color: themeCtrl.primaryColor),
      );
    }

    if (!_hasSearched) {
      final hasShortQuery = _queryController.text.trim().isNotEmpty;
      return _MessageState(
        icon: Icons.search_rounded,
        title: hasShortQuery ? 'Escribe un poco más' : '¿Qué quieres escuchar?',
        message: hasShortQuery
            ? 'Escribe al menos 2 caracteres para buscar.'
            : 'Busca canciones, artistas, álbumes y géneros en Meloop.',
      );
    }

    if (_errorMessage != null && _items.isEmpty) {
      return _MessageState(
        icon: Icons.cloud_off_rounded,
        title: 'No pudimos conectar',
        message: _errorMessage!,
        actionLabel: 'Reintentar',
        onAction: () => _loadResults(reset: true),
        isError: true,
      );
    }

    if (!_isLoading && _items.isEmpty) {
      return _MessageState(
        icon: Icons.music_off_rounded,
        title: 'Sin resultados',
        message: 'Sin resultados para «${_queryController.text.trim()}»',
      );
    }

    // En modo exploración de álbumes mostramos la grilla de vinilos de Meloop
    // con portadas reales de Spotify y vinilo animado al pasar el cursor.
    if (widget.embedded &&
        widget.mode == MusicSearchMode.browse &&
        _selectedType.apiType == 'album') {
      return _buildAlbumVinylGrid(context, themeCtrl);
    }

    return ListView.builder(
      padding: EdgeInsets.only(top: 6, bottom: widget.resultsBottomPadding),
      itemCount: _items.length + (_hasMore || _errorMessage != null ? 1 : 0),
      itemBuilder: (context, index) {
        if (index == _items.length) {
          return _buildLoadMoreFooter(themeCtrl);
        }

        final item = _items[index];
        final isSelectionMode = widget.mode != MusicSearchMode.browse;
        return MusicTrackTile(
          track: item,
          trailing: isSelectionMode
              ? Icon(
                  Icons.add_circle_outline_rounded,
                  color: themeCtrl.accentLinkColor,
                )
              : null,
          onTap: () => _handleItemTap(context, item),
        );
      },
    );
  }

  Widget _buildAlbumVinylGrid(
    BuildContext context,
    MeloopThemeController themeCtrl,
  ) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final isCompact = constraints.maxWidth < 560;
        final int columns;
        if (isCompact) {
          columns = 2;
        } else if (constraints.maxWidth >= 780) {
          columns = 5;
        } else if (constraints.maxWidth >= 580) {
          columns = 4;
        } else {
          columns = 3;
        }

        return CustomScrollView(
          slivers: [
            SliverPadding(
              padding: EdgeInsets.fromLTRB(
                isCompact ? 4 : 8,
                8,
                isCompact ? 4 : 12,
                _hasMore || _errorMessage != null
                    ? 12
                    : widget.resultsBottomPadding,
              ),
              sliver: SliverGrid(
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: columns,
                  crossAxisSpacing: 14,
                  mainAxisSpacing: isCompact ? 16 : 22,
                  childAspectRatio: isCompact ? 0.72 : 0.90,
                ),
                delegate: SliverChildBuilderDelegate((context, index) {
                  final album = _items[index];
                  final labelColor =
                      _vinylPalette[album.id.hashCode.abs() %
                          _vinylPalette.length];
                  return _CatalogAlbumVinylCard(
                    key: ValueKey<String>('spotify-album-${album.id}'),
                    track: album,
                    labelColor: labelColor,
                    enableVinylHover: !isCompact,
                    onTap: () => _handleItemTap(context, album),
                  );
                }, childCount: _items.length),
              ),
            ),
            if (_hasMore || _errorMessage != null)
              SliverToBoxAdapter(
                child: Padding(
                  padding: EdgeInsets.only(bottom: widget.resultsBottomPadding),
                  child: _buildLoadMoreFooter(themeCtrl),
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _buildLoadMoreFooter(MeloopThemeController themeCtrl) {
    if (_errorMessage != null) {
      return _MessageState(
        icon: Icons.cloud_off_rounded,
        title: 'No pudimos cargar más resultados',
        message: _errorMessage!,
        actionLabel: 'Reintentar',
        onAction: () => _loadResults(reset: false),
        isError: true,
      );
    }
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 10),
      child: Center(
        child: _isLoadingMore
            ? CircularProgressIndicator(color: themeCtrl.primaryColor)
            : OutlinedButton(
                style: OutlinedButton.styleFrom(
                  foregroundColor: themeCtrl.accentLinkColor,
                  side: BorderSide(color: themeCtrl.inputBorderColor),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(20),
                  ),
                ),
                onPressed: () => _loadResults(reset: false),
                child: Text(
                  'Cargar más',
                  style: MeloopTypography.lexend(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
      ),
    );
  }
}

class _CatalogAlbumVinylCard extends StatefulWidget {
  const _CatalogAlbumVinylCard({
    super.key,
    required this.track,
    required this.labelColor,
    required this.enableVinylHover,
    required this.onTap,
  });

  final MusicTrack track;
  final Color labelColor;
  final bool enableVinylHover;
  final VoidCallback onTap;

  @override
  State<_CatalogAlbumVinylCard> createState() => _CatalogAlbumVinylCardState();
}

class _CatalogAlbumVinylCardState extends State<_CatalogAlbumVinylCard> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    final showVinyl = widget.enableVinylHover && _hovered;

    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: widget.enableVinylHover
          ? (_) => setState(() => _hovered = true)
          : null,
      onExit: widget.enableVinylHover
          ? (_) => setState(() => _hovered = false)
          : null,
      child: GestureDetector(
        onTap: widget.onTap,
        child: LayoutBuilder(
          builder: (context, constraints) {
            final cellWidth = constraints.maxWidth;
            final coverSize = widget.enableVinylHover
                ? cellWidth * 0.74
                : cellWidth;
            final vinylDiameter = coverSize * 0.90;
            final peekOffset = coverSize * 0.39;

            Widget fallbackSleeve() => MeloopImagePlaceholder(
              width: coverSize,
              height: coverSize,
              iconSize: (coverSize * 0.28).clamp(22.0, 46.0),
              backgroundColor: themeCtrl.placeholderBgColor,
              iconColor: themeCtrl.placeholderIconColor,
              borderColor: themeCtrl.placeholderBorderColor,
            );

            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SizedBox(
                  width: cellWidth,
                  height: coverSize,
                  child: Stack(
                    clipBehavior: Clip.none,
                    alignment: Alignment.centerLeft,
                    children: [
                      Positioned(
                        left: (coverSize - vinylDiameter) / 2,
                        child: TweenAnimationBuilder<double>(
                          key: ValueKey<String>(
                            'catalog-vinyl-${widget.track.id}',
                          ),
                          tween: Tween<double>(end: showVinyl ? 1.0 : 0.0),
                          duration: const Duration(milliseconds: 240),
                          curve: Curves.easeOutCubic,
                          builder: (context, progress, child) {
                            if (progress <= 0.01) {
                              return const SizedBox.shrink();
                            }
                            return Transform.translate(
                              offset: Offset(peekOffset * progress, 0),
                              child: Transform.rotate(
                                angle: 0.45 * progress,
                                child: Opacity(
                                  opacity: progress.clamp(0.0, 1.0),
                                  child: child,
                                ),
                              ),
                            );
                          },
                          child: RepaintBoundary(
                            child: CustomPaint(
                              size: Size.square(vinylDiameter),
                              painter: _SimpleVinylPainter(
                                labelColor: widget.labelColor,
                              ),
                            ),
                          ),
                        ),
                      ),
                      AnimatedContainer(
                        duration: const Duration(milliseconds: 220),
                        curve: Curves.easeOutCubic,
                        transform: Matrix4.translationValues(
                          showVinyl ? -3.0 : 0.0,
                          showVinyl ? -2.0 : 0.0,
                          0.0,
                        ),
                        decoration: BoxDecoration(
                          color: themeCtrl.placeholderBgColor,
                          boxShadow: [
                            BoxShadow(
                              color: Colors.black.withValues(
                                alpha: showVinyl ? 0.24 : 0.12,
                              ),
                              blurRadius: showVinyl ? 14 : 7,
                              offset: Offset(0, showVinyl ? 6 : 3),
                            ),
                          ],
                        ),
                        child:
                            widget.track.artworkUrl != null &&
                                widget.track.artworkUrl!.isNotEmpty
                            ? Image.network(
                                widget.track.artworkUrl!,
                                width: coverSize,
                                height: coverSize,
                                fit: BoxFit.cover,
                                errorBuilder: (_, _, _) => fallbackSleeve(),
                              )
                            : fallbackSleeve(),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 8),
                SizedBox(
                  width: coverSize + (widget.enableVinylHover ? 16 : 0),
                  child: Text(
                    widget.track.title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: MeloopTypography.lexend(
                      fontSize: 13,
                      fontWeight: FontWeight.w700,
                      color: themeCtrl.cardTitleColor,
                      height: 1.15,
                    ),
                  ),
                ),
                const SizedBox(height: 1),
                SizedBox(
                  width: coverSize + (widget.enableVinylHover ? 16 : 0),
                  child: Text(
                    widget.track.artist.isEmpty ? 'Álbum' : widget.track.artist,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: MeloopTypography.lexend(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w500,
                      color: themeCtrl.cardMutedColor,
                      height: 1.15,
                    ),
                  ),
                ),
              ],
            );
          },
        ),
      ),
    );
  }
}

class _SimpleVinylPainter extends CustomPainter {
  const _SimpleVinylPainter({required this.labelColor});

  final Color labelColor;

  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width / 2, size.height / 2);
    final radius = size.width / 2;

    canvas.drawCircle(
      center.translate(-2, 3),
      radius,
      Paint()
        ..color = Colors.black.withValues(alpha: 0.28)
        ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 5),
    );
    canvas.drawCircle(center, radius, Paint()..color = const Color(0xFF181E20));

    final groovePaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 0.85
      ..color = Colors.white.withValues(alpha: 0.10);
    for (final factor in const [0.88, 0.78, 0.68, 0.58, 0.48]) {
      canvas.drawCircle(center, radius * factor, groovePaint);
    }

    canvas.drawCircle(center, radius * 0.33, Paint()..color = labelColor);
    canvas.drawCircle(
      center,
      radius * 0.09,
      Paint()..color = const Color(0xFFF3F6F6),
    );
  }

  @override
  bool shouldRepaint(covariant _SimpleVinylPainter oldDelegate) =>
      oldDelegate.labelColor != labelColor;
}

class _MusicSearchType {
  final String label;
  final String apiType;
  final IconData icon;

  const _MusicSearchType(this.label, this.apiType, this.icon);
}

class _MessageState extends StatelessWidget {
  final IconData icon;
  final String? title;
  final String message;
  final String? actionLabel;
  final VoidCallback? onAction;
  final bool isError;

  const _MessageState({
    required this.icon,
    required this.message,
    this.title,
    this.actionLabel,
    this.onAction,
    this.isError = false,
  });

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    return Center(
      child: SingleChildScrollView(
        child: Padding(
          padding: const EdgeInsets.all(20),
          child: Container(
            constraints: const BoxConstraints(maxWidth: 380),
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
                    color: isError
                        ? const Color(0xFFE04848).withValues(alpha: 0.14)
                        : themeCtrl.softBadgeBgColor,
                    borderRadius: BorderRadius.circular(14),
                  ),
                  child: Icon(
                    icon,
                    color: isError
                        ? const Color(0xFFD65353)
                        : themeCtrl.softBadgeFgColor,
                    size: 26,
                  ),
                ),
                const SizedBox(height: 12),
                if (title != null) ...[
                  Text(
                    title!,
                    textAlign: TextAlign.center,
                    style: MeloopTypography.lexend(
                      color: themeCtrl.cardTitleColor,
                      fontSize: 15,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 5),
                ],
                Text(
                  message,
                  textAlign: TextAlign.center,
                  style: MeloopTypography.lexend(
                    color: themeCtrl.cardMutedColor,
                    fontSize: 12.5,
                    height: 1.45,
                  ),
                ),
                if (actionLabel != null && onAction != null) ...[
                  const SizedBox(height: 12),
                  OutlinedButton.icon(
                    onPressed: onAction,
                    icon: const Icon(Icons.refresh_rounded, size: 17),
                    label: Text(
                      actionLabel!,
                      style: MeloopTypography.lexend(
                        fontSize: 12.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: themeCtrl.accentLinkColor,
                      side: BorderSide(color: themeCtrl.inputBorderColor),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(18),
                      ),
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
