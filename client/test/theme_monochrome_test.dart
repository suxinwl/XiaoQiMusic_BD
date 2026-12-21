import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';

void main() {
  test('SuxinAccentTheme includes all 8 NekoGravity themes and legacy mappings', () {
    expect(SuxinAccentTheme.values.length, 8);
    expect(SuxinAccentTheme.fromId('gemini'), SuxinAccentTheme.gemini);
    expect(SuxinAccentTheme.fromId('white'), SuxinAccentTheme.white);
    expect(SuxinAccentTheme.fromId('pink'), SuxinAccentTheme.pink);
    expect(SuxinAccentTheme.fromId('cream'), SuxinAccentTheme.cream);
    expect(SuxinAccentTheme.fromId('dark'), SuxinAccentTheme.dark);
    expect(SuxinAccentTheme.fromId('cyber'), SuxinAccentTheme.cyber);
    expect(SuxinAccentTheme.fromId('orange'), SuxinAccentTheme.orange);
    expect(SuxinAccentTheme.fromId('matcha'), SuxinAccentTheme.matcha);

    // Lossless legacy theme ID mappings
    expect(SuxinAccentTheme.fromId('aurora'), SuxinAccentTheme.gemini);
    expect(SuxinAccentTheme.fromId('violet'), SuxinAccentTheme.gemini);
    expect(SuxinAccentTheme.fromId('rose'), SuxinAccentTheme.pink);
    expect(SuxinAccentTheme.fromId('black'), SuxinAccentTheme.dark);
    expect(SuxinAccentTheme.fromId('blue'), SuxinAccentTheme.cyber);
    expect(SuxinAccentTheme.fromId('amber'), SuxinAccentTheme.orange);
    expect(SuxinAccentTheme.fromId('emerald'), SuxinAccentTheme.matcha);

    expect(SuxinAccentTheme.gemini.label, 'Gemini 星光');
    expect(SuxinAccentTheme.white.label, '纯白雪猫');
    expect(SuxinAccentTheme.white.lockedByDefault, isTrue);
    expect(SuxinAccentTheme.white.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.pink.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.cream.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.gemini.preferredAppearance, SuxinAppearance.dark);
    expect(SuxinAccentTheme.dark.preferredAppearance, SuxinAppearance.dark);
  });

  test('纯白雪猫 theme builds clean high-contrast pure-white light palette', () {
    final theme = buildAppTheme(
      accent: SuxinAccentTheme.white,
      isDark: false,
    );
    expect(theme.brightness, Brightness.light);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFFFFFFFF));
    expect(AppColors.sidebar, const Color(0xFFF6F8FB));
    expect(AppColors.surface, const Color(0xFFFAFBFE));
    expect(AppColors.accent, const Color(0xFF3B6FD8));
    expect(AppColors.accentOn, Colors.white);
    expect(appAmbientBackdropDecoration().gradient, isNull);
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
