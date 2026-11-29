import 'package:flutter/material.dart';
import 'package:flutter_app/models/music_track.dart';
import 'package:flutter_app/theme/meloop_theme_controller.dart';
import 'package:flutter_app/theme/meloop_typography.dart';
import 'package:flutter_app/widgets/paper/stacked_paper_card.dart';

class MusicTrackTile extends StatelessWidget {
  final MusicTrack track;
  final VoidCallback onTap;
  final Widget? trailing;

  const MusicTrackTile({
    super.key,
    required this.track,
    required this.onTap,
    this.trailing,
  });

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    return AnimatedBuilder(
      animation: themeCtrl,
      builder: (context, _) {
        final isDark = themeCtrl.isDarkCardStyle;
        final subtitle = track.artist.isEmpty
            ? switch (track.type) {
                'artist' => 'Artista',
                'album' => 'Álbum',
                'genre' => 'Género',
                _ => 'Canción',
              }
            : track.artist;

        return Container(
          margin: const EdgeInsets.symmetric(horizontal: 2, vertical: 5),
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
          child: Material(
            color: Colors.transparent,
            child: InkWell(
              onTap: onTap,
              child: Padding(
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 10,
                ),
                child: Row(
                  children: [
                    _buildArtwork(themeCtrl, isDark),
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
                            style: MeloopTypography.lexend(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              color: themeCtrl.cardTitleColor,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            subtitle,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: MeloopTypography.lexend(
                              fontSize: 12,
                              color: themeCtrl.cardMutedColor,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    trailing ??
                        Icon(
                          Icons.chevron_right_rounded,
                          color: themeCtrl.cardSubtleMutedColor,
                          size: 20,
                        ),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _buildArtwork(MeloopThemeController themeCtrl, bool isDark) {
    final fallbackIcon = switch (track.type) {
      'artist' => Icons.person_rounded,
      'album' => Icons.album_rounded,
      'genre' => Icons.category_outlined,
      _ => Icons.music_note_rounded,
    };

    Widget fallback() => Container(
      width: 48,
      height: 48,
      color: themeCtrl.placeholderBgColor,
      child: Icon(fallbackIcon, color: themeCtrl.accentLinkColor, size: 22),
    );

    return Container(
      width: 52,
      height: 52,
      padding: const EdgeInsets.all(2.5),
      decoration: BoxDecoration(
        color: isDark ? Colors.white.withValues(alpha: 0.14) : Colors.white,
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.12),
                  blurRadius: 4,
                  offset: const Offset(0, 1),
                ),
              ],
      ),
      child: track.artworkUrl == null || track.artworkUrl!.isEmpty
          ? (track.type == 'track'
                ? MeloopImagePlaceholder(
                    width: 47,
                    height: 47,
                    iconSize: 20,
                    backgroundColor: themeCtrl.placeholderBgColor,
                    iconColor: themeCtrl.placeholderIconColor,
                    borderColor: null,
                  )
                : fallback())
          : Image.network(
              track.artworkUrl!,
              fit: BoxFit.cover,
              errorBuilder: (context, error, stackTrace) => fallback(),
            ),
    );
  }
}
