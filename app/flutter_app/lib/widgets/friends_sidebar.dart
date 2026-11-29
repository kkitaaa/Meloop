import 'package:flutter/material.dart';

import '../features/profile/models/profile_customization.dart';
import '../theme/meloop_theme_controller.dart';
import '../theme/meloop_typography.dart';
import 'paper/stacked_paper_card.dart';

class OnlineFriendPreview {
  const OnlineFriendPreview({
    required this.username,
    required this.subtitle,
    this.userId,
    this.avatarUrl,
    this.isOnline = false,
  });

  final String? userId;
  final String username;
  final String subtitle;
  final String? avatarUrl;
  final bool isOnline;
}

class DesktopFriendsSidebar extends StatelessWidget {
  const DesktopFriendsSidebar({
    super.key,
    this.onlineFriends = const [],
    this.isLoadingFriends = false,
    this.friendsError,
    this.onRetryFriends,
    this.onSeeMoreOnlineTap,
    this.onSeeMoreRecommendedTap,
    this.onProfileTap,
  });

  final List<OnlineFriendPreview> onlineFriends;
  final bool isLoadingFriends;
  final String? friendsError;
  final VoidCallback? onRetryFriends;
  final VoidCallback? onSeeMoreOnlineTap;
  final VoidCallback? onSeeMoreRecommendedTap;
  final void Function(String username, String? userId)? onProfileTap;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = MeloopThemeController.instance;
    return AnimatedBuilder(
      animation: themeCtrl,
      builder: (context, _) => Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          _buildFriendsCard(themeCtrl),
          const SizedBox(height: 22),
          _buildDiscoverPeopleCard(themeCtrl),
        ],
      ),
    );
  }

  Widget _buildFriendsCard(MeloopThemeController themeCtrl) {
    final tint = themeCtrl.colorTheme == MeloopColorTheme.meloopTeal
        ? const Color(0xFFD9F7F0)
        : themeCtrl.colorTheme.softCardTint;
    return StackedPaperCard(
      textureAsset: 'assets/textures/paper.png',
      tintColor: tint,
      padding: const EdgeInsets.fromLTRB(16, 18, 16, 16),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            'Tus amigos',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 16.5,
              fontWeight: FontWeight.w600,
              color: themeCtrl.cardTitleColor,
            ),
          ),
          const SizedBox(height: 10),
          Divider(height: 1, thickness: 1, color: themeCtrl.cardDividerColor),
          const SizedBox(height: 12),
          if (isLoadingFriends)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 16),
              child: SizedBox(
                width: 22,
                height: 22,
                child: CircularProgressIndicator(
                  strokeWidth: 2.2,
                  color: themeCtrl.primaryColor,
                ),
              ),
            )
          else if (friendsError != null) ...[
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Text(
                friendsError!,
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  fontSize: 12,
                  color: themeCtrl.cardMutedColor,
                ),
              ),
            ),
            if (onRetryFriends != null)
              TextButton(
                onPressed: onRetryFriends,
                child: const Text('Reintentar'),
              ),
          ] else if (onlineFriends.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(
                'Aún no tienes amigos en tu red. Encuentra cuentas reales en la sección Amigos.',
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  fontSize: 12,
                  color: themeCtrl.cardMutedColor,
                  height: 1.4,
                ),
              ),
            )
          else
            for (final friend in onlineFriends.take(5))
              _ProfilePreviewTile(
                username: friend.username,
                subtitle: friend.subtitle,
                avatarUrl: friend.avatarUrl,
                showOnlineIndicator: friend.isOnline,
                onTap: onProfileTap == null
                    ? null
                    : () => onProfileTap!(friend.username, friend.userId),
              ),
          const SizedBox(height: 6),
          _SidebarActionButton(
            label: onlineFriends.isEmpty ? 'Ir a Amigos' : 'Ver más',
            onPressed: onSeeMoreOnlineTap,
          ),
        ],
      ),
    );
  }

  Widget _buildDiscoverPeopleCard(MeloopThemeController themeCtrl) {
    return StackedPaperCard(
      textureAsset: 'assets/textures/paper.png',
      padding: const EdgeInsets.fromLTRB(16, 18, 16, 16),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            'Encuentra personas',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 16,
              fontWeight: FontWeight.w600,
              color: themeCtrl.cardTitleColor,
            ),
          ),
          const SizedBox(height: 10),
          Divider(height: 1, thickness: 1, color: themeCtrl.cardDividerColor),
          const SizedBox(height: 12),
          Icon(
            Icons.person_search_rounded,
            size: 34,
            color: themeCtrl.primaryColor,
          ),
          const SizedBox(height: 8),
          Text(
            'Busca perfiles reales en Meloop, envía solicitudes y gestiona tus amistades.',
            textAlign: TextAlign.center,
            style: MeloopTypography.lexend(
              fontSize: 12,
              color: themeCtrl.cardMutedColor,
              height: 1.4,
            ),
          ),
          const SizedBox(height: 12),
          _SidebarActionButton(
            label: 'Buscar personas',
            onPressed: onSeeMoreRecommendedTap,
          ),
        ],
      ),
    );
  }
}

class _ProfilePreviewTile extends StatelessWidget {
  const _ProfilePreviewTile({
    required this.username,
    required this.subtitle,
    required this.showOnlineIndicator,
    this.avatarUrl,
    this.onTap,
  });

  final String username;
  final String subtitle;
  final String? avatarUrl;
  final bool showOnlineIndicator;
  final VoidCallback? onTap;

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
        size: 26,
        color: themeCtrl.placeholderIconColor,
      ),
    );

    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      decoration: BoxDecoration(
        color: themeCtrl.innerTileColor,
        borderRadius: BorderRadius.zero,
        border: isDark
            ? Border.all(color: themeCtrl.innerTileBorderColor)
            : null,
        boxShadow: isDark
            ? null
            : [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.06),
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
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
            child: Row(
              children: [
                Container(
                  width: 44,
                  height: 44,
                  padding: const EdgeInsets.all(3),
                  decoration: BoxDecoration(
                    color: isDark
                        ? Colors.white.withValues(alpha: 0.14)
                        : Colors.white,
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
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        username,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: 13.5,
                          fontWeight: FontWeight.w600,
                          color: themeCtrl.cardTitleColor,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: MeloopTypography.lexend(
                          fontSize: 11,
                          color: themeCtrl.cardSubtleMutedColor,
                        ),
                      ),
                    ],
                  ),
                ),
                if (showOnlineIndicator) ...[
                  const SizedBox(width: 8),
                  Container(
                    width: 11,
                    height: 11,
                    decoration: const BoxDecoration(
                      color: Color(0xFF16A34A),
                      shape: BoxShape.circle,
                    ),
                  ),
                  const SizedBox(width: 4),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _SidebarActionButton extends StatelessWidget {
  const _SidebarActionButton({required this.label, this.onPressed});

  final String label;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final accent = MeloopThemeController.instance.primaryColor;
    return ElevatedButton(
      style: ElevatedButton.styleFrom(
        backgroundColor: accent,
        foregroundColor: Colors.white,
        elevation: 0,
        shadowColor: Colors.transparent,
        padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 10),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20)),
      ),
      onPressed: onPressed,
      child: Text(
        label,
        style: MeloopTypography.lexend(
          fontSize: 13,
          fontWeight: FontWeight.w600,
          color: Colors.white,
        ),
      ),
    );
  }
}
