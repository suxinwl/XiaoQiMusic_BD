import 'package:flutter/material.dart';

import 'neko_theme_data.dart';

export 'neko_theme_data.dart';

/// 小柒音乐·本地版 8 套深浅主题（融合 NekoGravity 对比度校准色板 + Codex-Manager 面板质感）。
/// 主打 Gemini 星光猫（默认），另有纯白、樱粉、奶油布丁（浅色）与暗夜黑猫、赛博电玩、焦糖橘猫、抹茶森系（深色）。
enum SuxinAccentTheme {
  gemini(
    'gemini',
    'Gemini 星光',
    Color(0xFF9C94FF),
    Color(0xFF7B72F2),
    Color(0xFFF472B6),
  ),
  white(
    'white',
    '纯白雪猫',
    Color(0xFF3B6FD8),
    Color(0xFF2C59B8),
    Color(0xFF93C5FD),
  ),
  pink(
    'pink',
    '樱花粉猫',
    Color(0xFFC8327A),
    Color(0xFFB52B6E),
    Color(0xFFFF8EC7),
  ),
  cream(
    'cream',
    '奶油布丁',
    Color(0xFFA15C10),
    Color(0xFF9A520C),
    Color(0xFFF5B858),
  ),
  dark(
    'dark',
    '暗夜黑猫',
    Color(0xFFC084FC),
    Color(0xFFA855F7),
    Color(0xFFE9C46A),
  ),
  cyber(
    'cyber',
    '赛博电玩',
    Color(0xFF38E8FF),
    Color(0xFF0EA5E9),
    Color(0xFF60A5FA),
  ),
  orange(
    'orange',
    '焦糖橘猫',
    Color(0xFFF59E4C),
    Color(0xFFEA7C24),
    Color(0xFFFBC184),
  ),
  matcha(
    'matcha',
    '抹茶森系',
    Color(0xFF86D99A),
    Color(0xFF4BB86C),
    Color(0xFFF3D078),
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

  NekoCatSpec get spec => nekoSpecById(id);
  NekoPalette get nativePalette => spec.palette;
  bool get isLightNative => spec.isLight;
  bool get lockedByDefault => spec.lockedByDefault;

  /// 纯白主题采用极简清爽底色（无厚重霓虹光晕）。
  bool get isMonochrome => this == SuxinAccentTheme.white;

  SuxinAppearance get preferredAppearance =>
      isLightNative ? SuxinAppearance.light : SuxinAppearance.dark;

  Color get swatchFill =>
      this == SuxinAccentTheme.white ? const Color(0xFFFFFFFF) : c400;

  Color get swatchEnd =>
      this == SuxinAccentTheme.white ? const Color(0xFFDBEAFE) : c600;

  Color get swatchCheckColor =>
      this == SuxinAccentTheme.white ? const Color(0xFF2563EB) : Colors.white;

  /// 无损兼容旧版小柒主题 ID（aurora/emerald/blue/amber/violet/rose/black/white）。
  static SuxinAccentTheme fromId(String? raw) {
    final norm = raw?.trim().toLowerCase() ?? '';
    switch (norm) {
      case 'gemini':
      case 'aurora':
      case 'violet':
      case 'neko-gravity-gemini-dark':
        return SuxinAccentTheme.gemini;
      case 'white':
      case 'neko-gravity-white-light':
        return SuxinAccentTheme.white;
      case 'pink':
      case 'rose':
      case 'light':
      case 'neko-gravity-light':
        return SuxinAccentTheme.pink;
      case 'cream':
      case 'neko-gravity-cream-light':
        return SuxinAccentTheme.cream;
      case 'dark':
      case 'black':
      case 'neko-gravity-dark':
        return SuxinAccentTheme.dark;
      case 'cyber':
      case 'blue':
      case 'neko-gravity-cyber-dark':
        return SuxinAccentTheme.cyber;
      case 'orange':
      case 'amber':
      case 'neko-gravity-orange-dark':
        return SuxinAccentTheme.orange;
      case 'matcha':
      case 'emerald':
      case 'neko-gravity-matcha-dark':
        return SuxinAccentTheme.matcha;
      default:
        return SuxinAccentTheme.gemini;
    }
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

/// 全局双轴主题控制器（8 套 NekoGravity 主题 × 3 外观模式），变更时同步刷新 AppColors 与 MaterialApp。
class SuxinThemeController extends ChangeNotifier {
  SuxinThemeController._();

  static final SuxinThemeController instance = SuxinThemeController._();

  SuxinAccentTheme _accent = SuxinAccentTheme.gemini;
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
    final nextAppearance = appearanceId == null || appearanceId.trim().isEmpty
        ? nextAccent.preferredAppearance
        : SuxinAppearance.fromId(appearanceId);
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

/// 全端共用的动态视觉色板（完整承载 8 套 NekoGravity 校准色板 + Codex-Manager 层级语义）。
abstract final class AppColors {
  static SuxinAccentTheme _theme = SuxinAccentTheme.gemini;
  static bool _isDark = true;

  static void apply(SuxinAccentTheme theme, {required bool isDark}) {
    _theme = theme;
    _isDark = isDark;
  }

  static bool get isDark => _isDark;
  static SuxinAccentTheme get currentTheme => _theme;
  static bool get isMonochrome => _theme.isMonochrome && !_isDark;
  static NekoCatSpec get currentSpec => _theme.spec;

  /// 当当前明暗与主题原生明暗一致时，直接使用校准后的原生色板；
  /// 若用户手动切换至相反明暗（例如在暗夜黑猫下强制浅色），自动派生高对比度对应色板。
  static NekoPalette get _p {
    final native = _theme.nativePalette;
    if (native.isDark == _isDark) return native;
    if (_isDark) {
      // 浅色主题在手动深色模式下的高对比深色映射
      return NekoPalette(
        isDark: true,
        background: Color.lerp(const Color(0xFF0E1018), native.accent, 0.06)!,
        sidebar: Color.lerp(const Color(0xFF0A0C12), native.accent, 0.04)!,
        sidebarStrong: const Color(0xFF07080D),
        surface: Color.lerp(const Color(0xFF161925), native.accent, 0.08)!,
        surfaceRaised: Color.lerp(const Color(0xFF1E2232), native.accent, 0.09)!,
        surfaceHigh: Color.lerp(const Color(0xFF272D42), native.accent, 0.10)!,
        surfaceHover: Color.lerp(const Color(0xFF2F3650), native.accent, 0.12)!,
        surfaceDisabled: const Color(0xFF1A1E2B),
        accent: Color.lerp(native.accent, Colors.white, 0.28)!,
        accentOn: const Color(0xFF0B0E17),
        accentSecondary: native.accentSecondary,
        spark: native.spark,
        homeGlow: native.accent.withValues(alpha: 0.22),
        border: native.accent.withValues(alpha: 0.22),
        borderStrong: native.accent.withValues(alpha: 0.42),
        cardBorder: native.accent.withValues(alpha: 0.28),
        cardBorderStrong: native.accentSecondary.withValues(alpha: 0.45),
        textPrimary: const Color(0xFFF1F5F9),
        textSecondary: const Color(0xFFBAC5D8),
        textMuted: const Color(0xFF8896AE),
        textDisabled: const Color(0xFF5D6A80),
        link: const Color(0xFF7CC4FF),
        success: const Color(0xFF6EE7B7),
        warning: const Color(0xFFFCD34D),
        error: const Color(0xFFFB7185),
      );
    }
    // 深色主题在手动浅色模式下的高对比浅色映射
    final darkenedAccent = Color.lerp(native.accent, const Color(0xFF111827), 0.34)!;
    return NekoPalette(
      isDark: false,
      background: Color.lerp(const Color(0xFFF8F9FD), native.accent, 0.05)!,
      sidebar: Color.lerp(const Color(0xFFF2F4FA), native.accent, 0.07)!,
      sidebarStrong: Color.lerp(const Color(0xFFE8ECF5), native.accent, 0.08)!,
      surface: const Color(0xFFFFFFFF),
      surfaceRaised: Color.lerp(const Color(0xFFF4F6FB), native.accent, 0.05)!,
      surfaceHigh: Color.lerp(const Color(0xFFEAEFF8), native.accent, 0.08)!,
      surfaceHover: Color.lerp(const Color(0xFFE3EAF5), native.accent, 0.10)!,
      surfaceDisabled: const Color(0xFFEEEFF4),
      accent: darkenedAccent,
      accentOn: Colors.white,
      accentSecondary: Color.lerp(native.accentSecondary, const Color(0xFF1E293B), 0.22)!,
      spark: Color.lerp(native.spark, const Color(0xFF78350F), 0.32)!,
      homeGlow: native.accent.withValues(alpha: 0.18),
      border: darkenedAccent.withValues(alpha: 0.18),
      borderStrong: darkenedAccent.withValues(alpha: 0.36),
      cardBorder: darkenedAccent.withValues(alpha: 0.22),
      cardBorderStrong: darkenedAccent.withValues(alpha: 0.42),
      textPrimary: const Color(0xFF18202C),
      textSecondary: const Color(0xFF475569),
      textMuted: const Color(0xFF64748B),
      textDisabled: const Color(0xFF94A3B8),
      link: const Color(0xFF2563EB),
      success: const Color(0xFF15803D),
      warning: const Color(0xFFB45309),
      error: const Color(0xFFDC2626),
    );
  }

  static Color get accent => _p.accent;
  static Color get accentStrong => _p.accent;
  static Color get accentSecondary => _p.accentSecondary;
  static Color get accentDeep => _p.accentSecondary;
  static Color get spark => _p.spark;
  static Color get accentSoft =>
      _p.accent.withValues(alpha: _isDark ? 0.17 : 0.11);
  static Color get accentBorder =>
      _p.accent.withValues(alpha: _isDark ? 0.42 : 0.32);
  static Color get accentOn => _p.accentOn;

  static LinearGradient get brandGradient => LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: <Color>[_p.accent, _p.accentSecondary],
  );

  static Color get stageBackground =>
      _isDark ? _p.sidebarStrong : const Color(0xFF0C0E17);

  static Color get background => _p.background;
  static Color get sidebar => _p.sidebar;
  static Color get sidebarStrong => _p.sidebarStrong;
  static Color get backgroundGlow => _p.homeGlow;
  static Color get surface => _p.surface;
  static Color get surfaceRaised => _p.surfaceRaised;
  static Color get surfaceHigh => _p.surfaceHigh;
  static Color get surfaceHover => _p.surfaceHover;
  static Color get surfaceDisabled => _p.surfaceDisabled;

  static Color get border => _p.border;
  static Color get borderStrong => _p.borderStrong;
  static Color get cardBorder => _p.cardBorder;
  static Color get cardBorderStrong => _p.cardBorderStrong;
  static Color get borderDisabled =>
      _p.border.withValues(alpha: _isDark ? 0.14 : 0.14);

  static Color get textPrimary => _p.textPrimary;
  static Color get textSecondary => _p.textSecondary;
  static Color get textMuted => _p.textMuted;
  static Color get textDisabled => _p.textDisabled;

  static Color get info => _p.link;
  static Color get infoSurface =>
      info.withValues(alpha: _isDark ? 0.16 : 0.11);

  static Color get success => _p.success;
  static Color get warning => _p.warning;
  static Color get warningSurface =>
      warning.withValues(alpha: _isDark ? 0.16 : 0.12);
  static Color get warningBorder =>
      warning.withValues(alpha: _isDark ? 0.42 : 0.35);

  static Color get error => _p.error;
  static Color get errorSurface =>
      error.withValues(alpha: _isDark ? 0.16 : 0.12);
  static Color get errorBorder =>
      error.withValues(alpha: _isDark ? 0.42 : 0.35);

  static Color get lyricActive => _p.accent;
  static Color get lyricTranslation => _p.textSecondary;
  static Color get lyricRomanization => _p.textMuted;

  static Color get overlay =>
      _isDark ? const Color(0xB3060710) : const Color(0x661E2430);
  static Color get shadow =>
      _isDark ? const Color(0x88000000) : const Color(0x1F1E2430);
  static Color get shadowSoft =>
      _isDark ? const Color(0x47000000) : const Color(0x121E2430);
}

/// 全端共用的圆角规格。
abstract final class AppRadii {
  static const small = 8.0;
  static const control = 12.0;
  static const input = 14.0;
  static const tile = 16.0;
  static const search = 18.0;
  static const panel = 20.0;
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

/// 创建完整应用主题（8 套 NekoGravity 对比度校准色板 × Codex-Manager 质感）。
ThemeData buildAppTheme({
  SuxinAccentTheme? accent,
  bool? isDark,
}) {
  final effectiveAccent = accent ?? SuxinThemeController.instance.accent;
  final effectiveDark = isDark ?? SuxinThemeController.instance.isDark;
  AppColors.apply(effectiveAccent, isDark: effectiveDark);

  final brightness = effectiveDark ? Brightness.dark : Brightness.light;
  final colorScheme = ColorScheme(
    brightness: brightness,
    primary: AppColors.accent,
    onPrimary: AppColors.accentOn,
    secondary: AppColors.accentSecondary,
    onSecondary: AppColors.accentOn,
    tertiary: AppColors.spark,
    onTertiary: AppColors.accentOn,
    error: AppColors.error,
    onError: Colors.white,
    surface: AppColors.surface,
    onSurface: AppColors.textPrimary,
    outline: AppColors.borderStrong,
    outlineVariant: AppColors.border,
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
      'Microsoft YaHei',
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
      selectionColor: AppColors.accent.withValues(alpha: 0.28),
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
        side: BorderSide(color: AppColors.cardBorderStrong),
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

/// 融合 NekoGravity homeGlow 与 Codex-Manager 环境渐层的工作区背景。
BoxDecoration appAmbientBackdropDecoration() {
  final preset = NekoWorkshopController.instance.panelPreset;
  if (AppColors.isMonochrome || preset == CodexPanelPreset.classic) {
    if (AppColors.isMonochrome) {
      return BoxDecoration(color: AppColors.background);
    }
    return BoxDecoration(
      color: AppColors.background,
      gradient: RadialGradient(
        center: const Alignment(-0.85, -0.95),
        radius: 1.25,
        colors: <Color>[
          AppColors.accent.withValues(alpha: AppColors.isDark ? 0.08 : 0.06),
          AppColors.background,
        ],
        stops: const <double>[0.0, 0.55],
      ),
    );
  }
  return BoxDecoration(
    color: AppColors.background,
    gradient: RadialGradient(
      center: const Alignment(-0.82, -0.92),
      radius: 1.45,
      colors: <Color>[
        AppColors.backgroundGlow,
        AppColors.accentSecondary.withValues(
          alpha: AppColors.isDark ? 0.08 : 0.06,
        ),
        AppColors.background,
      ],
      stops: const <double>[0.0, 0.34, 0.72],
    ),
  );
}

/// Codex-Manager 风格玻璃/立体控制台面板装饰（支持侧栏独立层次与双质感模式）。
BoxDecoration appPanelDecoration({
  Color? color,
  bool elevated = false,
  bool isSidebar = false,
  double radius = AppRadii.panel,
}) {
  final preset = NekoWorkshopController.instance.panelPreset;
  final baseColor = color ?? (isSidebar ? AppColors.sidebar : AppColors.surface);
  final useModernGradient =
      preset == CodexPanelPreset.modern && color == null && !AppColors.isMonochrome;
  return BoxDecoration(
    color: useModernGradient ? null : baseColor,
    gradient: useModernGradient
        ? LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: isSidebar
                ? <Color>[
                    AppColors.sidebar,
                    Color.lerp(AppColors.sidebar, AppColors.sidebarStrong, 0.55)!,
                  ]
                : <Color>[
                    Color.lerp(
                      AppColors.surface,
                      AppColors.accent,
                      AppColors.isDark ? 0.035 : 0.025,
                    )!,
                    AppColors.surface,
                  ],
          )
        : null,
    borderRadius: BorderRadius.circular(radius),
    border: Border.all(
      color: elevated ? AppColors.cardBorderStrong : AppColors.cardBorder,
    ),
    boxShadow: elevated || preset == CodexPanelPreset.modern
        ? <BoxShadow>[
            BoxShadow(
              color: AppColors.shadowSoft,
              blurRadius: elevated ? 26 : 16,
              offset: Offset(0, elevated ? 10 : 6),
            ),
          ]
        : null,
  );
}

/// 应用内统一的高层级弹窗背景。
BoxDecoration appDialogDecoration({bool elevated = true}) {
  final topColor = Color.lerp(
    AppColors.surfaceRaised,
    AppColors.accent,
    AppColors.isDark ? 0.05 : 0.03,
  )!;
  return BoxDecoration(
    gradient: LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: <Color>[topColor, AppColors.surface],
    ),
    borderRadius: BorderRadius.circular(AppRadii.dialog),
    border: Border.all(color: AppColors.cardBorderStrong),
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
