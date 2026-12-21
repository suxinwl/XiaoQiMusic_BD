import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import '../../theme/app_theme.dart';
import 'neko_dynamic_wallpaper.dart';

/// 单只模式 191s 四幕陪伴剧本（1=清醒, 2=闭眼笑, 3=Wink, 4=犯困, 5=熟睡, 6=害羞）。
/// 精确移植自 NekoGravity `compile_single_cat` 24 个时间节点。
int nekoPeekerFrameAt(double elapsedSeconds) {
  final t = elapsedSeconds % 191.0;
  const events = <(double, double, int)>[
    (6.2, 6.42, 2),
    (14.8, 15.02, 2),
    (21.0, 21.18, 2),
    (21.36, 21.56, 2),
    (29.4, 29.62, 2),
    (35.0, 36.40, 3),
    (36.40, 40.50, 6),
    (40.50, 41.40, 2),
    (58.8, 60.10, 2),
    (68.2, 68.42, 2),
    (76.4, 76.62, 2),
    (76.80, 77.00, 2),
    (83.5, 83.72, 2),
    (88.0, 92.50, 4),
    (94.0, 94.25, 2),
    (95.5, 99.00, 4),
    (99.0, 133.0, 5),
    (135.2, 142.0, 6),
    (142.0, 144.8, 2),
    (160.2, 160.40, 2),
    (160.58, 160.78, 2),
    (165.0, 166.2, 2),
    (178.0, 179.6, 3),
    (185.6, 185.82, 2),
  ];
  for (final (s, e, frame) in events) {
    if (t >= s && t < e) return frame;
  }
  return 1;
}

/// 贴靠工作区右缘 94px 宽的探头陪伴组件（完全穿透手势，不遮挡歌单、歌词和播控栏）。
/// - 单只模式：完整演绎 191s 四幕 6 帧剧本（清醒/闭眼笑/Wink/犯困/熟睡 Zzz/害羞）
/// - 盲盒模式（2–8 只）：按设定停留时长（12–45s）随机轮换，附带各角色专属进退场动效
class NekoPeekerCompanion extends StatefulWidget {
  const NekoPeekerCompanion({
    super.key,
    required this.themeId,
    required this.mix,
    this.width = 94.0,
    this.bottomOffset = 14.0,
  });

  final String themeId;
  final NekoThemeMixConfig mix;
  final double width;
  final double bottomOffset;

  @override
  State<NekoPeekerCompanion> createState() => _NekoPeekerCompanionState();
}

class _NekoPeekerCompanionState extends State<NekoPeekerCompanion>
    with SingleTickerProviderStateMixin {
  final math.Random _rng = math.Random();
  Ticker? _ticker;
  double _elapsedSec = 0.0;
  bool _tickerStarted = false;

  late String _activeCatId;
  int _lastCycleIndex = 0;

  @override
  void initState() {
    super.initState();
    _activeCatId = _initialCatId();
  }

  String _initialCatId() {
    if (widget.mix.cats.isNotEmpty) return widget.mix.cats.first;
    return nekoSpecById(widget.themeId).id;
  }

  @override
  void didUpdateWidget(covariant NekoPeekerCompanion oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.mix.cats.contains(_activeCatId)) {
      _activeCatId = _initialCatId();
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final allow = nekoAmbientTickerAllowed(context);
    if (allow && !_tickerStarted) {
      _tickerStarted = true;
      _ticker = createTicker((elapsed) {
        if (!mounted) return;
        final sec = elapsed.inMicroseconds / 1000000.0;
        if (widget.mix.isBlindBox) {
          final stay = widget.mix.staySeconds.toDouble();
          final cycle = (sec / stay).floor();
          if (cycle != _lastCycleIndex) {
            _lastCycleIndex = cycle;
            _pickNextBlindBoxCat();
          }
        }
        setState(() {
          _elapsedSec = sec;
        });
      })..start();
    } else if (!allow && _tickerStarted) {
      _ticker?.stop();
      _ticker?.dispose();
      _ticker = null;
      _tickerStarted = false;
    }
  }

  void _pickNextBlindBoxCat() {
    final pool = widget.mix.cats;
    if (pool.isEmpty) return;
    if (pool.length == 1) {
      _activeCatId = pool.first;
      return;
    }
    final candidates = pool.where((id) => id != _activeCatId).toList();
    _activeCatId = candidates[_rng.nextInt(candidates.length)];
  }

  @override
  void dispose() {
    _ticker?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final spec = nekoSpecById(_activeCatId);
    final isBlindBox = widget.mix.isBlindBox;
    final dispW = widget.width;
    final dispH = (dispW * spec.frameHeight / spec.frameWidth).clamp(120.0, 236.0);

    // Determine current expression frame (1..6)
    final int frameIndex;
    double entryOpacity = 1.0;
    double entryDx = 0.0;
    double entryDy = 0.0;
    double entryScale = 1.0;
    double entryRot = 0.0;

    if (!isBlindBox) {
      frameIndex = nekoPeekerFrameAt(_elapsedSec);
    } else {
      final stay = widget.mix.staySeconds.toDouble();
      final localT = _elapsedSec % stay;
      // Short playful expression rhythm during blind-box visit
      if (localT >= 2.2 && localT < 2.46) {
        frameIndex = 2;
      } else if (localT >= 5.2 && localT < 6.8) {
        frameIndex = 3;
      } else if (localT >= 6.8 && localT < 9.5) {
        frameIndex = 6;
      } else if (localT >= 14.0 && localT < 14.3) {
        frameIndex = 2;
      } else {
        frameIndex = 1;
      }
      // Signature entrance (first 0.9s) and exit (last 0.7s) by animStyle
      const enterDur = 0.9;
      const exitDur = 0.7;
      if (localT < enterDur) {
        final p = Curves.easeOutBack.transform((localT / enterDur).clamp(0.0, 1.0));
        entryOpacity = (localT / (enterDur * 0.7)).clamp(0.0, 1.0);
        switch (spec.animStyle) {
          case NekoAnimStyle.starlight:
          case NekoAnimStyle.shadow:
            entryScale = 0.86 + 0.14 * p;
            entryRot = (1.0 - p) * 0.08;
            entryDx = (1.0 - p) * 18.0;
          case NekoAnimStyle.snow:
          case NekoAnimStyle.breeze:
            entryDy = -(1.0 - p) * 20.0;
            entryDx = (1.0 - p) * 24.0;
          case NekoAnimStyle.sakura:
          case NekoAnimStyle.pudding:
            entryDx = (1.0 - p) * 34.0;
            entryScale = 0.92 + 0.08 * p;
          case NekoAnimStyle.glitch:
            entryDx = (1.0 - p) * 28.0 + ((localT * 40).floor().isEven ? 2.5 : -2.5) * (1.0 - p);
          case NekoAnimStyle.hop:
            entryDx = (1.0 - p) * 36.0;
            entryDy = -math.sin(p * math.pi * 2.0).abs() * 10.0 * (1.0 - p);
        }
      } else if (localT > stay - exitDur) {
        final p = ((localT - (stay - exitDur)) / exitDur).clamp(0.0, 1.0);
        entryOpacity = (1.0 - p).clamp(0.0, 1.0);
        entryDx = p * 32.0;
        entryRot = p * 0.07;
      }
    }

    // Subtle living breath
    final breathY = math.sin(_elapsedSec * 2.0 * math.pi / 4.8) * 2.2;
    final showZzz = !isBlindBox && frameIndex == 5;
    final showSpark = frameIndex == 3 || frameIndex == 6;

    return Positioned(
      right: 0,
      bottom: widget.bottomOffset,
      child: IgnorePointer(
        child: RepaintBoundary(
          child: SizedBox(
            key: const ValueKey<String>('neko-peeker-companion'),
            width: dispW,
            height: dispH + 22,
            child: Opacity(
              opacity: entryOpacity,
              child: Transform(
                alignment: Alignment.centerRight,
                transform: Matrix4.identity()
                  ..translate(entryDx, entryDy + breathY)
                  ..rotateZ(entryRot)
                  ..scale(entryScale),
                child: Stack(
                  clipBehavior: Clip.none,
                  alignment: Alignment.bottomRight,
                  children: <Widget>[
                    // Soft ambient aura behind peeker
                    Positioned(
                      right: -10,
                      bottom: 10,
                      child: Container(
                        width: dispW * 0.95,
                        height: dispH * 0.72,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          gradient: RadialGradient(
                            colors: <Color>[
                              spec.particleColor.withValues(alpha: 0.20),
                              Colors.transparent,
                            ],
                          ),
                        ),
                      ),
                    ),
                    // 6-frame companion sprite (exact 94px wide)
                    SizedBox(
                      width: dispW,
                      height: dispH,
                      child: Image.asset(
                        spec.frameAsset(frameIndex),
                        width: dispW,
                        height: dispH,
                        fit: BoxFit.contain,
                        alignment: Alignment.bottomRight,
                        gaplessPlayback: true,
                        filterQuality: FilterQuality.medium,
                      ),
                    ),
                    // Act 3 sleeping Zzz micro-bubbles (vector text, zero Emoji)
                    if (showZzz)
                      Positioned(
                        left: 4,
                        top: 2,
                        child: CustomPaint(
                          size: const Size(44, 44),
                          painter: _NekoZzzPainter(
                            t: _elapsedSec,
                            color: spec.zzzColor,
                          ),
                        ),
                      ),
                    // Wink / shy 4-point star sparkle
                    if (showSpark)
                      Positioned(
                        left: 6,
                        top: 18,
                        child: CustomPaint(
                          size: const Size(24, 24),
                          painter: _NekoSparkPainter(
                            t: _elapsedSec,
                            color: spec.sparkColor,
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _NekoZzzPainter extends CustomPainter {
  const _NekoZzzPainter({required this.t, required this.color});
  final double t;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    for (int i = 0; i < 3; i++) {
      final p = ((t * 0.32 + i * 0.33) % 1.0);
      final alpha = p < 0.25
          ? (p / 0.25) * 0.85
          : (p > 0.75 ? ((1.0 - p) / 0.25) * 0.85 : 0.85);
      final tp = TextPainter(
        text: TextSpan(
          text: i == 0 ? 'z' : 'Z',
          style: TextStyle(
            color: color.withValues(alpha: alpha.clamp(0.0, 0.9)),
            fontSize: 9.0 + i * 2.5 + p * 3.0,
            fontWeight: FontWeight.w800,
            fontStyle: FontStyle.italic,
          ),
        ),
        textDirection: TextDirection.ltr,
      )..layout();
      tp.paint(canvas, Offset(24 - p * 18, 28 - p * 26));
    }
  }

  @override
  bool shouldRepaint(covariant _NekoZzzPainter oldDelegate) =>
      oldDelegate.t != t || oldDelegate.color != color;
}

class _NekoSparkPainter extends CustomPainter {
  const _NekoSparkPainter({required this.t, required this.color});
  final double t;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final pulse = 0.55 + 0.45 * math.sin(t * 5.2);
    final r = 7.0 * pulse;
    final c = Offset(size.width * 0.5, size.height * 0.5);
    final inner = r * 0.28;
    final path = Path()
      ..moveTo(c.dx, c.dy - r)
      ..lineTo(c.dx + inner, c.dy - inner)
      ..lineTo(c.dx + r, c.dy)
      ..lineTo(c.dx + inner, c.dy + inner)
      ..lineTo(c.dx, c.dy + r)
      ..lineTo(c.dx - inner, c.dy + inner)
      ..lineTo(c.dx - r, c.dy)
      ..lineTo(c.dx - inner, c.dy - inner)
      ..close();
    canvas.drawPath(
      path,
      Paint()..color = color.withValues(alpha: (0.85 * pulse).clamp(0.0, 1.0)),
    );
  }

  @override
  bool shouldRepaint(covariant _NekoSparkPainter oldDelegate) =>
      oldDelegate.t != t || oldDelegate.color != color;
}
