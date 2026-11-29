import 'package:flutter/material.dart';
import 'package:flutter_app/core/navigation/desktop_navigation_shell.dart';
import 'package:flutter_app/features/music/presentation/music_track_tile.dart';
import 'package:flutter_app/models/music_detail.dart';
import 'package:flutter_app/models/music_track.dart';
import 'package:flutter_app/services/api_client.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/theme/meloop_typography.dart';
import 'package:flutter_app/widgets/app_background.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';
import 'package:url_launcher/url_launcher.dart';

class MusicDetailScreen extends StatefulWidget {
  final String type;
  final String spotifyId;
  final ApiClient? apiClient;

  const MusicDetailScreen({
    super.key,
    required this.type,
    required this.spotifyId,
    this.apiClient,
  });

  @override
  State<MusicDetailScreen> createState() => _MusicDetailScreenState();
}

class _MusicDetailScreenState extends State<MusicDetailScreen> {
  late final ApiClient _apiClient;
  late final bool _ownsApiClient;
  MusicDetail? _detail;
  bool _isLoading = true;
  bool _isCheckingPreference = false;
  bool _isAddingPreference = false;
  bool _isInPreferences = false;
  String? _errorMessage;
  String? _preferenceError;

  String get _normalizedType => switch (widget.type) {
    'track' || 'tracks' => 'track',
    'artist' || 'artists' => 'artist',
    'album' || 'albums' => 'album',
    _ => widget.type,
  };

  bool get _supportsPreferences =>
      _normalizedType == 'track' || _normalizedType == 'artist';

  @override
  void initState() {
    super.initState();
    _apiClient = widget.apiClient ?? ApiClient();
    _ownsApiClient = widget.apiClient == null;
    _loadDetail();
  }

  @override
  void dispose() {
    if (_ownsApiClient) _apiClient.close();
    super.dispose();
  }

  Future<void> _loadDetail() async {
    setState(() {
      _isLoading = true;
      _errorMessage = null;
      _preferenceError = null;
    });
    try {
      final response = await _apiClient.getMusicDetail(
        type: _normalizedType,
        spotifyId: widget.spotifyId,
      );
      final detail = response.data;
      if (detail == null) {
        throw const ApiException(
          message: 'El servicio de música no devolvió el detalle.',
        );
      }
      if (!mounted) return;
      setState(() {
        _detail = detail;
        _isLoading = false;
      });
      if (_supportsPreferences) await _loadPreferenceStatus();
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _errorMessage = _detailErrorMessage(error);
        _isLoading = false;
      });
    }
  }

  String _detailErrorMessage(ApiException error) {
    if (error.statusCode == 404) return 'Este contenido ya no está disponible';
    if (error.statusCode == 503 || error.errorCode == 'MUSIC_UNAVAILABLE') {
      return 'Spotify no está disponible. Intenta nuevamente en unos minutos.';
    }
    return error.message;
  }

  Future<void> _loadPreferenceStatus() async {
    setState(() {
      _isCheckingPreference = true;
      _preferenceError = null;
    });
    try {
      final response = await _apiClient.getMusicPreferences();
      final data = response.data;
      if (data == null) {
        throw const ApiException(
          message: 'No se pudo consultar el estado de tus preferencias.',
        );
      }
      final isInPreferences = switch (_normalizedType) {
        'track' => data.songs.any((item) => item.id == widget.spotifyId),
        'artist' => data.artists.any((item) => item.id == widget.spotifyId),
        _ => false,
      };
      if (!mounted) return;
      setState(() {
        _isInPreferences = isInPreferences;
        _isCheckingPreference = false;
      });
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() {
        _preferenceError = error.message;
        _isCheckingPreference = false;
      });
    }
  }

  Future<void> _addToPreferences() async {
    final detail = _detail;
    if (detail == null || !_supportsPreferences || _isAddingPreference) return;
    setState(() => _isAddingPreference = true);
    try {
      await _apiClient.addMusicPreference(
        type: _normalizedType,
        itemId: detail.id,
        name: detail.name,
        artworkUrl: detail.artworkUrl,
      );
      if (!mounted) return;
      setState(() {
        _isInPreferences = true;
        _isAddingPreference = false;
        _preferenceError = null;
      });
    } on ApiException catch (error) {
      if (!mounted) return;
      setState(() => _isAddingPreference = false);
      if (error.errorCode == 'ALREADY_EXISTS') {
        setState(() => _isInPreferences = true);
        _showMessage('Ya está en tus preferencias');
      } else if (error.errorCode == 'PREFERENCE_LIMIT') {
        _showMessage('Llegaste al límite de 30');
      } else {
        _showMessage(error.message);
      }
    }
  }

  Future<void> _openInSpotify() async {
    final url = _detail?.externalUrl;
    final uri = url == null ? null : Uri.tryParse(url);
    if (uri == null || !_isSupportedSpotifyUrl(uri)) {
      _showMessage('No hay un enlace válido de Spotify para este contenido.');
      return;
    }
    try {
      final launched = await launchUrl(
        uri,
        mode: LaunchMode.externalApplication,
      );
      if (!launched && mounted) {
        _showMessage('No se pudo abrir Spotify en este dispositivo.');
      }
    } on Exception catch (error) {
      if (mounted) _showMessage('No se pudo abrir Spotify: $error');
    }
  }

  bool _isSupportedSpotifyUrl(Uri uri) {
    final host = uri.host.toLowerCase();
    return uri.scheme == 'https' &&
        (host == 'spotify.com' ||
            host.endsWith('.spotify.com') ||
            host == 'spotify.link');
  }

  void _showMessage(String message) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
  }

  String get _title => switch (_normalizedType) {
    'artist' => 'Ficha del artista',
    'album' => 'Ficha del álbum',
    _ => 'Ficha musical',
  };

  String get _typeBadgeLabel => switch (_normalizedType) {
    'artist' => 'ARTISTA',
    'album' => 'ÁLBUM',
    _ => 'CANCIÓN',
  };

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
              _title,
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
        final scaffold = Scaffold(
          backgroundColor: Colors.transparent,
          appBar: insideDesktopShell ? null : _buildBrandedAppBar(themeCtrl),
          body: Center(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(20, 22, 20, 22),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 920),
                child: TapeCornerOverlay(
                  leftWidth: 140,
                  rightWidth: 124,
                  child: StackedPaperCard(
                    textureAsset: 'assets/textures/paper.png',
                    padding: const EdgeInsets.fromLTRB(24, 20, 24, 18),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (insideDesktopShell) ...[
                          DesktopSubPageBar(title: _title),
                          const SizedBox(height: 12),
                        ],
                        Expanded(
                          child: _isLoading
                              ? _buildSkeleton(themeCtrl)
                              : _errorMessage != null
                              ? _buildError(themeCtrl)
                              : _buildContent(_detail!, themeCtrl),
                        ),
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

  Widget _buildSkeleton(MeloopThemeController themeCtrl) {
    final shimmer = themeCtrl.placeholderBgColor;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Align(
          child: Container(
            width: 210,
            height: 210,
            decoration: BoxDecoration(
              color: shimmer,
              borderRadius: BorderRadius.circular(4),
            ),
          ),
        ),
        const SizedBox(height: 24),
        Center(
          child: Container(
            height: 22,
            width: 210,
            decoration: BoxDecoration(
              color: shimmer,
              borderRadius: BorderRadius.circular(10),
            ),
          ),
        ),
        const SizedBox(height: 12),
        Center(
          child: Container(
            height: 16,
            width: 150,
            decoration: BoxDecoration(
              color: shimmer,
              borderRadius: BorderRadius.circular(10),
            ),
          ),
        ),
        const SizedBox(height: 28),
        Container(
          height: 48,
          decoration: BoxDecoration(
            color: shimmer,
            borderRadius: BorderRadius.circular(24),
          ),
        ),
      ],
    );
  }

  Widget _buildError(MeloopThemeController themeCtrl) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: _StateCard(
          icon: Icons.cloud_off_rounded,
          title: 'No pudimos cargar la ficha',
          message: _errorMessage!,
          action: OutlinedButton.icon(
            onPressed: _loadDetail,
            icon: const Icon(Icons.refresh_rounded, size: 18),
            label: Text(
              'Reintentar',
              style: MeloopTypography.lexend(
                fontSize: 13,
                fontWeight: FontWeight.w600,
              ),
            ),
            style: OutlinedButton.styleFrom(
              foregroundColor: themeCtrl.accentLinkColor,
              side: BorderSide(color: themeCtrl.inputBorderColor),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(20),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildContent(MusicDetail detail, MeloopThemeController themeCtrl) {
    return ListView(
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(12, 16, 12, 24),
      children: [
        Center(child: _buildArtwork(detail, themeCtrl)),
        const SizedBox(height: 18),
        Center(
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 3),
            decoration: BoxDecoration(
              color: themeCtrl.softBadgeBgColor,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Text(
              _typeBadgeLabel,
              style: MeloopTypography.lexend(
                fontSize: 10.5,
                fontWeight: FontWeight.w700,
                color: themeCtrl.softBadgeFgColor,
                letterSpacing: 1.1,
              ),
            ),
          ),
        ),
        const SizedBox(height: 10),
        Text(
          detail.name,
          textAlign: TextAlign.center,
          style: MeloopTypography.lexend(
            color: themeCtrl.cardTitleColor,
            fontSize: 24,
            fontWeight: FontWeight.w700,
            height: 1.2,
          ),
        ),
        if (detail.artist?.isNotEmpty == true) ...[
          const SizedBox(height: 6),
          Text(
            detail.artist!,
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              color: themeCtrl.accentLinkColor,
              fontSize: 15,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
        if (detail.album?.isNotEmpty == true) ...[
          const SizedBox(height: 4),
          Text(
            detail.album!,
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              color: themeCtrl.cardMutedColor,
              fontSize: 13,
            ),
          ),
        ],
        if (detail.genres.isNotEmpty) ...[
          const SizedBox(height: 16),
          Wrap(
            alignment: WrapAlignment.center,
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final genre in detail.genres)
                Chip(
                  label: Text(genre),
                  backgroundColor: themeCtrl.softBadgeBgColor,
                  side: BorderSide(color: themeCtrl.innerTileBorderColor),
                  labelStyle: MeloopTypography.lexend(
                    color: themeCtrl.softBadgeFgColor,
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                ),
            ],
          ),
        ],
        if (_supportsPreferences) ...[
          const SizedBox(height: 22),
          if (_preferenceError != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: TextButton.icon(
                onPressed: _loadPreferenceStatus,
                style: TextButton.styleFrom(
                  foregroundColor: themeCtrl.accentLinkColor,
                ),
                icon: const Icon(Icons.refresh_rounded, size: 18),
                label: Text(
                  'No pudimos consultar tus preferencias. Reintentar',
                  style: MeloopTypography.lexend(fontSize: 12.5),
                ),
              ),
            ),
          SizedBox(
            height: 48,
            child: FilledButton.icon(
              onPressed:
                  _isInPreferences ||
                      _isCheckingPreference ||
                      _isAddingPreference
                  ? null
                  : _addToPreferences,
              icon: _isCheckingPreference || _isAddingPreference
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(
                        strokeWidth: 2,
                        color: Colors.white,
                      ),
                    )
                  : Icon(
                      _isInPreferences
                          ? Icons.check_rounded
                          : Icons.library_add_rounded,
                    ),
              label: Text(
                _isInPreferences
                    ? 'En tus preferencias'
                    : 'Agregar a mis preferencias',
                style: MeloopTypography.lexend(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w600,
                  color: Colors.white,
                ),
              ),
              style: FilledButton.styleFrom(
                backgroundColor: themeCtrl.primaryColor,
                disabledBackgroundColor: themeCtrl.primaryColor.withValues(
                  alpha: 0.45,
                ),
                foregroundColor: Colors.white,
                disabledForegroundColor: Colors.white,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(24),
                ),
              ),
            ),
          ),
        ],
        const SizedBox(height: 12),
        SizedBox(
          height: 48,
          child: OutlinedButton.icon(
            onPressed: detail.externalUrl == null ? null : _openInSpotify,
            icon: const Icon(Icons.open_in_new_rounded, size: 19),
            label: Text(
              'Abrir en Spotify',
              style: MeloopTypography.lexend(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
              ),
            ),
            style: OutlinedButton.styleFrom(
              foregroundColor: themeCtrl.accentLinkColor,
              side: BorderSide(color: themeCtrl.inputBorderColor),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(24),
              ),
            ),
          ),
        ),
        if (_normalizedType == 'album' && detail.tracks.isNotEmpty) ...[
          const SizedBox(height: 24),
          Divider(height: 1, color: themeCtrl.cardDividerColor),
          const SizedBox(height: 16),
          Text(
            'Canciones del álbum',
            style: MeloopTypography.lexend(
              color: themeCtrl.cardTitleColor,
              fontSize: 16.5,
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 8),
          for (final track in detail.tracks)
            MusicTrackTile(track: track, onTap: () => _openNestedDetail(track)),
        ],
      ],
    );
  }

  Widget _buildArtwork(MusicDetail detail, MeloopThemeController themeCtrl) {
    final image = detail.artworkUrl;
    const coverSize = 196.0;
    final sleeve = Container(
      width: coverSize,
      height: coverSize,
      decoration: BoxDecoration(
        color: themeCtrl.placeholderBgColor,
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.22),
            blurRadius: 16,
            offset: const Offset(0, 6),
          ),
        ],
      ),
      child: image == null || image.isEmpty
          ? _artworkFallback(themeCtrl)
          : Image.network(
              image,
              fit: BoxFit.cover,
              errorBuilder: (_, _, _) => _artworkFallback(themeCtrl),
            ),
    );

    if (_normalizedType == 'album') {
      const vinylDiameter = coverSize * 0.88;
      return SizedBox(
        width: coverSize + vinylDiameter * 0.42,
        height: coverSize,
        child: Stack(
          clipBehavior: Clip.none,
          alignment: Alignment.centerLeft,
          children: [
            Positioned(
              right: 0,
              child: RepaintBoundary(
                child: CustomPaint(
                  size: const Size.square(vinylDiameter),
                  painter: _DetailVinylPainter(
                    labelColor: themeCtrl.primaryColor,
                  ),
                ),
              ),
            ),
            Positioned(left: 0, child: sleeve),
          ],
        ),
      );
    }

    return sleeve;
  }

  Widget _artworkFallback(MeloopThemeController themeCtrl) {
    final icon = switch (_normalizedType) {
      'artist' => Icons.person_rounded,
      'album' => Icons.album_rounded,
      _ => Icons.music_note_rounded,
    };
    return ColoredBox(
      color: themeCtrl.placeholderBgColor,
      child: Icon(icon, size: 84, color: themeCtrl.accentLinkColor),
    );
  }

  void _openNestedDetail(MusicTrack track) {
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => MusicDetailScreen(
          type: 'track',
          spotifyId: track.id,
          apiClient: _apiClient,
        ),
      ),
    );
  }
}

class _DetailVinylPainter extends CustomPainter {
  const _DetailVinylPainter({required this.labelColor});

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
  bool shouldRepaint(covariant _DetailVinylPainter oldDelegate) =>
      oldDelegate.labelColor != labelColor;
}

class MusicTrackDetailScreen extends StatelessWidget {
  final MusicTrack track;
  final ApiClient? apiClient;

  const MusicTrackDetailScreen({
    super.key,
    required this.track,
    this.apiClient,
  });

  @override
  Widget build(BuildContext context) {
    return MusicDetailScreen(
      type: track.type,
      spotifyId: track.id,
      apiClient: apiClient,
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
    return Container(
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
    );
  }
}
