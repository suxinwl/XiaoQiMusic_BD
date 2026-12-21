import 'package:flutter/material.dart';

/// 小柒音乐八套主题配色（极光 + 五套经典主题 + 素雅白 / 石墨黑纯色主题，与后台 / Web 播放器 100% 同步）。
enum SuxinAccentTheme {
  aurora(
    'aurora',
    '小柒极光',
    Color(0xFF00E5B0),
    Color(0xFF00C99B),
    Color(0xFF7C4DFF),
  ),
  emerald(
    'emerald',
    '森之韵',
    Color(0xFF34D399),
    Color(0xFF10B981),
    Color(0xFF06B6D4),
  ),
  blue(
    'blue',
    '深海谧',
    Color(0xFF60A5FA),
    Color(0xFF3B82F6),
    Color(0xFF6366F1),
  ),
  amber(
    'amber',
    '暖阳愿',
    Color(0xFFFBBF24),
    Color(0xFFF59E0B),
    Color(0xFFF97316),
  ),
  violet(
    'violet',
    '紫微星',
    Color(0xFFA78BFA),
    Color(0xFF8B5CF6),
    Color(0xFFEC4899),
  ),
  rose(
    'rose',
    '绯红月',
    Color(0xFFFB7185),
    Color(0xFFF43F5E),
    Color(0xFFA855F7),
  ),
  white(
    'white',
    '素雅白',
    Color(0xFF27272A),
    Color(0xFF18181B),
    Color(0xFF52525B),
  ),
  black(
    'black',
    '石墨黑',
    Color(0xFFF4F4F5),
    Color(0xFFE4E4E7),
    Color(0xFFA1A1AA),
  );

  const SuxinAccentTheme(
    this.id,
    this.label,
    this.c400,
    this.c500,
    this.c600,
  );

  final String id;
  final String label;
  final Color c400;
  final Color c500;
  final Color c600;

  bool get isMonochrome =>
      this == SuxinAccentTheme.white || this == SuxinAccentTheme.black;

  SuxinAppearance? get preferredAppearance => switch (this) {
    SuxinAccentTheme.white => SuxinAppearance.light,
    SuxinAccentTheme.black => SuxinAppearance.dark,
    _ => null,
  };

  Color get swatchFill => switch (this) {
    SuxinAccentTheme.white => const Color(0xFFFFFFFF),
    SuxinAccentTheme.black => const Color(0xFF18181B),
    _ => c400,
  };

  Color get swatchEnd => switch (this) {
    SuxinAccentTheme.white => const Color(0xFFE4E4E7),
    SuxinAccentTheme.black => const Color(0xFF27272A),
    _ => c600,
  };

  Color get swatchCheckColor =>
      this == SuxinAccentTheme.white ? const Color(0xFF18181B) : Colors.white;

  static SuxinAccentTheme fromId(String? raw) {
    final norm = raw?.trim().toLowerCase() ?? '';
    for (final v in values) {
      if (v.id == norm) return v;
    }
    return SuxinAccentTheme.aurora;
  }
}

/// 外观模式（深色 / 浅色 / 跟随系统）。
enum SuxinAppearance {
  system('system', '跟随系统'),
  dark('dark', '深色'),
  light('light', '浅色');

  const SuxinAppearance(this.id, this.label);

  final String id;
  final String label;

  ThemeMode get themeMode => switch (this) {
    SuxinAppearance.system => ThemeMode.system,
    SuxinAppearance.dark => ThemeMode.dark,
    SuxinAppearance.light => ThemeMode.light,
  };

  static SuxinAppearance fromId(String? raw) {
    final norm = raw?.trim().toLowerCase() ?? '';
    for (final v in values) {
      if (v.id == norm) return v;
    }
    return SuxinAppearance.dark;
  }
}

/// 全局双轴主题控制器（8 套主题 × 3 外观模式），变更时同步刷新 AppColors 与 MaterialApp。
class SuxinThemeController extends ChangeNotifier {
  SuxinThemeController._();

  static final SuxinThemeController instance = SuxinThemeController._();

  SuxinAccentTheme _accent = SuxinAccentTheme.aurora;
  SuxinAppearance _appearance = SuxinAppearance.dark;
  Brightness _platformBrightness = Brightness.dark;

  SuxinAccentTheme get accent => _accent;
  SuxinAppearance get appearance => _appearance;

  bool get isDark => switch (_appearance) {
    SuxinAppearance.dark => true,
    SuxinAppearance.light => false,
    SuxinAppearance.system => _platformBrightness == Brightness.dark,
  };

  void syncPlatformBrightness(Brightness brightness) {
    if (_platformBrightness == brightness) return;
    _platformBrightness = brightness;
    AppColors.apply(_accent, isDark: isDark);
    if (_appearance == SuxinAppearance.system) {
      notifyListeners();
    }
  }

  void applySaved({String? themeId, String? appearanceId}) {
    final nextAccent = SuxinAccentTheme.fromId(themeId);
    final nextAppearance = SuxinAppearance.fromId(appearanceId);
    final prevDark = isDark;
    final changed = _accent != nextAccent || _appearance != nextAppearance;
    _accent = nextAccent;
    _appearance = nextAppearance;
    AppColors.apply(_accent, isDark: isDark);
    if (changed || prevDark != isDark) {
      notifyListeners();
    }
  }

  void setAccent(SuxinAccentTheme value) {
    if (_accent == value) return;
    _accent = value;
    AppColors.apply(_accent, isDark: isDark);
    notifyListeners();
  }

  void setAppearance(SuxinAppearance value) {
    if (_appearance == value) return;
    _appearance = value;
    AppColors.apply(_accent, isDark: isDark);
    notifyListeners();
  }
}

/// 全端共用的动态视觉色板（1:1 对齐 xiaoqi_music.tsx 赛博极光风格与六套双轴主题）。
abstract final class AppColors {
  static SuxinAccentTheme _theme = SuxinAccentTheme.aurora;
  static bool _isDark = true;

  static void apply(SuxinAccentTheme theme, {required bool isDark}) {
    _theme = theme;
    _isDark = isDark;
  }

  static bool get isDark => _isDark;
  static SuxinAccentTheme get currentTheme => _theme;
  static bool get isMonochrome => _theme.isMonochrome;

  static Color get accent => isMonochrome
      ? (_isDark ? const Color(0xFFF4F4F5) : const Color(0xFF18181B))
      : (_isDark ? _theme.c400 : _theme.c500);
  static Color get accentStrong => accent;
  static Color get accentSecondary => isMonochrome
      ? (_isDark ? const Color(0xFFA1A1AA) : const Color(0xFF52525B))
      : _theme.c600;
  static Color get accentDeep => accentSecondary;
  static Color get accentSoft => isMonochrome
      ? (_isDark
            ? Colors.white.withValues(alpha: 0.10)
            : Colors.black.withValues(alpha: 0.06))
      : _theme.c400.withValues(alpha: _isDark ? 0.16 : 0.12);
  static Color get accentBorder => isMonochrome
      ? (_isDark
            ? Colors.white.withValues(alpha: 0.24)
            : Colors.black.withValues(alpha: 0.20))
      : _theme.c400.withValues(alpha: _isDark ? 0.42 : 0.34);
  static Color get accentOn => isMonochrome
      ? (_isDark ? const Color(0xFF0D0D0F) : Colors.white)
      : (_isDark ? const Color(0xFF061310) : Colors.white);

  static LinearGradient get brandGradient => isMonochrome
      ? LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: _isDark
              ? const <Color>[Color(0xFFF4F4F5), Color(0xFFD4D4D8)]
              : const <Color>[Color(0xFF18181B), Color(0xFF3F3F46)],
        )
      : LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: <Color>[_theme.c400, _theme.c600],
        );

  static Color get stageBackground =>
      isMonochrome ? const Color(0xFF0A0A0C) : const Color(0xFF080A10);

  static Color get background => isMonochrome
      ? (_isDark ? const Color(0xFF0D0D0F) : const Color(0xFFF7F7F8))
      : (_isDark ? const Color(0xFF090B10) : const Color(0xFFF4F7FA));
  static Color get backgroundGlow => isMonochrome
      ? Colors.transparent
      : _theme.c400.withValues(alpha: _isDark ? 0.16 : 0.10);
  static Color get surface => isMonochrome
      ? (_isDark ? const Color(0xFF16161A) : const Color(0xFFFFFFFF))
      : (_isDark ? const Color(0xFF121620) : const Color(0xFFFFFFFF));
  static Color get surfaceRaised => isMonochrome
      ? (_isDark ? const Color(0xFF1F1F24) : const Color(0xFFF1F1F3))
      : (_isDark ? const Color(0xFF171D2B) : const Color(0xFFF0F4F9));
  static Color get surfaceHigh => isMonochrome
      ? (_isDark ? const Color(0xFF28282E) : const Color(0xFFE7E7EB))
      : (_isDark ? const Color(0xFF1F2738) : const Color(0xFFE5ECF5));
  static Color get surfaceHover => isMonochrome
      ? (_isDark ? const Color(0xFF2E2E36) : const Color(0xFFECECF0))
      : (_isDark ? const Color(0xFF243045) : const Color(0xFFE8EFF8));
  static Color get surfaceDisabled => isMonochrome
      ? (_isDark ? const Color(0xFF1C1C20) : const Color(0xFFEEEEF1))
      : (_isDark ? const Color(0xFF1B2230) : const Color(0xFFEBEEF4));

  static Color get border => isMonochrome
      ? (_isDark ? const Color(0xFF27272D) : const Color(0xFFE4E4E8))
      : (_isDark ? const Color(0xFF232C3F) : const Color(0xFFE1E6EF));
  static Color get borderStrong => isMonochrome
      ? (_isDark ? const Color(0xFF3A3A44) : const Color(0xFFC8C8D0))
      : (_isDark ? const Color(0xFF33415A) : const Color(0xFFC5CFDF));
  static Color get borderDisabled => isMonochrome
      ? (_isDark ? const Color(0xFF2C2C33) : const Color(0xFFDCDCE2))
      : (_isDark ? const Color(0xFF2B3548) : const Color(0xFFD4DBE5));

  static Color get textPrimary => isMonochrome
      ? (_isDark ? const Color(0xFFF4F4F5) : const Color(0xFF18181B))
      : (_isDark ? const Color(0xFFF1F5F9) : const Color(0xFF18202C));
  static Color get textSecondary => isMonochrome
      ? (_isDark ? const Color(0xFFB4B4BC) : const Color(0xFF52525B))
      : (_isDark ? const Color(0xFFB4BFD1) : const Color(0xFF4B5565));
  static Color get textMuted => isMonochrome
      ? (_isDark ? const Color(0xFF7D7D87) : const Color(0xFF71717A))
      : (_isDark ? const Color(0xFF8391A8) : const Color(0xFF6C778A));
  static Color get textDisabled => isMonochrome
      ? (_isDark ? const Color(0xFF52525B) : const Color(0xFFA1A1AA))
      : (_isDark ? const Color(0xFF5D6A80) : const Color(0xFF9AA4B4));

  static Color get info =>
      _isDark ? const Color(0xFF60A5FA) : const Color(0xFF2563EB);
  static Color get infoSurface =>
      info.withValues(alpha: _isDark ? 0.16 : 0.12);

  static Color get warning =>
      _isDark ? const Color(0xFFFBBF24) : const Color(0xFFD97706);
  static Color get warningSurface =>
      warning.withValues(alpha: _isDark ? 0.16 : 0.12);
  static Color get warningBorder =>
      warning.withValues(alpha: _isDark ? 0.42 : 0.35);

  static Color get error =>
      _isDark ? const Color(0xFFF87171) : const Color(0xFFDC2626);
  static Color get errorSurface =>
      error.withValues(alpha: _isDark ? 0.16 : 0.12);
  static Color get errorBorder =>
      error.withValues(alpha: _isDark ? 0.42 : 0.35);

  static Color get lyricActive => accentStrong;
  static Color get lyricTranslation =>
      _isDark ? const Color(0xFF9CA3AF) : const Color(0xFF5B6576);
  static Color get lyricRomanization =>
      _isDark ? const Color(0xFF757D8A) : const Color(0xFF7B8596);

  static Color get overlay =>
      _isDark ? const Color(0xA6000000) : const Color(0x700F172A);
  static Color get shadow =>
      _isDark ? const Color(0x73000000) : const Color(0x220F172A);
  static Color get shadowSoft =>
      _isDark ? const Color(0x3D000000) : const Color(0x140F172A);
}

/// 全端共用的圆角规格。
abstract final class AppRadii {
  static const small = 8.0;
  static const control = 12.0;
  static const input = 14.0;
  static const tile = 16.0;
  static const search = 18.0;
  static const panel = 22.0;
  static const dialog = 24.0;
  static const pill = 999.0;
}

/// 全端共用的间距规格。
abstract final class AppSpacing {
  static const xxs = 4.0;
  static const xs = 6.0;
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 18.0;
  static const xl = 24.0;
  static const xxl = 28.0;
}

/// 轻量过渡时长。
abstract final class AppDurations {
  static const fast = Duration(milliseconds: 140);
  static const normal = Duration(milliseconds: 220);
}

/// 创建完整应用主题（支持 5 种强调色 × 亮暗双模式）。
ThemeData buildAppTheme({
  SuxinAccentTheme? accent,
  bool? isDark,
}) {
  final effectiveAccent = accent ?? SuxinThemeController.instance.accent;
  final effectiveDark = isDark ?? SuxinThemeController.instance.isDark;
  AppColors.apply(effectiveAccent, isDark: effectiveDark);

  final brightness = effectiveDark ? Brightness.dark : Brightness.light;
  final colorScheme = effectiveAccent.isMonochrome
      ? ColorScheme(
          brightness: brightness,
          primary: AppColors.accent,
          onPrimary: AppColors.accentOn,
          secondary: AppColors.accentSecondary,
          onSecondary: AppColors.accentOn,
          error: AppColors.error,
          onError: Colors.white,
          surface: AppColors.surface,
          onSurface: AppColors.textPrimary,
        )
      : ColorScheme.fromSeed(
          seedColor: effectiveAccent.c500,
          brightness: brightness,
          surface: AppColors.surface,
          primary: AppColors.accent,
          onPrimary: AppColors.accentOn,
        );

  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    colorScheme: colorScheme,
    scaffoldBackgroundColor: AppColors.background,
    canvasColor: AppColors.surface,
    fontFamilyFallback: const <String>[
      'PingFang SC',
      'Hiragino Sans GB',
      'Noto Sans CJK SC',
    ],
    textTheme: TextTheme(
      headlineSmall: TextStyle(
        color: AppColors.textPrimary,
        fontWeight: FontWeight.w800,
        letterSpacing: -0.4,
      ),
      titleMedium: TextStyle(color: AppColors.textPrimary),
      bodyMedium: TextStyle(color: AppColors.textSecondary),
      bodySmall: TextStyle(color: AppColors.textMuted),
    ),
    dividerColor: AppColors.border,
    focusColor: AppColors.accent.withValues(alpha: 0.16),
    splashFactory: InkSparkle.splashFactory,
    textSelectionTheme: TextSelectionThemeData(
      cursorColor: AppColors.accent,
      selectionColor: effectiveAccent.c500.withValues(alpha: 0.30),
      selectionHandleColor: AppColors.accent,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: AppColors.surfaceRaised,
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
      labelStyle: TextStyle(color: AppColors.textSecondary, fontSize: 13),
      floatingLabelStyle: TextStyle(
        color: AppColors.accentStrong,
        fontSize: 12,
        fontWeight: FontWeight.w600,
      ),
      hintStyle: TextStyle(color: AppColors.textMuted, fontSize: 13),
      counterStyle: TextStyle(color: AppColors.textMuted, fontSize: 10),
      prefixIconColor: AppColors.textMuted,
      suffixIconColor: AppColors.textMuted,
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        borderSide: BorderSide(color: AppColors.border),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        borderSide: BorderSide(color: AppColors.border),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        borderSide: BorderSide(color: AppColors.accent, width: 1.4),
      ),
      errorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        borderSide: BorderSide(color: AppColors.error),
      ),
      focusedErrorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        borderSide: BorderSide(color: AppColors.error, width: 1.3),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll<Size>(Size(0, 42)),
        padding: const WidgetStatePropertyAll<EdgeInsets>(
          EdgeInsets.symmetric(horizontal: 18, vertical: 11),
        ),
        backgroundColor: WidgetStatePropertyAll<Color>(AppColors.accent),
        foregroundColor: WidgetStatePropertyAll<Color>(AppColors.accentOn),
        shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
          RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(AppRadii.control),
          ),
        ),
        textStyle: const WidgetStatePropertyAll<TextStyle>(
          TextStyle(fontSize: 13, fontWeight: FontWeight.w700),
        ),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll<Size>(Size(0, 42)),
        padding: const WidgetStatePropertyAll<EdgeInsets>(
          EdgeInsets.symmetric(horizontal: 17, vertical: 10),
        ),
        foregroundColor: WidgetStatePropertyAll<Color>(AppColors.textPrimary),
        side: WidgetStatePropertyAll<BorderSide>(
          BorderSide(color: AppColors.borderStrong),
        ),
        shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
          RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(AppRadii.control),
          ),
        ),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll<Size>(Size(0, 40)),
        foregroundColor: WidgetStatePropertyAll<Color>(AppColors.accentStrong),
        shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
          RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
        ),
      ),
    ),
    iconButtonTheme: IconButtonThemeData(
      style: ButtonStyle(
        foregroundColor: WidgetStatePropertyAll<Color>(AppColors.textSecondary),
        overlayColor: WidgetStatePropertyAll<Color>(
          AppColors.accent.withValues(alpha: 0.10),
        ),
      ),
    ),
    dialogTheme: DialogThemeData(
      backgroundColor: AppColors.surface,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppRadii.dialog),
        side: BorderSide(color: AppColors.borderStrong),
      ),
    ),
    popupMenuTheme: PopupMenuThemeData(
      color: AppColors.surfaceHigh,
      surfaceTintColor: Colors.transparent,
      elevation: 16,
      textStyle: TextStyle(color: AppColors.textPrimary, fontSize: 13),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppRadii.tile),
        side: BorderSide(color: AppColors.borderStrong),
      ),
    ),
    dropdownMenuTheme: DropdownMenuThemeData(
      menuStyle: MenuStyle(
        backgroundColor: WidgetStatePropertyAll<Color>(AppColors.surfaceHigh),
        surfaceTintColor: const WidgetStatePropertyAll<Color>(
          Colors.transparent,
        ),
        shape: WidgetStatePropertyAll<RoundedRectangleBorder>(
          RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(AppRadii.tile),
            side: BorderSide(color: AppColors.borderStrong),
          ),
        ),
      ),
    ),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: AppColors.surfaceHigh,
      contentTextStyle: TextStyle(color: AppColors.textPrimary, fontSize: 13),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(AppRadii.input),
        side: BorderSide(color: AppColors.accentBorder),
      ),
      insetPadding: const EdgeInsets.fromLTRB(20, 0, 20, 18),
    ),
    dividerTheme: DividerThemeData(
      color: AppColors.border,
      thickness: 1,
      space: 1,
    ),
    tooltipTheme: TooltipThemeData(
      decoration: BoxDecoration(
        color: AppColors.surfaceHigh,
        borderRadius: BorderRadius.circular(AppRadii.small),
      ),
      textStyle: TextStyle(color: AppColors.textPrimary, fontSize: 12),
    ),
    scrollbarTheme: ScrollbarThemeData(
      thumbColor: WidgetStateProperty.all(AppColors.borderStrong),
      radius: const Radius.circular(8),
      thickness: WidgetStateProperty.all(5),
    ),
  );
}

/// 与后台 theme.css `--bg-ambient` 一致的背景（纯色主题素雅白/石墨黑关闭彩色光晕）。
BoxDecoration appAmbientBackdropDecoration() {
  if (AppColors.isMonochrome) {
    return BoxDecoration(color: AppColors.background);
  }
  return BoxDecoration(
    color: AppColors.background,
    gradient: RadialGradient(
      center: const Alignment(-0.85, -0.95),
      radius: 1.35,
      colors: <Color>[
        AppColors.currentTheme.c500.withValues(
          alpha: AppColors.isDark ? 0.16 : 0.10,
        ),
        AppColors.background,
      ],
      stops: const <double>[0.0, 0.58],
    ),
  );
}

/// 应用内统一的玻璃卡片/面板背景。
BoxDecoration appPanelDecoration({
  Color? color,
  bool elevated = false,
  double radius = AppRadii.panel,
}) {
  return BoxDecoration(
    color: color ?? AppColors.surface,
    borderRadius: BorderRadius.circular(radius),
    border: Border.all(color: AppColors.border),
    boxShadow: elevated
        ? <BoxShadow>[
            BoxShadow(
              color: AppColors.shadowSoft,
              blurRadius: 24,
              offset: const Offset(0, 10),
            ),
          ]
        : null,
  );
}

/// 应用内统一的高层级弹窗背景。
BoxDecoration appDialogDecoration({bool elevated = true}) {
  final colors = AppColors.isMonochrome
      ? (AppColors.isDark
            ? const <Color>[Color(0xFF1B1B20), Color(0xFF141418)]
            : const <Color>[Color(0xFFFFFFFF), Color(0xFFF6F6F8)])
      : (AppColors.isDark
            ? const <Color>[Color(0xFF1A2232), Color(0xFF121722)]
            : const <Color>[Color(0xFFFFFFFF), Color(0xFFF4F7FB)]);
  return BoxDecoration(
    gradient: LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: colors,
    ),
    borderRadius: BorderRadius.circular(AppRadii.dialog),
    border: Border.all(color: AppColors.borderStrong),
    boxShadow: elevated
        ? <BoxShadow>[
            BoxShadow(
              color: AppColors.shadow,
              blurRadius: 36,
              offset: const Offset(0, 18),
            ),
          ]
        : null,
  );
}
