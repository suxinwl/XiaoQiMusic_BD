import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';

void main() {
  test('SuxinAccentTheme includes 素雅白 and 石墨黑 monochrome themes', () {
    expect(SuxinAccentTheme.values.length, 8);
    expect(SuxinAccentTheme.fromId('white'), SuxinAccentTheme.white);
    expect(SuxinAccentTheme.fromId('black'), SuxinAccentTheme.black);
    expect(SuxinAccentTheme.white.label, '素雅白');
    expect(SuxinAccentTheme.black.label, '石墨黑');
    expect(SuxinAccentTheme.white.isMonochrome, isTrue);
    expect(SuxinAccentTheme.black.isMonochrome, isTrue);
    expect(SuxinAccentTheme.aurora.isMonochrome, isFalse);
    expect(SuxinAccentTheme.white.preferredAppearance, SuxinAppearance.light);
    expect(SuxinAccentTheme.black.preferredAppearance, SuxinAppearance.dark);
    expect(SuxinAccentTheme.aurora.preferredAppearance, isNull);
  });

  test('素雅白 theme builds clean neutral light palette without neon glow', () {
    final theme = buildAppTheme(
      accent: SuxinAccentTheme.white,
      isDark: false,
    );
    expect(theme.brightness, Brightness.light);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFFF7F7F8));
    expect(AppColors.surface, const Color(0xFFFFFFFF));
    expect(AppColors.accent, const Color(0xFF18181B));
    expect(AppColors.accentOn, Colors.white);
    expect(appAmbientBackdropDecoration().gradient, isNull);
  });

  test('石墨黑 theme builds clean neutral dark palette without neon glow', () {
    final theme = buildAppTheme(
      accent: SuxinAccentTheme.black,
      isDark: true,
    );
    expect(theme.brightness, Brightness.dark);
    expect(AppColors.isMonochrome, isTrue);
    expect(AppColors.background, const Color(0xFF0D0D0F));
    expect(AppColors.surface, const Color(0xFF16161A));
    expect(AppColors.accent, const Color(0xFFF4F4F5));
    expect(AppColors.accentOn, const Color(0xFF0D0D0F));
    expect(appAmbientBackdropDecoration().gradient, isNull);
  });
}
