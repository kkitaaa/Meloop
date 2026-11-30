import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../features/gamification/presentation/gamification_demo_controller.dart';
import '../../services/api_client.dart';
import '../../theme/meloop_theme_controller.dart';
import '../../theme/meloop_typography.dart';

abstract interface class PostInteractionService {
  Future<void> setLike({required String postId, required bool liked});
}

class ApiPostInteractionService implements PostInteractionService {
  const ApiPostInteractionService(this.apiClient);

  final ApiClient apiClient;

  @override
  Future<void> setLike({required String postId, required bool liked}) {
    return apiClient.setPostLike(postId: postId, liked: liked);
  }
}

class PostLikeButton extends StatefulWidget {
  const PostLikeButton({
    super.key,
    required this.postId,
    required this.likes,
    required this.initiallyLiked,
    required this.service,
    this.isOwnPost = false,
    this.compact = false,
    this.onLikesChanged,
    this.onLikedChanged,
  });

  final String postId;
  final int likes;
  final bool initiallyLiked;
  final bool isOwnPost;
  final bool compact;
  final ValueChanged<int>? onLikesChanged;
  final ValueChanged<bool>? onLikedChanged;
  final PostInteractionService service;

  @override
  State<PostLikeButton> createState() => _PostLikeButtonState();
}

class _PostLikeButtonState extends State<PostLikeButton>
    with TickerProviderStateMixin {
  static const _likeColor = Color(0xFFFF5263);

  late final AnimationController _heartController;
  late final AnimationController _xpController;
  late bool _liked;
  late int _likes;
  bool _isUpdating = false;
  bool _showXp = false;
  bool _isHovered = false;

  @override
  void initState() {
    super.initState();
    _liked = widget.initiallyLiked;
    _likes = widget.likes;
    if (_liked) {
      // Si la publicación ya tenía like previo, no debe otorgar XP de nuevo
      // si el usuario lo quita y vuelve a dar like.
      GamificationDemoController.instance.markLikeAlreadyRewarded(
        widget.postId,
      );
    }
    _heartController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 680),
    );
    _xpController =
        AnimationController(
          vsync: this,
          duration: const Duration(milliseconds: 980),
        )..addStatusListener((status) {
          if (status == AnimationStatus.completed && mounted) {
            setState(() => _showXp = false);
          }
        });
  }

  @override
  void didUpdateWidget(covariant PostLikeButton oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.postId != widget.postId) {
      _liked = widget.initiallyLiked;
      _likes = widget.likes;
      if (_liked) {
        GamificationDemoController.instance.markLikeAlreadyRewarded(
          widget.postId,
        );
      }
    } else if (!_isUpdating && oldWidget.likes != widget.likes) {
      _liked = widget.initiallyLiked;
      _likes = widget.likes;
    }
  }

  @override
  void dispose() {
    _heartController.dispose();
    _xpController.dispose();
    super.dispose();
  }

  Future<void> _toggleLike() async {
    if (_isUpdating) return;
    final previousLiked = _liked;
    final previousLikes = _likes;
    final liked = !previousLiked;
    final canRewardXp =
        liked &&
        GamificationDemoController.instance.canClaimLikeXp(
          widget.postId,
          isOwnPost: widget.isOwnPost,
        );

    setState(() {
      _liked = liked;
      _likes = (previousLikes + (liked ? 1 : -1)).clamp(0, 0x7fffffff);
      _isUpdating = true;
      if (!liked) _showXp = false;
    });
    widget.onLikesChanged?.call(_likes);
    widget.onLikedChanged?.call(liked);

    if (liked) {
      _heartController.forward(from: 0);
    } else {
      _heartController.stop();
      _heartController.value = 0;
    }

    try {
      await widget.service.setLike(postId: widget.postId, liked: liked);
      if (!mounted) return;
      setState(() {
        _isUpdating = false;
        if (canRewardXp) _showXp = true;
      });
      if (canRewardXp) {
        _xpController.forward(from: 0);
        // The global overlay consumes the pending reward and presents the
        // full-screen confetti banner without blocking the feed.
        unawaited(
          GamificationDemoController.instance.grantLikeXpWithBackend(
            postId: widget.postId,
            isOwnPost: widget.isOwnPost,
          ),
        );
      }
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _liked = previousLiked;
        _likes = previousLikes;
        _isUpdating = false;
        _showXp = false;
      });
      widget.onLikesChanged?.call(previousLikes);
      widget.onLikedChanged?.call(previousLiked);
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        SnackBar(content: Text('No se pudo actualizar el like: $error')),
      );
    }
  }

  double _heartScale(double t) {
    if (!_liked || t == 0 || t >= 1) {
      if (_isHovered) return _liked ? 1.12 : 1.10;
      return _liked ? 1.04 : 1.0;
    }
    if (t < 0.14) {
      // Anticipación: ligera compresión antes del salto elástico
      return _lerp(1.0, 0.74, Curves.easeIn.transform(t / 0.14));
    }
    if (t < 0.42) {
      // Explosión principal hacia arriba
      final local = (t - 0.14) / 0.28;
      return _lerp(0.74, 1.38, Curves.easeOutBack.transform(local));
    }
    if (t < 0.68) {
      // Rebote suave
      final local = (t - 0.42) / 0.26;
      return _lerp(1.38, 0.94, Curves.easeInOut.transform(local));
    }
    final local = (t - 0.68) / 0.32;
    return _lerp(0.94, 1.04, Curves.easeOut.transform(local));
  }

  double _heartTiltRadians(double t) {
    if (!_liked || t == 0 || t >= 1) return 0;
    if (t < 0.18) {
      return _lerp(0, -0.16, Curves.easeOut.transform(t / 0.18));
    }
    if (t < 0.52) {
      return _lerp(-0.16, 0.08, Curves.easeInOut.transform((t - 0.18) / 0.34));
    }
    return _lerp(0.08, 0, Curves.easeOut.transform((t - 0.52) / 0.48));
  }

  static double _lerp(double a, double b, double t) => a + (b - a) * t;

  @override
  Widget build(BuildContext context) {
    final iconSize = widget.compact ? 19.0 : 23.0;
    final boxWidth = widget.compact ? 26.0 : 34.0;
    final boxHeight = widget.compact ? 28.0 : 36.0;
    final themeCtrl = MeloopThemeController.instance;

    return AnimatedBuilder(
      animation: themeCtrl,
      builder: (context, _) {
        final accent = themeCtrl.primaryColor;
        return Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Tooltip(
              message: _liked ? 'Quitar like' : 'Dar like',
              child: MouseRegion(
                cursor: SystemMouseCursors.click,
                onEnter: (_) => setState(() => _isHovered = true),
                onExit: (_) => setState(() => _isHovered = false),
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: _isUpdating ? null : _toggleLike,
                  child: SizedBox(
                    width: boxWidth,
                    height: boxHeight,
                    child: Stack(
                      clipBehavior: Clip.none,
                      alignment: Alignment.center,
                      children: [
                        // Onda circular + destellos radiales (sin caja ni squircle gris)
                        if (_liked)
                          Positioned.fill(
                            child: IgnorePointer(
                              child: AnimatedBuilder(
                                animation: _heartController,
                                builder: (context, _) {
                                  final t = _heartController.value;
                                  if (t <= 0 || t >= 1) {
                                    return const SizedBox.shrink();
                                  }
                                  return CustomPaint(
                                    painter: _HeartBurstPainter(
                                      progress: t,
                                      primaryColor: _likeColor,
                                      accentColor: accent,
                                    ),
                                  );
                                },
                              ),
                            ),
                          ),

                        // Solo el corazón tiene la animación elástica + leve inclinación
                        AnimatedBuilder(
                          animation: _heartController,
                          builder: (context, _) {
                            final t = _heartController.value;
                            final scale = _heartScale(t);
                            final angle = _heartTiltRadians(t);
                            return AnimatedScale(
                              scale: _heartController.isAnimating ? 1.0 : scale,
                              duration: const Duration(milliseconds: 160),
                              curve: Curves.easeOutBack,
                              child: Transform.rotate(
                                angle: angle,
                                child: Transform.scale(
                                  scale: _heartController.isAnimating
                                      ? scale
                                      : 1.0,
                                  child: Icon(
                                    _liked
                                        ? Icons.favorite_rounded
                                        : Icons.favorite_border_rounded,
                                    color: _liked ? _likeColor : accent,
                                    size: iconSize,
                                  ),
                                ),
                              ),
                            );
                          },
                        ),

                        // Insignia flotante mejorada para +10 XP
                        if (_showXp)
                          Positioned(
                            top: -10,
                            child: IgnorePointer(
                              child: AnimatedBuilder(
                                animation: _xpController,
                                builder: (context, _) => _XpRewardFloatingBadge(
                                  progress: _xpController.value,
                                  themeCtrl: themeCtrl,
                                ),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
            SizedBox(width: widget.compact ? 4 : 6),
            Text(
              '$_likes Likes',
              style: TextStyle(
                color: accent,
                fontSize: widget.compact ? 12 : 14,
                fontWeight: FontWeight.w500,
              ),
            ),
          ],
        );
      },
    );
  }
}

class _HeartBurstPainter extends CustomPainter {
  const _HeartBurstPainter({
    required this.progress,
    required this.primaryColor,
    required this.accentColor,
  });

  final double progress;
  final Color primaryColor;
  final Color accentColor;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final baseRadius = math.min(size.width, size.height) * 0.52;

    // 1. Brillo circular suave justo detrás del corazón
    if (progress < 0.55) {
      final glowT = (progress / 0.55).clamp(0.0, 1.0);
      final glowAlpha = math.sin(glowT * math.pi) * 0.28;
      final glowRadius = baseRadius * (0.65 + glowT * 0.85);
      final glowPaint = Paint()
        ..shader = RadialGradient(
          colors: [
            primaryColor.withValues(alpha: glowAlpha),
            primaryColor.withValues(alpha: 0.0),
          ],
        ).createShader(Rect.fromCircle(center: center, radius: glowRadius));
      canvas.drawCircle(center, glowRadius, glowPaint);
    }

    // 2. Anillo expansivo circular (shockwave limpia)
    if (progress > 0.06 && progress < 0.62) {
      final ringT = ((progress - 0.06) / 0.56).clamp(0.0, 1.0);
      final eased = Curves.easeOutCubic.transform(ringT);
      final radius = baseRadius * (0.45 + eased * 1.15);
      final ringPaint = Paint()
        ..color = primaryColor.withValues(alpha: (1.0 - ringT) * 0.65)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.6 * (1.0 - ringT) + 0.4;
      canvas.drawCircle(center, radius, ringPaint);
    }

    // 3. 8 micro-chispas radiales en coral, dorado y menta
    if (progress > 0.10 && progress < 0.90) {
      final sparkT = ((progress - 0.10) / 0.80).clamp(0.0, 1.0);
      final eased = Curves.easeOutQuart.transform(sparkT);
      final fade = (1.0 - Curves.easeIn.transform(sparkT)).clamp(0.0, 1.0);

      final colors = <Color>[
        primaryColor,
        const Color(0xFFFFD166),
        accentColor,
        const Color(0xFFFF8FA3),
      ];

      const sparkCount = 8;
      for (var i = 0; i < sparkCount; i++) {
        final angle = (i * (2 * math.pi / sparkCount)) - math.pi / 2 + 0.18;
        final isPrimary = i.isEven;
        final travel =
            baseRadius * (isPrimary ? 1.75 : 1.38) * (0.35 + 0.65 * eased);
        final pos = Offset(
          center.dx + math.cos(angle) * travel,
          center.dy + math.sin(angle) * travel - (eased * 2.5),
        );
        final radius = (isPrimary ? 2.7 : 1.9) * (1.0 - sparkT * 0.72);
        final paint = Paint()
          ..color = colors[i % colors.length].withValues(alpha: fade * 0.92);
        canvas.drawCircle(pos, radius, paint);
      }
    }
  }

  @override
  bool shouldRepaint(covariant _HeartBurstPainter oldDelegate) =>
      oldDelegate.progress != progress ||
      oldDelegate.primaryColor != primaryColor ||
      oldDelegate.accentColor != accentColor;
}

class _XpRewardFloatingBadge extends StatelessWidget {
  const _XpRewardFloatingBadge({
    required this.progress,
    required this.themeCtrl,
  });

  final double progress;
  final MeloopThemeController themeCtrl;

  @override
  Widget build(BuildContext context) {
    final t = progress.clamp(0.0, 1.0);

    // Entrada elástica rápida -> flote suave -> desvanecimiento limpio
    final double opacity;
    if (t < 0.16) {
      opacity = Curves.easeOut.transform(t / 0.16);
    } else if (t < 0.70) {
      opacity = 1.0;
    } else {
      opacity = (1.0 - Curves.easeIn.transform((t - 0.70) / 0.30)).clamp(
        0.0,
        1.0,
      );
    }

    final double scale;
    if (t < 0.22) {
      scale = 0.45 + 0.72 * Curves.easeOutBack.transform(t / 0.22);
    } else if (t < 0.38) {
      final settle = (t - 0.22) / 0.16;
      scale = 1.17 - 0.17 * Curves.easeOut.transform(settle);
    } else if (t < 0.72) {
      scale = 1.0;
    } else {
      scale = 1.0 - 0.08 * ((t - 0.72) / 0.28);
    }

    final rise = -6.0 - 44.0 * Curves.easeOutCubic.transform(t);
    final swayX = math.sin(t * math.pi * 2.0) * 3.5;
    final starAngle = t * math.pi * 1.25;

    final startColor = themeCtrl.colorTheme.headerTop;
    final endColor = themeCtrl.primaryColor;

    return Opacity(
      opacity: opacity,
      child: Transform.translate(
        offset: Offset(swayX, rise),
        child: Transform.scale(
          scale: scale,
          child: Container(
            key: const ValueKey<String>('like-xp-floating-badge'),
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3.5),
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [startColor, endColor],
              ),
              borderRadius: BorderRadius.circular(14),
              border: Border.all(
                color: const Color(0xFFFFE599).withValues(alpha: 0.90),
                width: 1.2,
              ),
              boxShadow: [
                BoxShadow(
                  color: endColor.withValues(alpha: 0.38),
                  blurRadius: 10,
                  offset: const Offset(0, 3),
                ),
                BoxShadow(
                  color: const Color(0xFFFFD166).withValues(alpha: 0.24),
                  blurRadius: 6,
                ),
              ],
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Transform.rotate(
                  angle: starAngle,
                  child: const Icon(
                    Icons.auto_awesome_rounded,
                    size: 12,
                    color: Color(0xFFFFF0A6),
                  ),
                ),
                const SizedBox(width: 4),
                Text(
                  '+10 XP',
                  style: MeloopTypography.lexend(
                    color: Colors.white,
                    fontWeight: FontWeight.w800,
                    fontSize: 11,
                    letterSpacing: 0.2,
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
