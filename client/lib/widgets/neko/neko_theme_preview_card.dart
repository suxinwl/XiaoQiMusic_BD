import 'package:flutter/material.dart';

import '../../theme/app_theme.dart';

/// 融合 Codex-Manager 微缩预览卡片 (`ThemePreviewSwatch`)，支持全部 24 套主题预览。
class NekoThemePreviewSwatch extends StatelessWidget {
  const NekoThemePreviewSwatch({
    super.key,
    required this.theme,
    this.width = 68,
    this.height = 40,
    this.forceDark,
  });

  final SuxinAccentTheme theme;
  final double width;
  final double height;
  final bool? forceDark;

  @override
  Widget build(BuildContext context) {
    final bool previewDark = forceDark ??
        (theme.preferredAppearance != null
            ? theme.preferredAppearance == SuxinAppearance.dark
            : AppColors.isDark);
    return ClipRRect(
      borderRadius: BorderRadius.circular(8),
      child: CustomPaint(
        size: Size(width, height),
        painter: _ThemeMiniSwatchPainter(
          palette: theme.paletteFor(isDark: previewDark),
        ),
      ),
    );
  }
}

class _ThemeMiniSwatchPainter extends CustomPainter {
  const _ThemeMiniSwatchPainter({required this.palette});
  final NekoPalette palette;

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;

    // 1. Shell background
    canvas.drawRect(
      Rect.fromLTWH(0, 0, w, h),
      Paint()..color = palette.background,
    );

    // 2. Ambient top-right glow
    canvas.drawCircle(
      Offset(w * 0.85, h * 0.2),
      w * 0.35,
      Paint()..color = palette.homeGlow,
    );

    // 3. Left sidebar rail (Codex-Manager miniature architecture)
    final railW = w * 0.24;
    canvas.drawRect(
      Rect.fromLTWH(0, 0, railW, h),
      Paint()..color = palette.sidebar,
    );
    // Sidebar divider
    canvas.drawLine(
      Offset(railW, 0),
      Offset(railW, h),
      Paint()
        ..color = palette.border
        ..strokeWidth = 0.8,
    );
    // Brand accent pill in sidebar
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(railW * 0.2, h * 0.16, railW * 0.6, h * 0.16),
        const Radius.circular(2.5),
      ),
      Paint()..color = palette.accent,
    );
    // Muted nav lines
    final navPaint = Paint()..color = palette.textMuted.withValues(alpha: 0.35);
    for (int i = 0; i < 3; i++) {
      canvas.drawRRect(
        RRect.fromRectAndRadius(
          Rect.fromLTWH(railW * 0.2, h * (0.44 + i * 0.16), railW * 0.56, 2.0),
          const Radius.circular(1),
        ),
        navPaint,
      );
    }

    // 4. Center elevated card with tinted border
    final cardRect = Rect.fromLTWH(
      railW + w * 0.06,
      h * 0.16,
      w - railW - w * 0.12,
      h * 0.52,
    );
    final cardRRect = RRect.fromRectAndRadius(cardRect, const Radius.circular(4));
    canvas.drawRRect(cardRRect, Paint()..color = palette.surface);
    canvas.drawRRect(
      cardRRect,
      Paint()
        ..color = palette.cardBorder
        ..style = PaintingStyle.stroke
        ..strokeWidth = 0.8,
    );
    // Card accent bar + secondary dot
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(cardRect.left + 4, cardRect.top + 4, cardRect.width * 0.45, 3),
        const Radius.circular(1.5),
      ),
      Paint()..color = palette.accent,
    );
    canvas.drawCircle(
      Offset(cardRect.right - 6, cardRect.top + 5.5),
      2.3,
      Paint()..color = palette.accentSecondary,
    );
    // Card body line
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(cardRect.left + 4, cardRect.top + 11, cardRect.width * 0.72, 2.2),
        const Radius.circular(1),
      ),
      Paint()..color = palette.textPrimary.withValues(alpha: 0.32),
    );

    // 5. Bottom player bar preview
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(railW + w * 0.06, h * 0.76, w - railW - w * 0.12, h * 0.14),
        const Radius.circular(2.5),
      ),
      Paint()..color = palette.surfaceRaised,
    );
    canvas.drawRRect(
      RRect.fromRectAndRadius(
        Rect.fromLTWH(railW + w * 0.06, h * 0.76, (w - railW - w * 0.12) * 0.48, h * 0.14),
        const Radius.circular(2.5),
      ),
      Paint()..color = palette.accent.withValues(alpha: 0.55),
    );

    // Outer crisp frame
    canvas.drawRRect(
      RRect.fromRectAndRadius(Rect.fromLTWH(0.5, 0.5, w - 1, h - 1), const Radius.circular(8)),
      Paint()
        ..color = palette.borderStrong
        ..style = PaintingStyle.stroke
        ..strokeWidth = 0.9,
    );
  }

  @override
  bool shouldRepaint(covariant _ThemeMiniSwatchPainter oldDelegate) =>
      oldDelegate.palette != palette;
}
