import 'dart:async';

import 'package:flutter/material.dart';

import '../features/notifications/presentation/grouped_notification.dart';
import '../features/notifications/presentation/notification_scope.dart';
import '../features/notifications/state/app_notification.dart';
import '../features/notifications/state/notification_controller.dart';
import '../features/posts/post_detail_screen.dart';
import '../features/profile/presentation/profile_screen.dart';
import '../screens/friends_screen.dart';
import '../theme/meloop_theme_controller.dart';
import '../theme/meloop_typography.dart';

class NotificationsMenu extends StatefulWidget {
  const NotificationsMenu({super.key});

  @override
  State<NotificationsMenu> createState() => _NotificationsMenuState();
}

class _NotificationsMenuState extends State<NotificationsMenu> {
  final MenuController _menuController = MenuController();
  bool _showSettings = false;
  String? _hoveredGroupKey;
  int _openGeneration = 0;

  @override
  Widget build(BuildContext context) {
    final notifications = NotificationScope.maybeOf(context);
    if (notifications == null) return const SizedBox(width: 48);
    final themeCtrl = MeloopThemeController.instance;
    final panelWidth = (MediaQuery.sizeOf(context).width - 16).clamp(
      0.0,
      392.0,
    );

    return AnimatedBuilder(
      animation: Listenable.merge([notifications, themeCtrl]),
      builder: (context, _) => MenuAnchor(
        controller: _menuController,
        alignmentOffset: const Offset(0, 6),
        style: const MenuStyle(
          padding: WidgetStatePropertyAll(EdgeInsets.zero),
          elevation: WidgetStatePropertyAll(0),
          backgroundColor: WidgetStatePropertyAll(Colors.transparent),
          surfaceTintColor: WidgetStatePropertyAll(Colors.transparent),
          shadowColor: WidgetStatePropertyAll(Colors.transparent),
        ),
        menuChildren: [
          SizedBox(
            width: panelWidth,
            child: _AnimatedNotificationDropdown(
              key: ValueKey('notif-panel-$_openGeneration'),
              child: _buildPanel(context, notifications, themeCtrl),
            ),
          ),
        ],
        builder: (context, controller, child) => Stack(
          clipBehavior: Clip.none,
          alignment: Alignment.center,
          children: [
            IconButton(
              tooltip: 'Notificaciones',
              icon: _NotificationPulseIcon(
                pulse: notifications.notificationPulse,
              ),
              onPressed: () {
                if (controller.isOpen) {
                  controller.close();
                } else {
                  setState(() {
                    _showSettings = false;
                    _openGeneration++;
                  });
                  controller.open();
                }
              },
            ),
            if (notifications.unreadCount > 0)
              Positioned(
                top: 6,
                right: 6,
                child: IgnorePointer(
                  child: Container(
                    constraints: const BoxConstraints(
                      minWidth: 16,
                      minHeight: 16,
                    ),
                    padding: const EdgeInsets.symmetric(horizontal: 4),
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      color: const Color(0xFFFF5252),
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: Colors.white, width: 1.4),
                      boxShadow: [
                        BoxShadow(
                          color: Colors.black.withValues(alpha: 0.28),
                          blurRadius: 4,
                          offset: const Offset(0, 1),
                        ),
                      ],
                    ),
                    child: Text(
                      notifications.unreadCount > 9
                          ? '9+'
                          : '${notifications.unreadCount}',
                      style: const TextStyle(
                        color: Colors.white,
                        fontSize: 9,
                        fontWeight: FontWeight.w800,
                        height: 1.0,
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _buildPanel(
    BuildContext context,
    NotificationController notifications,
    MeloopThemeController themeCtrl,
  ) {
    final isDark = themeCtrl.isDarkCardStyle;
    final accent = themeCtrl.primaryColor;
    final items = notifications.notifications
        .where(
          (item) => notifications.preference(
            AppNotification.preferenceKey(item.kind),
          ),
        )
        .toList();

    final surfaceColor = isDark
        ? const Color(0xFF151D29)
        : const Color(0xFFFCFEFE);
    final headerBgColor = isDark
        ? const Color(0xFF1C2738)
        : Color.alphaBlend(
            accent.withValues(alpha: 0.08),
            const Color(0xFFF6FBFB),
          );
    final borderColor = isDark
        ? Colors.white.withValues(alpha: 0.16)
        : const Color(0xFF0F2D2A).withValues(alpha: 0.16);
    final dividerColor = isDark
        ? Colors.white.withValues(alpha: 0.10)
        : const Color(0xFF0F2D2A).withValues(alpha: 0.10);
    final titleColor = isDark
        ? const Color(0xFFF4F9FA)
        : const Color(0xFF0E1F1F);

    return Padding(
      // Espacio exterior para que la sombra proyectada nunca quede recortada.
      padding: const EdgeInsets.fromLTRB(12, 6, 12, 18),
      child: Container(
        height: _showSettings ? 414 : 386,
        decoration: BoxDecoration(
          color: surfaceColor,
          borderRadius: BorderRadius.circular(18),
          border: Border.all(color: borderColor, width: 1.3),
          boxShadow: [
            BoxShadow(
              color: Colors.black.withValues(alpha: isDark ? 0.56 : 0.24),
              blurRadius: 28,
              spreadRadius: -2,
              offset: const Offset(0, 14),
            ),
            BoxShadow(
              color: Colors.black.withValues(alpha: isDark ? 0.34 : 0.12),
              blurRadius: 8,
              offset: const Offset(0, 3),
            ),
          ],
        ),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(16.7),
          child: Material(
            color: surfaceColor,
            child: Column(
              children: [
                // Franja superior con acento para separar visualmente el panel
                Container(
                  height: 3.5,
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      colors: [themeCtrl.colorTheme.headerTop, accent],
                    ),
                  ),
                ),
                Container(
                  color: headerBgColor,
                  padding: const EdgeInsets.fromLTRB(14, 10, 8, 10),
                  child: Row(
                    children: [
                      Container(
                        width: 32,
                        height: 32,
                        decoration: BoxDecoration(
                          color: accent.withValues(alpha: isDark ? 0.22 : 0.14),
                          borderRadius: BorderRadius.circular(10),
                        ),
                        child: Icon(
                          _showSettings
                              ? Icons.tune_rounded
                              : Icons.notifications_active_rounded,
                          size: 17,
                          color: isDark ? themeCtrl.accentLinkColor : accent,
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Row(
                          children: [
                            Flexible(
                              child: Text(
                                _showSettings
                                    ? 'Preferencias'
                                    : 'Notificaciones',
                                overflow: TextOverflow.ellipsis,
                                style: MeloopTypography.lexend(
                                  fontSize: 15.5,
                                  fontWeight: FontWeight.w700,
                                  color: titleColor,
                                ),
                              ),
                            ),
                            if (!_showSettings &&
                                notifications.unreadCount > 0) ...[
                              const SizedBox(width: 8),
                              Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 8,
                                  vertical: 2.5,
                                ),
                                decoration: BoxDecoration(
                                  color: accent.withValues(
                                    alpha: isDark ? 0.26 : 0.15,
                                  ),
                                  borderRadius: BorderRadius.circular(12),
                                ),
                                child: Text(
                                  '${notifications.unreadCount} nuevas',
                                  style: MeloopTypography.lexend(
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w700,
                                    color: isDark
                                        ? themeCtrl.accentLinkColor
                                        : const Color(0xFF0E6E60),
                                  ),
                                ),
                              ),
                            ],
                          ],
                        ),
                      ),
                      IconButton(
                        tooltip: _showSettings
                            ? 'Ver notificaciones'
                            : 'Configurar notificaciones',
                        style: IconButton.styleFrom(
                          backgroundColor: isDark
                              ? Colors.white.withValues(alpha: 0.08)
                              : Colors.black.withValues(alpha: 0.045),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(10),
                          ),
                        ),
                        icon: Icon(
                          _showSettings
                              ? Icons.arrow_back_rounded
                              : Icons.tune_rounded,
                          size: 19,
                          color: isDark
                              ? themeCtrl.accentLinkColor
                              : const Color(0xFF146D60),
                        ),
                        onPressed: () =>
                            setState(() => _showSettings = !_showSettings),
                      ),
                    ],
                  ),
                ),
                Divider(height: 1, thickness: 1, color: dividerColor),
                Expanded(
                  child: AnimatedSwitcher(
                    duration: const Duration(milliseconds: 200),
                    switchInCurve: Curves.easeOutCubic,
                    switchOutCurve: Curves.easeInCubic,
                    child: _showSettings
                        ? KeyedSubtree(
                            key: const ValueKey('notif-settings'),
                            child: _settingsPanel(notifications, themeCtrl),
                          )
                        : KeyedSubtree(
                            key: const ValueKey('notif-list'),
                            child: _notificationsList(
                              context,
                              items,
                              notifications,
                              themeCtrl,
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

  Widget _settingsPanel(
    NotificationController notifications,
    MeloopThemeController themeCtrl,
  ) {
    final isDark = themeCtrl.isDarkCardStyle;
    final mutedColor = isDark
        ? const Color(0xFFA5BACB)
        : const Color(0xFF425858);

    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(10, 10, 10, 12),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(8, 2, 8, 8),
            child: Text(
              'Elige qué alertas quieres recibir.',
              style: MeloopTypography.lexend(
                color: mutedColor,
                fontSize: 12,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
          _preferenceSwitch(
            notifications,
            themeCtrl,
            'like',
            'Likes en publicaciones',
            Icons.favorite_rounded,
          ),
          _preferenceSwitch(
            notifications,
            themeCtrl,
            'comment',
            'Comentarios',
            Icons.mode_comment_rounded,
          ),
          _preferenceSwitch(
            notifications,
            themeCtrl,
            'friend',
            'Solicitudes de amistad',
            Icons.person_add_alt_1_rounded,
          ),
          _preferenceSwitch(
            notifications,
            themeCtrl,
            'level',
            'Subidas de nivel',
            Icons.trending_up_rounded,
          ),
          _preferenceSwitch(
            notifications,
            themeCtrl,
            'reward',
            'Recompensas desbloqueadas',
            Icons.card_giftcard_rounded,
          ),
        ],
      ),
    );
  }

  Widget _preferenceSwitch(
    NotificationController notifications,
    MeloopThemeController themeCtrl,
    String key,
    String label,
    IconData icon,
  ) {
    final isDark = themeCtrl.isDarkCardStyle;
    final accent = themeCtrl.primaryColor;
    final labelColor = isDark
        ? const Color(0xFFECF4F7)
        : const Color(0xFF152626);

    return SwitchListTile(
      dense: true,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
      value: notifications.preference(key),
      activeThumbColor: accent,
      activeTrackColor: accent.withValues(alpha: 0.35),
      onChanged: (value) => unawaited(notifications.setPreference(key, value)),
      secondary: Icon(
        icon,
        color: isDark ? themeCtrl.accentLinkColor : const Color(0xFF146D60),
        size: 19,
      ),
      title: Text(
        label,
        style: MeloopTypography.lexend(
          fontSize: 12.8,
          fontWeight: FontWeight.w500,
          color: labelColor,
        ),
      ),
    );
  }

  Widget _notificationsList(
    BuildContext context,
    List<AppNotification> items,
    NotificationController notifications,
    MeloopThemeController themeCtrl,
  ) {
    final isDark = themeCtrl.isDarkCardStyle;
    final accent = themeCtrl.primaryColor;
    final titleColor = isDark
        ? const Color(0xFFF3F8FA)
        : const Color(0xFF102020);
    final detailColor = isDark
        ? const Color(0xFFA2B7C8)
        : const Color(0xFF475C5C);
    final dividerColor = isDark
        ? Colors.white.withValues(alpha: 0.08)
        : const Color(0xFF0F2D2A).withValues(alpha: 0.09);

    final groups = GroupedNotification.group(items);
    if (items.isEmpty) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 32),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 52,
                height: 52,
                decoration: BoxDecoration(
                  color: isDark
                      ? Colors.white.withValues(alpha: 0.07)
                      : accent.withValues(alpha: 0.10),
                  shape: BoxShape.circle,
                ),
                child: Icon(
                  Icons.notifications_none_rounded,
                  size: 28,
                  color: isDark
                      ? const Color(0xFF8FA7BA)
                      : const Color(0xFF3E6F68),
                ),
              ),
              const SizedBox(height: 12),
              Text(
                'No hay notificaciones para mostrar.',
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w600,
                  color: titleColor,
                ),
              ),
              const SizedBox(height: 4),
              Text(
                'Te avisaremos cuando alguien interactúe contigo.',
                textAlign: TextAlign.center,
                style: MeloopTypography.lexend(
                  fontSize: 11.8,
                  color: detailColor,
                ),
              ),
            ],
          ),
        ),
      );
    }

    return ListView.separated(
      primary: false,
      padding: const EdgeInsets.symmetric(vertical: 4),
      itemCount: groups.length,
      separatorBuilder: (_, _) =>
          Divider(height: 1, thickness: 1, color: dividerColor),
      itemBuilder: (context, index) {
        final group = groups[index];
        final item = group.latest;
        final groupKey = group.notifications
            .map((notification) => notification.id)
            .join(':');
        final isDesktop = switch (Theme.of(context).platform) {
          TargetPlatform.windows ||
          TargetPlatform.macOS ||
          TargetPlatform.linux => true,
          _ => false,
        };
        final isHovered = _hoveredGroupKey == groupKey;
        final unreadBg = isDark
            ? accent.withValues(alpha: 0.16)
            : Color.alphaBlend(
                accent.withValues(alpha: 0.11),
                const Color(0xFFF4FCFA),
              );
        final hoverBg = isDark
            ? Colors.white.withValues(alpha: 0.06)
            : Colors.black.withValues(alpha: 0.035);

        final row = MouseRegion(
          onEnter: isDesktop
              ? (_) => setState(() => _hoveredGroupKey = groupKey)
              : null,
          onExit: isDesktop
              ? (_) {
                  if (_hoveredGroupKey == groupKey) {
                    setState(() => _hoveredGroupKey = null);
                  }
                }
              : null,
          child: InkWell(
            onTap: () => _openNotification(context, group, notifications),
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 140),
              decoration: BoxDecoration(
                color: isHovered
                    ? (group.isRead ? hoverBg : unreadBg)
                    : (group.isRead ? Colors.transparent : unreadBg),
                border: Border(
                  left: BorderSide(
                    color: group.isRead ? Colors.transparent : accent,
                    width: 3.5,
                  ),
                ),
              ),
              padding: const EdgeInsets.fromLTRB(12, 12, 14, 12),
              child: Stack(
                children: [
                  Padding(
                    padding: EdgeInsets.only(right: isDesktop ? 24 : 0),
                    child: Row(
                      children: [
                        Container(
                          width: 38,
                          height: 38,
                          decoration: BoxDecoration(
                            color: _iconColor(item.kind)
                                .withValues(alpha: isDark ? 0.22 : 0.14),
                            shape: BoxShape.circle,
                          ),
                          child: Icon(
                            _icon(item.kind),
                            size: 18,
                            color: _iconColor(item.kind),
                          ),
                        ),
                        const SizedBox(width: 11),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                group.title,
                                style: MeloopTypography.lexend(
                                  fontSize: 13,
                                  fontWeight: group.isRead
                                      ? FontWeight.w500
                                      : FontWeight.w700,
                                  color: titleColor,
                                  height: 1.25,
                                ),
                              ),
                              if (item.detail.isNotEmpty) ...[
                                const SizedBox(height: 3),
                                Text(
                                  item.detail,
                                  style: MeloopTypography.lexend(
                                    fontSize: 11.2,
                                    color: detailColor,
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ),
                        if (group.count > 1)
                          Container(
                            margin: const EdgeInsets.only(left: 6),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 7,
                              vertical: 2,
                            ),
                            decoration: BoxDecoration(
                              color: accent.withValues(
                                alpha: isDark ? 0.25 : 0.14,
                              ),
                              borderRadius: BorderRadius.circular(10),
                            ),
                            child: Text(
                              '${group.count}',
                              style: MeloopTypography.lexend(
                                color: isDark
                                    ? themeCtrl.accentLinkColor
                                    : const Color(0xFF0E6E60),
                                fontSize: 11,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                        if (!item.isRead)
                          Padding(
                            padding: const EdgeInsets.only(left: 7),
                            child: Container(
                              width: 8,
                              height: 8,
                              decoration: BoxDecoration(
                                color: accent,
                                shape: BoxShape.circle,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  if (isDesktop)
                    Positioned(
                      top: -6,
                      right: -6,
                      child: AnimatedOpacity(
                        key: ValueKey('notification-dismiss-$groupKey'),
                        opacity: isHovered ? 1 : 0,
                        duration: const Duration(milliseconds: 120),
                        child: IgnorePointer(
                          ignoring: !isHovered,
                          child: IconButton(
                            tooltip: 'Eliminar notificación',
                            visualDensity: VisualDensity.compact,
                            constraints: const BoxConstraints(
                              minWidth: 30,
                              minHeight: 30,
                            ),
                            padding: EdgeInsets.zero,
                            onPressed: () => notifications.dismissNotifications(
                              group.notifications.map((notice) => notice.id),
                            ),
                            icon: Icon(
                              Icons.close_rounded,
                              color: detailColor,
                              size: 17,
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        );
        if (Theme.of(context).platform != TargetPlatform.android) return row;

        return Dismissible(
          key: ValueKey('notification-$groupKey'),
          direction: DismissDirection.horizontal,
          background: _dismissalBackground(Alignment.centerLeft, accent),
          secondaryBackground: _dismissalBackground(
            Alignment.centerRight,
            accent,
          ),
          onDismissed: (_) => notifications.dismissNotifications(
            group.notifications.map((notice) => notice.id),
          ),
          child: row,
        );
      },
    );
  }

  Widget _dismissalBackground(Alignment alignment, Color accent) => Container(
    alignment: alignment,
    padding: const EdgeInsets.symmetric(horizontal: 18),
    color: accent,
    child: const Icon(Icons.delete_outline_rounded, color: Colors.white),
  );

  void _openNotification(
    BuildContext context,
    GroupedNotification group,
    NotificationController notifications,
  ) {
    final item = group.latest;
    for (final notification in group.notifications) {
      notifications.markRead(notification.id);
    }
    _menuController.close();
    if (item.postId != null) {
      Navigator.push(
        context,
        MaterialPageRoute(
          builder: (_) => PostDetailScreen(postId: item.postId!),
        ),
      );
    } else if (item.kind == NotificationKind.friendRequest) {
      Navigator.push(
        context,
        MaterialPageRoute(builder: (_) => const FriendsScreen()),
      );
    } else if (item.kind == NotificationKind.levelUp) {
      Navigator.push(
        context,
        MaterialPageRoute(builder: (_) => const ProfileScreen()),
      );
    } else if (item.kind == NotificationKind.reward) {
      Navigator.push(
        context,
        MaterialPageRoute(
          builder: (_) => const ProfileScreen(openInventory: true),
        ),
      );
    }
  }

  IconData _icon(NotificationKind kind) => switch (kind) {
    NotificationKind.like => Icons.favorite_rounded,
    NotificationKind.comment => Icons.mode_comment_rounded,
    NotificationKind.friendRequest => Icons.person_add_alt_1_rounded,
    NotificationKind.levelUp => Icons.trending_up_rounded,
    NotificationKind.reward => Icons.card_giftcard_rounded,
  };

  Color _iconColor(NotificationKind kind) => switch (kind) {
    NotificationKind.like => const Color(0xFFFF5A5F),
    NotificationKind.comment => const Color(0xFF00AF92),
    NotificationKind.friendRequest => const Color(0xFF4F74FF),
    NotificationKind.levelUp => const Color(0xFFF5A623),
    NotificationKind.reward => const Color(0xFF9C5BFF),
  };
}

class _AnimatedNotificationDropdown extends StatelessWidget {
  const _AnimatedNotificationDropdown({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: 0.0, end: 1.0),
      duration: const Duration(milliseconds: 220),
      curve: Curves.easeOutCubic,
      builder: (context, t, builtChild) {
        return Opacity(
          opacity: t.clamp(0.0, 1.0),
          child: Transform.translate(
            offset: Offset(0, -10.0 * (1.0 - t)),
            child: Transform.scale(
              scale: 0.94 + 0.06 * t,
              alignment: Alignment.topRight,
              child: builtChild,
            ),
          ),
        );
      },
      child: child,
    );
  }
}

class _NotificationPulseIcon extends StatefulWidget {
  const _NotificationPulseIcon({required this.pulse});

  final int pulse;

  @override
  State<_NotificationPulseIcon> createState() => _NotificationPulseIconState();
}

class _NotificationPulseIconState extends State<_NotificationPulseIcon>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 3),
  );

  @override
  void didUpdateWidget(covariant _NotificationPulseIcon oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.pulse != oldWidget.pulse) _controller.forward(from: 0);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => SizedBox(
    width: 30,
    height: 30,
    child: AnimatedBuilder(
      animation: _controller,
      builder: (context, _) => Stack(
        alignment: Alignment.center,
        children: [
          if (_controller.isAnimating)
            CustomPaint(
              size: const Size.square(30),
              painter: _RadarPainter(_controller.value),
            ),
          const Icon(Icons.notifications, color: Colors.white, size: 20),
        ],
      ),
    ),
  );
}

class _RadarPainter extends CustomPainter {
  const _RadarPainter(this.progress);

  final double progress;

  @override
  void paint(Canvas canvas, Size size) {
    for (var wave = 0; wave < 3; wave++) {
      final phase = progress * 3 - wave;
      if (phase < 0 || phase > 1) continue;
      final paint = Paint()
        ..color = const Color(0xFF8FFFE9).withValues(alpha: 1 - phase)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.5;
      canvas.drawCircle(size.center(Offset.zero), 8 + phase * 10, paint);
    }
  }

  @override
  bool shouldRepaint(covariant _RadarPainter oldDelegate) =>
      progress != oldDelegate.progress;
}
