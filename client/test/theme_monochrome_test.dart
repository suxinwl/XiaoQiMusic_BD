import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';

void main() {
  test('SuxinAccentTheme includes all 24 themes across NekoGravity, Codex-Manager, and XiaoQi Classic', () {
    expect(SuxinAccentTheme.values.length, 24);
    expect(SuxinAccentTheme.byCollection(ThemeCollection.neko).length, 8);
    expect(SuxinAccentTheme.byCollection(ThemeCollection.codex).length, 8);
    expect(SuxinAccentTheme.byCollection(ThemeCollection.classic).length, 8);

    // Zero duplicate IDs across all 24 themes
    final ids = SuxinAccentTheme.values.map((t) => t.id).toSet();
    expect(ids.length, 24);

    // 1. NekoGravity 8
    expect(SuxinAccentTheme.fromId('gemini'), SuxinAccentTheme.gemini);
    expect(SuxinAccentTheme.fromId('white'), SuxinAccentTheme.white);
    expect(SuxinAccentTheme.fromId('pink'), SuxinAccentTheme.pink);
    expect(SuxinAccentTheme.fromId('cream'), SuxinAccentTheme.cream);
    expect(SuxinAccentTheme.fromId('dark'), SuxinAccentTheme.dark);
    expect(SuxinAccentTheme.fromId('cyber'), SuxinAccentTheme.cyber);
    expect(SuxinAccentTheme.fromId('orange'), SuxinAccentTheme.orange);
    expect(SuxinAccentTheme.fromId('matcha'), SuxinAccentTheme.matcha);

    // 2. Codex-Manager 8 + official aliases
    expect(SuxinAccentTheme.fromId('tech'), SuxinAccentTheme.tech);
    expect(SuxinAccentTheme.fromId('cyberpunk'), SuxinAccentTheme.cyberpunk);
    expect(SuxinAccentTheme.fromId('orbit'), SuxinAccentTheme.orbit);
    expect(SuxinAccentTheme.fromId('paper'), SuxinAccentTheme.paper);
    expect(SuxinAccentTheme.fromId('graphite'), SuxinAccentTheme.graphite);
    expect(SuxinAccentTheme.fromId('grove'), SuxinAccentTheme.grove);
    expect(SuxinAccentTheme.fromId('iris'), SuxinAccentTheme.iris);
    expect(SuxinAccentTheme.fromId('mono'), SuxinAccentTheme.mono);
    expect(SuxinAccentTheme.fromId('dark-one'), SuxinAccentTheme.graphite);
    expect(SuxinAccentTheme.fromId('ocean'), SuxinAccentTheme.tech);

    // 3. XiaoQi Classic 8 (native restoration!)
    expect(SuxinAccentTheme.fromId('aurora'), SuxinAccentTheme.aurora);
    expect(SuxinAccentTheme.fromId('emerald'), SuxinAccentTheme.emerald);
    expect(SuxinAccentTheme.fromId('blue'), SuxinAccentTheme.blue);
    expect(SuxinAccentTheme.fromId('amber'), SuxinAccentTheme.amber);
    expect(SuxinAccentTheme.fromId('violet'), SuxinAccentTheme.violet);
    expect(SuxinAccentTheme.fromId('rose'), SuxinAccentTheme.rose);
    expect(SuxinAccentTheme.fromId('classic_white'), SuxinAccentTheme.classicWhite);
    expect(SuxinAccentTheme.fromId('black'), SuxinAccentTheme.black);

    // Preferred brightness rules
    expect(SuxinAccentTheme.white.lockedByDefault, isTrue);
    expect(SuxinAccentTheme.white.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.tech.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.graphite.preferredAppearance, SuxinAppearance.dark);
    expect(SuxinAccentTheme.classicWhite.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.black.preferredAppearance, SuxinAppearance.dark);
    expect(SuxinAccentTheme.aurora.preferredAppearance, isNull);
    expect(SuxinAccentTheme.violet.preferredAppearance, isNull);
  });

  test('纯白雪猫 & 极简黑白 & 素雅白/石墨黑 build clean monochrome palettes', () {
    buildAppTheme(accent: SuxinAccentTheme.white, isDark: false);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFFFFFFFF));
    expect(appAmbientBackdropDecoration().gradient, isNull);

    buildAppTheme(accent: SuxinAccentTheme.mono, isDark: false);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFFF6F6F5));
    expect(AppColors.accent, const Color(0xFF171717));
    expect(appAmbientBackdropDecoration().gradient, isNull);

    buildAppTheme(accent: SuxinAccentTheme.classicWhite, isDark: false);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFFF7F7F8));
    expect(AppColors.accent, const Color(0xFF18181B));

    buildAppTheme(accent: SuxinAccentTheme.black, isDark: true);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFF0D0D0F));
    expect(AppColors.accent, const Color(0xFFF4F4F5));
  });

  test('Codex-Manager palettes match authentic globals.css color tokens', () {
    buildAppTheme(accent: SuxinAccentTheme.tech, isDark: false);
    expect(AppColors.background, const Color(0xFFEEF1F8));
    expect(AppColors.accent, const Color(0xFF4F63E5));
    expect(AppColors.textPrimary, const Color(0xFF1A213E));

    buildAppTheme(accent: SuxinAccentTheme.cyberpunk, isDark: true);
    expect(AppColors.background, const Color(0xFF110F1B));
    expect(AppColors.accent, const Color(0xFFE2FA55));
    expect(AppColors.accentSecondary, const Color(0xFFFF62B9));

    buildAppTheme(accent: SuxinAccentTheme.graphite, isDark: true);
    expect(AppColors.background, const Color(0xFF141415));
    expect(AppColors.accent, const Color(0xFFEAC27B));

    buildAppTheme(accent: SuxinAccentTheme.paper, isDark: false);
    expect(AppColors.background, const Color(0xFFF2ECDF));
    expect(AppColors.accent, const Color(0xFFAA482E));
  });

  test('小柒经典双轴主题（小柒极光）supports authentic dark & light modes', () {
    buildAppTheme(accent: SuxinAccentTheme.aurora, isDark: true);
    expect(AppColors.isMonochrome, isFalse);
    expect(AppColors.background, const Color(0xFF090B10));
    expect(AppColors.accent, const Color(0xFF00E5B0));
    expect(AppColors.accentSecondary, const Color(0xFF7C4DFF));

    buildAppTheme(accent: SuxinAccentTheme.aurora, isDark: false);
    expect(AppColors.background, const Color(0xFFF4F7FA));
    expect(AppColors.accent, const Color(0xFF00C99B));
  });

  test('Gemini 星光 theme builds exact starlight blue-violet + pink-gold dark palette', () {
    final theme = buildAppTheme(
      accent: SuxinAccentTheme.gemini,
      isDark: true,
    );
    expect(theme.brightness, Brightness.dark);
    expect(AppColors.isMonochrome, isFalse);
    expect(AppColors.background, const Color(0xFF0D0F1C));
    expect(AppColors.sidebar, const Color(0xFF090B15));
    expect(AppColors.surface, const Color(0xFF15182B));
    expect(AppColors.accent, const Color(0xFF9C94FF));
    expect(AppColors.accentSecondary, const Color(0xFFF472B6));
    expect(AppColors.spark, const Color(0xFFFBBF24));
    expect(appAmbientBackdropDecoration().gradient, isNotNull);
  });
}
