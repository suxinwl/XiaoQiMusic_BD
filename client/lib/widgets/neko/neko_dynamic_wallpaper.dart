import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import '../../theme/app_theme.dart';

/// NekoGravity 29s 微表情节律（开屏 1.6s 起跳），返回当前激活贴片类型：
/// 0 = base 原画，1 = blink 眨眼，2 = wink 俏皮眨单眼。
int nekoWallpaperPatchAt(double elapsedSeconds) {
  final t = elapsedSeconds % 29.0;
  // Exact intervals from home-*.svg @keyframes showWink (29s cycle):
  // 40.000%..45.862% (11.60s..13.30s), 80.690%..86.207% (23.40s..25.00s)
  if ((t >= 11.60 && t < 13.30) || (t >= 23.40 && t < 25.00)) {
    return 2;
  }
  // Exact intervals from home-*.svg @keyframes showBlink (29s cycle, starts at 1.60s):
  const blinkWindows = <(double, double)>[
    (1.60, 1.85),
    (5.40, 5.65),
    (8.80, 9.02),
    (9.18, 9.42),
    (15.80, 17.30),
    (21.20, 21.45),
    (26.80, 27.05),
  ];
  for (final (s, e) in blinkWindows) {
    if (t >= s && t < e) return 1;
  }
  return 0;
}

bool nekoAmbientTickerAllowed(BuildContext context) {
  if (MediaQuery.disableAnimationsOf(context)) return false;
  final bindingName = WidgetsBinding.instance.runtimeType.toString();
  if (bindingName.contains('TestWidgetsFlutterBinding') ||
      bindingName.contains('AutomatedTestWidgetsFlutterBinding')) {
    return false;
  }
  return true;
}

/// 动态首页壁纸：16:9 原画与眨眼/Wink 贴片像素锁死 + 17s 摇曳 + 5.2s 呼吸 + 29s 微表情 + 两侧 60fps 飘落粒子。
class NekoDynamicWallpaper extends StatefulWidget {
  const NekoDynamicWallpaper({
    super.key,
    required this.spec,
    this.showArtwork = true,
    this.showParticles = true,
    this.artworkOpacity = 0.34,
    this.alignment = Alignment.centerRight,
  });

  final NekoCatSpec spec;
  final bool showArtwork;
  final bool showParticles;
  final double artworkOpacity;
  final Alignment alignment;

  @override
  State<NekoDynamicWallpaper> createState() => _NekoDynamicWallpaperState();
}

class _NekoDynamicWallpaperState extends State<NekoDynamicWallpaper>
    with SingleTickerProviderStateMixin {
  Ticker? _ticker;
  double _elapsedSec = 0.0;
  bool _tickerStarted = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final allow = nekoAmbientTickerAllowed(context);
    if (allow && !_tickerStarted) {
      _tickerStarted = true;
      _ticker = createTicker((elapsed) {
        if (!mounted) return;
        setState(() {
          _elapsedSec = elapsed.inMicroseconds / 1000000.0;
        });
      })..start();
    } else if (!allow && _tickerStarted) {
      _ticker?.stop();
      _ticker?.dispose();
      _ticker = null;
      _tickerStarted = false;
    }
  }

  @override
  void dispose() {
    _ticker?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final spec = widget.spec;
    final t = _elapsedSec;
    // 17s gentle sway (±4px, ±0.75 deg around bottom center)
    final swayPhase = math.sin(t * 2.0 * math.pi / 17.0);
    final swayX = swayPhase * 4.0;
    final swayRad = swayPhase * (0.75 * math.pi / 180.0);
    // 5.2s breathing (0 -> -5.5px, scale 1.036 -> 1.046/1.052)
    final breathePhase = (1.0 - math.cos(t * 2.0 * math.pi / 5.2)) * 0.5;
    final breatheY = -5.5 * breathePhase;
    final breatheScaleX = 1.036 + 0.010 * breathePhase;
    final breatheScaleY = 1.036 + 0.016 * breathePhase;
    // 29s blink/wink expression rhythm
    final patchMode = nekoWallpaperPatchAt(t);

    return IgnorePointer(
      child: ClipRect(
        child: Stack(
          fit: StackFit.expand,
          children: <Widget>[
            if (widget.showArtwork)
              Opacity(
                opacity: (widget.artworkOpacity * spec.wallpaperOpacity).clamp(
                  0.0,
                  1.0,
                ),
                child: FittedBox(
                  fit: BoxFit.cover,
                  alignment: widget.alignment,
                  child: SizedBox(
                    width: 1344,
                    height: 756,
                    child: Transform(
                      alignment: Alignment.bottomCenter,
                      transform: Matrix4.identity()
                        ..translate(swayX, breatheY)
                        ..rotateZ(swayRad)
                        ..scale(breatheScaleX, breatheScaleY),
                      child: Stack(
                        children: <Widget>[
                          Positioned.fill(
                            child: Image.asset(
                              spec.wallpaperBaseAsset,
                              width: 1344,
                              height: 756,
                              fit: BoxFit.fill,
                              gaplessPlayback: true,
                              filterQuality: FilterQuality.medium,
                            ),
                          ),
                          Positioned(
                            left: spec.patchRect.left,
                            top: spec.patchRect.top,
                            width: spec.patchRect.width,
                            height: spec.patchRect.height,
                            child: Opacity(
                              opacity: patchMode == 1 ? 1.0 : 0.0,
                              child: Image.asset(
                                spec.wallpaperBlinkAsset,
                                width: spec.patchRect.width,
                                height: spec.patchRect.height,
                                fit: BoxFit.fill,
                                gaplessPlayback: true,
                                filterQuality: FilterQuality.medium,
                              ),
                            ),
                          ),
                          Positioned(
                            left: spec.patchRect.left,
                            top: spec.patchRect.top,
                            width: spec.patchRect.width,
                            height: spec.patchRect.height,
                            child: Opacity(
                              opacity: patchMode == 2 ? 1.0 : 0.0,
                              child: Image.asset(
                                spec.wallpaperWinkAsset,
                                width: spec.patchRect.width,
                                height: spec.patchRect.height,
                                fit: BoxFit.fill,
                                gaplessPlayback: true,
                                filterQuality: FilterQuality.medium,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            if (widget.showParticles)
              CustomPaint(
                painter: NekoSideParticlesPainter(
                  elapsedSeconds: t,
                  kind: spec.particleKind,
                  primaryColor: spec.particleColor,
                  sparkColor: spec.sparkColor,
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// 避开中央内容区的两侧 60fps 飘落粒子（左缘 0–22% 与右缘 78–100%，纯矢量零 Emoji）。
class NekoSideParticlesPainter extends CustomPainter {
  const NekoSideParticlesPainter({
    required this.elapsedSeconds,
    required this.kind,
    required this.primaryColor,
    required this.sparkColor,
  });

  final double elapsedSeconds;
  final NekoParticleKind kind;
  final Color primaryColor;
  final Color sparkColor;

  static const List<({double xFrac, double period, double phase, double size, double drift, bool spark})>
  _seeds = <({double xFrac, double period, double phase, double size, double drift, bool spark})>[
    (xFrac: 0.04, period: 12.5, phase: 0.0, size: 5.5, drift: -22, spark: false),
    (xFrac: 0.11, period: 15.0, phase: 3.8, size: 4.5, drift: 18, spark: true),
    (xFrac: 0.17, period: 13.5, phase: 6.5, size: 5.0, drift: -14, spark: false),
    (xFrac: 0.08, period: 16.5, phase: 9.2, size: 4.0, drift: 24, spark: false),
    (xFrac: 0.83, period: 14.0, phase: 2.0, size: 5.2, drift: -20, spark: false),
    (xFrac: 0.89, period: 15.8, phase: 8.1, size: 4.6, drift: 16, spark: true),
    (xFrac: 0.94, period: 14.6, phase: 5.2, size: 5.8, drift: -26, spark: false),
    (xFrac: 0.97, period: 17.2, phase: 11.4, size: 4.2, drift: -15, spark: true),
  ];

  @override
  void paint(Canvas canvas, Size size) {
    if (size.width <= 0 || size.height <= 0) return;
    for (final p in _seeds) {
      final progress = ((elapsedSeconds + p.phase) % p.period) / p.period;
      double alpha;
      if (progress < 0.12) {
        alpha = (progress / 0.12) * 0.72;
      } else if (progress > 0.86) {
        alpha = ((1.0 - progress) / 0.14) * 0.48;
      } else {
        alpha = 0.72 - ((progress - 0.12) / 0.74) * 0.24;
      }
      final x =
          size.width * p.xFrac +
          p.drift * progress +
          math.sin(progress * math.pi * 2.0 + p.phase) * 7.0;
      final y = -16.0 + (size.height + 32.0) * progress;
      final rot = progress * math.pi * (p.drift < 0 ? 1.1 : -0.9);
      final color = (p.spark ? sparkColor : primaryColor).withValues(
        alpha: alpha.clamp(0.0, 0.8),
      );
      canvas.save();
      canvas.translate(x, y);
      canvas.rotate(rot);
      _drawShape(canvas, p.size, color, p.spark ? NekoParticleKind.star : kind);
      canvas.restore();
    }
  }

  void _drawShape(Canvas canvas, double r, Color color, NekoParticleKind k) {
    switch (k) {
      case NekoParticleKind.snow:
        final stroke = Paint()
          ..color = color
          ..strokeWidth = 1.35
          ..strokeCap = StrokeCap.round;
        canvas.drawLine(Offset(0, -r), Offset(0, r), stroke);
        canvas.drawLine(
          Offset(-r * 0.86, -r * 0.5),
          Offset(r * 0.86, r * 0.5),
          stroke,
        );
        canvas.drawLine(
          Offset(-r * 0.86, r * 0.5),
          Offset(r * 0.86, -r * 0.5),
          stroke,
        );
        canvas.drawCircle(Offset.zero, r * 0.22, Paint()..color = color);
      case NekoParticleKind.diamond:
        final path = Path()
          ..moveTo(0, -r)
          ..lineTo(r * 0.72, 0)
          ..lineTo(0, r)
          ..lineTo(-r * 0.72, 0)
          ..close();
        canvas.drawPath(path, Paint()..color = color);
      case NekoParticleKind.leaf:
        final path = Path()
          ..moveTo(0, -r * 1.15)
          ..cubicTo(r * 0.8, -r * 0.55, r * 0.8, r * 0.55, 0, r * 1.15)
          ..cubicTo(-r * 0.8, r * 0.55, -r * 0.8, -r * 0.55, 0, -r * 1.15)
          ..close();
        canvas.drawPath(path, Paint()..color = color);
      case NekoParticleKind.star:
        final inner = r * 0.28;
        final path = Path()
          ..moveTo(0, -r)
          ..lineTo(inner, -inner)
          ..lineTo(r, 0)
          ..lineTo(inner, inner)
          ..lineTo(0, r)
          ..lineTo(-inner, inner)
          ..lineTo(-r, 0)
          ..lineTo(-inner, -inner)
          ..close();
        canvas.drawPath(path, Paint()..color = color);
      case NekoParticleKind.petal:
        final path = Path()
          ..moveTo(0, -r)
          ..cubicTo(r * 0.72, -r * 0.65, r, r * 0.25, 0, r)
          ..cubicTo(-r * 0.35, r * 0.78, -r * 0.88, r * 0.22, -r * 0.52, -r * 0.45)
          ..close();
        canvas.drawPath(path, Paint()..color = color);
    }
  }

  @override
  bool shouldRepaint(covariant NekoSideParticlesPainter oldDelegate) {
    return oldDelegate.elapsedSeconds != elapsedSeconds ||
        oldDelegate.kind != kind ||
        oldDelegate.primaryColor != primaryColor ||
        oldDelegate.sparkColor != sparkColor;
  }
}
