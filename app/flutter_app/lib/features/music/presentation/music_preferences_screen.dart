import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_app/core/navigation/desktop_navigation_shell.dart';
import 'package:flutter_app/features/music/presentation/music_search_screen.dart';
import 'package:flutter_app/features/music/presentation/music_track_detail_screen.dart';
import 'package:flutter_app/models/music_preferences.dart';
import 'package:flutter_app/models/music_track.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/theme/meloop_typography.dart';
import 'package:flutter_app/widgets/app_background.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';

class MusicPreferencesScreen extends StatefulWidget {
  final ApiClient? apiClient;

  const MusicPreferencesScreen({super.key, this.apiClient});

  @override
  State<MusicPreferencesScreen> createState() => _MusicPreferencesScreenState();
}

class _MusicPreferencesScreenState extends State<MusicPreferencesScreen> {
  late final ApiClient _apiClient;
  late final bool _ownsApiClient;
  MusicPreferencesData? _preferences;
  bool _isLoading = true;
  String? _errorMessage;
  final Set<String> _pendingChanges = {};

  @override
  void initState() {
    super.initState();
    _apiClient = widget.apiClient ?? ApiClient();
    _ownsApiClient = widget.apiClient == null;
    _loadPreferences();
  }

  @override
  void dispose() {
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  Future<void> _loadPreferences() async {
    setState(() {
      _isLoading = true;
      _errorMessage = null;
    });
    try {
      final response = await _apiClient.getMusicPreferences();
      final preferences = response.data;
      if (preferences == null) {
        throw const ApiException(
          message: 'El servicio no devolvió tus preferencias musicales.',
        );
      }
      if (!mounted) return;
      setState(() {
        _preferences = preferences;
        _isLoading = false;
      });
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _errorMessage = error.message;
        _isLoading = false;
      });
    }
  }

  Future<void> _openMusicSearch(String type) async {
    final selected = await Navigator.of(context).push<MusicTrack>(
      MaterialPageRoute(
        builder: (_) => MusicSearchScreen(
          mode: MusicSearchMode.pickForPreference,
          initialType: type,
          apiClient: _apiClient,
        ),
      ),
    );
    if (selected == null || !mounted) return;
    await _addPreference(
      MusicPreference.fromTrack(selected, type: selected.type),
    );
  }

  Future<void> _openGenrePicker() async {
    final selected = await showDialog<MusicTrack>(
      context: context,
      builder: (_) => _GenreAutocompleteDialog(apiClient: _apiClient),
    );
    if (selected == null || !mounted) return;
    await _addPreference(MusicPreference.fromTrack(selected, type: 'genre'));
  }

  Future<void> _addPreference(MusicPreference preference) async {
    final key = '${preference.type}:${preference.id}';
    if (_pendingChanges.contains(key)) return;
    setState(() => _pendingChanges.add(key));
    try {
      final response = await _apiClient.addMusicPreference(
        type: preference.type,
        itemId: preference.id,
        name: preference.name,
        artworkUrl: preference.artworkUrl,
      );
      if (!mounted) return;
      final updated = response.data;
      setState(() {
        if (updated != null) {
          _preferences = updated;
        } else {
          _preferences = _withPreference(preference, add: true);
        }
        _pendingChanges.remove(key);
      });
      _showMessage('Preferencia agregada.');
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _pendingChanges.remove(key));
      if (error.errorCode == 'ALREADY_EXISTS') {
        _showMessage('Ya está en tus preferencias');
      } else if (error.errorCode == 'PREFERENCE_LIMIT') {
        _showMessage('Llegaste al límite de 30');
        await _loadPreferences();
      } else {
        _showMessage(error.message);
      }
    }
  }

  Future<void> _removePreference(MusicPreference preference) async {
    final themeCtrl = MeloopThemeController.instance;
    final shouldRemove = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(
          'Quitar preferencia',
          style: MeloopTypography.lexend(fontWeight: FontWeight.w700),
        ),
        content: Text(
          '¿Quieres quitar «${preference.name}» de tus preferencias?',
          style: MeloopTypography.lexend(fontSize: 13.5),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancelar'),
          ),
          FilledButton(
            style: FilledButton.styleFrom(
              backgroundColor: themeCtrl.primaryColor,
            ),
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Quitar'),
          ),
        ],
      ),
    );
    if (shouldRemove != true || !mounted) return;

    final key = '${preference.type}:${preference.id}';
    setState(() => _pendingChanges.add(key));
    try {
      final response = await _apiClient.removeMusicPreference(
        type: preference.type,
        itemId: preference.id,
      );
      if (!mounted) return;
      setState(() {
        if (response.data != null) {
          _preferences = response.data;
        } else {
          _preferences = _withPreference(preference, add: false);
        }
        _pendingChanges.remove(key);
      });
      _showMessage('Preferencia quitada.');
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _pendingChanges.remove(key));
      _showMessage(error.message);
    }
  }

  MusicPreferencesData _withPreference(
    MusicPreference preference, {
    required bool add,
  }) {
    final current = _preferences;
    if (current == null) return _emptyPreferences();

    List<MusicPreference> update(List<MusicPreference> items) {
      if (add) {
        if (items.any((item) => item.id == preference.id)) return items;
        return [...items, preference];
      }
      return items.where((item) => item.id != preference.id).toList();
    }

    return MusicPreferencesData(
      songs: preference.type == 'track' ? update(current.songs) : current.songs,
      artists: preference.type == 'artist'
          ? update(current.artists)
          : current.artists,
      genres: preference.type == 'genre'
          ? update(current.genres)
          : current.genres,
      limits: current.limits,
    );
  }

  MusicPreferencesData _emptyPreferences() {
    return const MusicPreferencesData(
      songs: [],
      artists: [],
      genres: [],
      limits: {'track': 30, 'artist': 30, 'genre': 30},
    );
  }

  int _limitFor(String type) => _preferences?.limits[type] ?? 30;

  List<MusicPreference> _itemsFor(String type) {
    final preferences = _preferences;
    if (preferences == null) return const [];
    return switch (type) {
      'track' => preferences.songs,
      'artist' => preferences.artists,
      'genre' => preferences.genres,
      _ => const [],
    };
  }

  void _showMessage(String message) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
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
              'Preferencias musicales',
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

  @override
  Widget build(BuildContext context) {
    final insideDesktopShell = DesktopShellScope.maybeOf(context) != null;
    final themeCtrl = MeloopThemeController.instance;

    return AnimatedBuilder(
      animation: themeCtrl,
      builder: (context, _) {
        final content = _isLoading && _preferences == null
            ? Center(
                child: CircularProgressIndicator(color: themeCtrl.primaryColor),
              )
            : _errorMessage != null && _preferences == null
            ? _buildLoadError(themeCtrl)
            : RefreshIndicator(
                onRefresh: _loadPreferences,
                color: themeCtrl.primaryColor,
                child: ListView(
                  physics: const AlwaysScrollableScrollPhysics(),
                  padding: const EdgeInsets.fromLTRB(2, 6, 2, 16),
                  children: [
                    _buildIntro(themeCtrl),
                    if (_errorMessage != null) ...[
                      const SizedBox(height: 10),
                      _buildRefreshError(themeCtrl),
                    ],
                    const SizedBox(height: 12),
                    _buildSection(
                      themeCtrl: themeCtrl,
                      title: 'Canciones',
                      type: 'track',
                      icon: Icons.music_note_rounded,
                    ),
                    _buildSection(
                      themeCtrl: themeCtrl,
                      title: 'Artistas',
                      type: 'artist',
                      icon: Icons.people_alt_outlined,
                    ),
                    _buildSection(
                      themeCtrl: themeCtrl,
                      title: 'Géneros',
                      type: 'genre',
                      icon: Icons.category_outlined,
                    ),
                  ],
                ),
              );

        final scaffold = Scaffold(
          backgroundColor: Colors.transparent,
          appBar: insideDesktopShell ? null : _buildBrandedAppBar(themeCtrl),
          body: Center(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(20, 14, 20, 14),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 920),
                child: TapeCornerOverlay(
                  leftWidth: 140,
                  rightWidth: 124,
                  child: StackedPaperCard(
                    textureAsset: 'assets/textures/paper.png',
                    padding: const EdgeInsets.fromLTRB(22, 14, 22, 12),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (insideDesktopShell) ...[
                          const DesktopSubPageBar(
                            title: 'Preferencias musicales',
                          ),
                          const SizedBox(height: 10),
                        ],
                        Expanded(child: content),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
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

  Widget _buildIntro(MeloopThemeController themeCtrl) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      decoration: BoxDecoration(
        color: themeCtrl.softBadgeBgColor,
        border: Border.all(color: themeCtrl.innerTileBorderColor),
      ),
      child: Row(
        children: [
          Icon(
            Icons.auto_awesome_rounded,
            color: themeCtrl.softBadgeFgColor,
            size: 22,
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Text(
              'Estas preferencias se usan para sugerirte música y personas afines.',
              style: MeloopTypography.lexend(
                color: themeCtrl.cardBodyColor,
                fontSize: 13,
                height: 1.4,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildRefreshError(MeloopThemeController themeCtrl) {
    final isDark = themeCtrl.isDarkCardStyle;
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: isDark
            ? const Color(0xFFE04848).withValues(alpha: 0.16)
            : const Color(0xFFFFF5F2),
        border: Border.all(
          color: isDark
              ? const Color(0xFFE04848).withValues(alpha: 0.45)
              : const Color(0xFFF2D7CE),
        ),
      ),
      child: Row(
        children: [
          const Icon(Icons.cloud_off_rounded, color: Color(0xFFD65353)),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              _errorMessage!,
              style: MeloopTypography.lexend(
                color: isDark ? Colors.white : const Color(0xFF714B43),
                fontSize: 13,
              ),
            ),
          ),
          IconButton(
            tooltip: 'Reintentar',
            onPressed: _loadPreferences,
            icon: Icon(
              Icons.refresh_rounded,
              color: themeCtrl.cardTitleColor,
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildSection({
    required MeloopThemeController themeCtrl,
    required String title,
    required String type,
    required IconData icon,
  }) {
    final items = _itemsFor(type);
    final limit = _limitFor(type);
    final atLimit = items.length >= limit;
    final isGenre = type == 'genre';
    final isDark = themeCtrl.isDarkCardStyle;

    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.fromLTRB(14, 11, 14, 10),
      decoration: BoxDecoration(
        color: themeCtrl.innerTileColor,
        border: Border.all(color: themeCtrl.innerTileBorderColor),
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.045),
                  blurRadius: 6,
                  offset: const Offset(0, 2),
                ),
              ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                height: 36,
                width: 36,
                decoration: BoxDecoration(
                  color: themeCtrl.softBadgeBgColor,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Icon(
                  icon,
                  color: themeCtrl.softBadgeFgColor,
                  size: 20,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  title,
                  style: MeloopTypography.lexend(
                    color: themeCtrl.cardTitleColor,
                    fontSize: 15.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              Text(
                '${items.length} / $limit',
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardMutedColor,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          if (items.isEmpty)
            Padding(
              padding: const EdgeInsets.fromLTRB(2, 6, 2, 12),
              child: Text(
                'Aún no agregas ${_lowercaseTitle(title)}. Añade tu primera preferencia.',
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardMutedColor,
                  fontSize: 12.5,
                ),
              ),
            )
          else
            for (final item in items) _buildPreferenceTile(item, themeCtrl),
          Align(
            alignment: Alignment.centerRight,
            child: OutlinedButton.icon(
              onPressed: atLimit || _isLoading
                  ? null
                  : () => isGenre ? _openGenrePicker() : _openMusicSearch(type),
              icon: const Icon(Icons.add_rounded, size: 17),
              label: Text(
                atLimit ? 'Límite alcanzado' : 'Agregar',
                style: MeloopTypography.lexend(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              style: OutlinedButton.styleFrom(
                foregroundColor: themeCtrl.softBadgeFgColor,
                backgroundColor: themeCtrl.softBadgeBgColor,
                disabledForegroundColor: themeCtrl.cardSubtleMutedColor,
                side: BorderSide(
                  color: isDark
                      ? themeCtrl.colorTheme.headerTop.withValues(alpha: 0.4)
                      : themeCtrl.colorTheme.gridLine,
                ),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(18),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildPreferenceTile(
    MusicPreference preference,
    MeloopThemeController themeCtrl,
  ) {
    final key = '${preference.type}:${preference.id}';
    final isPending = _pendingChanges.contains(key);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        children: [
          if (preference.artworkUrl != null && preference.type != 'genre')
            Image.network(
              preference.artworkUrl!,
              width: 38,
              height: 38,
              fit: BoxFit.cover,
              errorBuilder: (_, _, _) =>
                  _preferenceFallback(preference.type, themeCtrl),
            )
          else
            _preferenceFallback(preference.type, themeCtrl),
          const SizedBox(width: 10),
          Expanded(
            child: InkWell(
              onTap: preference.type == 'genre'
                  ? null
                  : () => Navigator.push(
                      context,
                      MaterialPageRoute<void>(
                        builder: (_) => MusicDetailScreen(
                          type: preference.type,
                          spotifyId: preference.id,
                          apiClient: _apiClient,
                        ),
                      ),
                    ),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  preference.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: MeloopTypography.lexend(
                    color: themeCtrl.cardTitleColor,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ),
          ),
          IconButton(
            tooltip: 'Quitar ${preference.name}',
            onPressed: isPending ? null : () => _removePreference(preference),
            icon: isPending
                ? SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(
                      strokeWidth: 2,
                      color: themeCtrl.primaryColor,
                    ),
                  )
                : const Icon(Icons.close_rounded, size: 19),
            color: themeCtrl.cardMutedColor,
          ),
        ],
      ),
    );
  }

  Widget _preferenceFallback(String type, MeloopThemeController themeCtrl) {
    final icon = switch (type) {
      'artist' => Icons.person_rounded,
      'genre' => Icons.category_outlined,
      _ => Icons.music_note_rounded,
    };
    return Container(
      width: 38,
      height: 38,
      color: themeCtrl.placeholderBgColor,
      child: Icon(icon, color: themeCtrl.accentLinkColor, size: 19),
    );
  }

  String _lowercaseTitle(String title) => switch (title) {
    'Canciones' => 'canciones',
    'Artistas' => 'artistas',
    _ => 'géneros',
  };

  Widget _buildLoadError(MeloopThemeController themeCtrl) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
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
              Icon(
                Icons.cloud_off_rounded,
                color: themeCtrl.accentLinkColor,
                size: 40,
              ),
              const SizedBox(height: 12),
              Text(
                'No pudimos cargar tus preferencias',
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardTitleColor,
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                ),
                textAlign: TextAlign.center,
              ),
              const SizedBox(height: 6),
              Text(
                _errorMessage ?? 'Intenta nuevamente.',
                style: MeloopTypography.lexend(
                  color: themeCtrl.cardMutedColor,
                  fontSize: 12.5,
                ),
                textAlign: TextAlign.center,
              ),
              const SizedBox(height: 12),
              OutlinedButton.icon(
                onPressed: _loadPreferences,
                style: OutlinedButton.styleFrom(
                  foregroundColor: themeCtrl.accentLinkColor,
                  side: BorderSide(color: themeCtrl.inputBorderColor),
                ),
                icon: const Icon(Icons.refresh_rounded, size: 18),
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
      ),
    );
  }
}

class _GenreAutocompleteDialog extends StatefulWidget {
  final ApiClient apiClient;

  const _GenreAutocompleteDialog({required this.apiClient});

  @override
  State<_GenreAutocompleteDialog> createState() =>
      _GenreAutocompleteDialogState();
}

class _GenreAutocompleteDialogState extends State<_GenreAutocompleteDialog> {
  final TextEditingController _controller = TextEditingController();
  Timer? _debounce;
  CancelToken? _cancelToken;
  List<MusicTrack> _genres = const [];
  bool _isLoading = false;
  String? _errorMessage;

  @override
  void dispose() {
    _debounce?.cancel();
    _cancelToken?.cancel('El selector de géneros se cerró.');
    _controller.dispose();
    super.dispose();
  }

  void _onQueryChanged(String query) {
    _debounce?.cancel();
    _cancelToken?.cancel('Cambió la búsqueda de géneros.');
    if (query.trim().length < 2) {
      setState(() {
        _genres = const [];
        _isLoading = false;
        _errorMessage = null;
      });
      return;
    }
    _debounce = Timer(
      const Duration(milliseconds: 300),
      () => _searchGenres(query.trim()),
    );
  }

  Future<void> _searchGenres(String query) async {
    final token = CancelToken();
    _cancelToken = token;
    setState(() {
      _isLoading = true;
      _errorMessage = null;
    });
    try {
      final response = await widget.apiClient.searchMusicTracks(
        query,
        type: 'genre',
        cancelToken: token,
      );
      if (!mounted || token.isCancelled) return;
      setState(() {
        _genres = response.data?.items ?? const [];
        _isLoading = false;
      });
    } on DioException catch (error) {
      if (CancelToken.isCancel(error) || !mounted) return;
      setState(() {
        _errorMessage = error.message ?? 'No se pudieron cargar los géneros.';
        _isLoading = false;
      });
    } on ApiException catch (error) {
      if (!mounted || token.isCancelled) return;
      setState(() {
        _errorMessage = error.message;
        _isLoading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    return AlertDialog(
      title: Text(
        'Agregar género',
        style: MeloopTypography.lexend(fontWeight: FontWeight.w700),
      ),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: _controller,
              autofocus: true,
              onChanged: _onQueryChanged,
              style: MeloopTypography.lexend(fontSize: 13.5),
              decoration: InputDecoration(
                hintText: 'Escribe para buscar géneros',
                hintStyle: MeloopTypography.lexend(fontSize: 13),
                prefixIcon: Icon(
                  Icons.search_rounded,
                  color: themeCtrl.primaryColor,
                ),
                border: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(18),
                ),
                focusedBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(18),
                  borderSide: BorderSide(
                    color: themeCtrl.primaryColor,
                    width: 1.5,
                  ),
                ),
              ),
            ),
            const SizedBox(height: 8),
            if (_isLoading)
              LinearProgressIndicator(color: themeCtrl.primaryColor),
            if (_errorMessage != null)
              Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  _errorMessage!,
                  style: MeloopTypography.lexend(
                    fontSize: 12.5,
                    color: Theme.of(context).colorScheme.error,
                  ),
                ),
              )
            else if (_controller.text.trim().length < 2)
              Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  'Escribe al menos 2 caracteres.',
                  style: MeloopTypography.lexend(fontSize: 12.5),
                ),
              )
            else if (!_isLoading && _genres.isEmpty)
              Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  'No encontramos géneros con ese nombre.',
                  style: MeloopTypography.lexend(fontSize: 12.5),
                ),
              )
            else
              Flexible(
                child: ListView.builder(
                  shrinkWrap: true,
                  itemCount: _genres.length,
                  itemBuilder: (context, index) {
                    final genre = _genres[index];
                    return ListTile(
                      leading: Icon(
                        Icons.category_outlined,
                        color: themeCtrl.primaryColor,
                      ),
                      title: Text(
                        genre.title,
                        style: MeloopTypography.lexend(fontSize: 13.5),
                      ),
                      onTap: () => Navigator.pop(context, genre),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancelar'),
        ),
      ],
    );
  }
}
