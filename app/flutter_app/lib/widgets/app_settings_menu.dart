import 'package:flutter/material.dart';

import '../features/music/presentation/music_preferences_screen.dart';
import '../features/profile/models/profile_customization.dart';
import '../features/profile/presentation/blocked_users_screen.dart';
import '../features/settings/presentation/account_settings_screen.dart';
import '../services/api_client.dart';
import '../theme/meloop_theme_controller.dart';
import '../theme/meloop_typography.dart';
import 'paper/stacked_paper_card.dart';
import 'session_logout.dart';

enum _AppSettingsAction {
  accountSettings,
  musicPreferences,
  blockedUsers,
  logout,
}

class AppSettingsMenu extends StatefulWidget {
  const AppSettingsMenu({super.key, this.apiClient});

  final ApiClient? apiClient;

  @override
  State<AppSettingsMenu> createState() => _AppSettingsMenuState();
}

class _AppSettingsMenuState extends State<AppSettingsMenu> {
  final MenuController _menuController = MenuController();

  Future<void> _selectAction(_AppSettingsAction action) async {
    _menuController.close();
    if (action == _AppSettingsAction.logout) {
      await SessionLogout.perform(context, apiClient: widget.apiClient);
      return;
    }

    final screen = switch (action) {
      _AppSettingsAction.accountSettings => AccountSettingsScreen(
        apiClient: widget.apiClient,
      ),
      _AppSettingsAction.musicPreferences => MusicPreferencesScreen(
        apiClient: widget.apiClient,
      ),
      _AppSettingsAction.blockedUsers => const BlockedUsersScreen(),
      _AppSettingsAction.logout => const SizedBox.shrink(),
    };
    if (!mounted) return;
    await Navigator.push(
      context,
      MaterialPageRoute<void>(builder: (_) => screen),
    );
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: MeloopThemeController.instance,
      builder: (context, _) {
        final themeCtrl = MeloopThemeController.instance;
        final isDark = themeCtrl.isDarkCardStyle;
        final accent = themeCtrl.accentLinkColor;
        final textColor = themeCtrl.cardTitleColor;
        final currentMode = themeCtrl.ownConfig.appearanceMode;

        return MenuAnchor(
          controller: _menuController,
          style: const MenuStyle(
            padding: WidgetStatePropertyAll(EdgeInsets.zero),
            elevation: WidgetStatePropertyAll(0),
            backgroundColor: WidgetStatePropertyAll(Colors.transparent),
            surfaceTintColor: WidgetStatePropertyAll(Colors.transparent),
            shadowColor: WidgetStatePropertyAll(Colors.transparent),
          ),
          menuChildren: [
            SizedBox(
              width: 268,
              child: StackedPaperCard(
                backAngleDegrees: 1.0,
                paperShadowBlur: 16,
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: Material(
                  color: Colors.transparent,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Padding(
                        padding: const EdgeInsets.fromLTRB(14, 6, 14, 8),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Icon(
                                  isDark
                                      ? Icons.dark_mode_rounded
                                      : Icons.light_mode_rounded,
                                  size: 16,
                                  color: accent,
                                ),
                                const SizedBox(width: 8),
                                Text(
                                  'Apariencia',
                                  style: MeloopTypography.lexend(
                                    fontSize: 12.5,
                                    fontWeight: FontWeight.w700,
                                    color: textColor,
                                  ),
                                ),
                              ],
                            ),
                            const SizedBox(height: 8),
                            Container(
                              padding: const EdgeInsets.all(3),
                              decoration: BoxDecoration(
                                color: isDark
                                    ? Colors.white.withValues(alpha: 0.06)
                                    : const Color(0xFFF0F5F4),
                                borderRadius: BorderRadius.circular(10),
                                border: Border.all(
                                  color: themeCtrl.innerTileBorderColor,
                                ),
                              ),
                              child: Row(
                                children: [
                                  for (final mode
                                      in MeloopAppearanceMode.values)
                                    Expanded(
                                      child: Material(
                                        color: currentMode == mode
                                            ? themeCtrl.primaryColor
                                            : Colors.transparent,
                                        borderRadius: BorderRadius.circular(8),
                                        child: InkWell(
                                          borderRadius: BorderRadius.circular(
                                            8,
                                          ),
                                          onTap: () => MeloopThemeController
                                              .instance
                                              .setAppearanceMode(mode),
                                          child: Padding(
                                            padding: const EdgeInsets.symmetric(
                                              horizontal: 4,
                                              vertical: 6,
                                            ),
                                            child: Text(
                                              mode.label,
                                              textAlign: TextAlign.center,
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: MeloopTypography.lexend(
                                                fontSize: 11,
                                                fontWeight: currentMode == mode
                                                    ? FontWeight.w700
                                                    : FontWeight.w500,
                                                color: currentMode == mode
                                                    ? Colors.white
                                                    : themeCtrl.cardBodyColor,
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                    ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                      Divider(
                        height: 8,
                        thickness: 1,
                        indent: 14,
                        endIndent: 14,
                        color: themeCtrl.cardDividerColor,
                      ),
                      _SettingsPaperMenuItem(
                        icon: Icons.manage_accounts_rounded,
                        iconColor: accent,
                        label: 'Configuración de cuenta',
                        textColor: textColor,
                        onTap: () =>
                            _selectAction(_AppSettingsAction.accountSettings),
                      ),
                      _SettingsPaperMenuItem(
                        icon: Icons.queue_music_rounded,
                        iconColor: accent,
                        label: 'Preferencias musicales',
                        textColor: textColor,
                        onTap: () =>
                            _selectAction(_AppSettingsAction.musicPreferences),
                      ),
                      _SettingsPaperMenuItem(
                        icon: Icons.block_rounded,
                        iconColor: accent,
                        label: 'Usuarios bloqueados',
                        textColor: textColor,
                        onTap: () =>
                            _selectAction(_AppSettingsAction.blockedUsers),
                      ),
                      Divider(
                        height: 10,
                        thickness: 1,
                        indent: 14,
                        endIndent: 14,
                        color: themeCtrl.cardDividerColor,
                      ),
                      _SettingsPaperMenuItem(
                        icon: Icons.logout_rounded,
                        iconColor: const Color(0xFFE05252),
                        label: 'Cerrar sesión',
                        textColor: const Color(0xFFE05252),
                        onTap: () => _selectAction(_AppSettingsAction.logout),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
          builder: (context, controller, child) => IconButton(
            tooltip: 'Ajustes',
            icon: const Icon(Icons.settings, color: Colors.white),
            onPressed: () =>
                controller.isOpen ? controller.close() : controller.open(),
          ),
        );
      },
    );
  }
}

class _SettingsPaperMenuItem extends StatelessWidget {
  const _SettingsPaperMenuItem({
    required this.icon,
    required this.iconColor,
    required this.label,
    required this.textColor,
    required this.onTap,
  });

  final IconData icon;
  final Color iconColor;
  final String label;
  final Color textColor;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
        child: Row(
          children: [
            Icon(icon, color: iconColor, size: 20),
            const SizedBox(width: 12),
            Expanded(
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: MeloopTypography.lexend(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w500,
                  color: textColor,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
