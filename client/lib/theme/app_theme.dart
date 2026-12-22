import 'package:flutter/material.dart';

import 'neko_theme_data.dart';

export 'neko_theme_data.dart';

/// 主题系列分组：NekoGravity 猫娘（8 套） / Codex-Manager 控制台（8 套） / 小柒经典（8 套）。
enum ThemeCollection {
  neko('neko', '猫娘主题', 'NekoGravity 8 套 · 动态壁纸与 4×2 陪伴'),
  codex('codex', 'Codex 控制台', 'Codex-Manager 8 套 · 控制台与玻璃层次'),
  classic('classic', '小柒经典', '原有 8 套极光与纯色双轴主题');

  const ThemeCollection(this.id, this.label, this.subtitle);

  final String id;
  final String label;
  final String subtitle;
}

/// 小柒音乐·本地版全量 24 套主题：
/// - NekoGravity 猫娘主题（8 套，默认 Gemini 星光猫，支持动态壁纸与右侧陪伴）
/// - Codex-Manager 控制台主题（8 套，1:1 移植企业蓝 / 赛博朋克 / 深蓝科技 / 暖纸 / 石墨黑金 / 青竹庭院 / 极光琉璃 / 极简黑白）
/// - 小柒原有经典主题（8 套，完整保留极光 / 森之韵 / 深海谧 / 暖阳愿 / 紫微星 / 绯红月 / 素雅白 / 石墨黑）
enum SuxinAccentTheme {
  // ── 1. NekoGravity 猫娘主题（8 套） ──
  gemini(
    'gemini',
    'Gemini 星光',
    ThemeCollection.neko,
    '蓝紫渐变长卷发 · 金粉异色瞳 · 四角星配饰',
    Color(0xFF9C94FF),
    Color(0xFF7B72F2),
    Color(0xFFF472B6),
  ),
  white(
    'white',
    '纯白雪猫',
    ThemeCollection.neko,
    '极简纯白画布 · 冰蓝清爽点缀 · 默认保护锁',
    Color(0xFF3B6FD8),
    Color(0xFF2C59B8),
    Color(0xFF93C5FD),
  ),
  pink(
    'pink',
    '樱花粉猫',
    ThemeCollection.neko,
    '柔和樱粉浅底 · 蔷薇高对比主色 · 春风花瓣',
    Color(0xFFC8327A),
    Color(0xFFB52B6E),
    Color(0xFFFF8EC7),
  ),
  cream(
    'cream',
    '奶油布丁',
    ThemeCollection.neko,
    '温润香草暖纸 · 焦糖琥珀点缀 · 轻甜柔和',
    Color(0xFFA15C10),
    Color(0xFF9A520C),
    Color(0xFFF5B858),
  ),
  dark(
    'dark',
    '暗夜黑猫',
    ThemeCollection.neko,
    '深紫夜幕暗底 · 紫金星曜微光 · 优雅静谧',
    Color(0xFFC084FC),
    Color(0xFFA855F7),
    Color(0xFFE9C46A),
  ),
  cyber(
    'cyber',
    '赛博电玩',
    ThemeCollection.neko,
    '深蓝霓虹电光 · 全息青蓝脉冲 · 赛博节奏',
    Color(0xFF38E8FF),
    Color(0xFF0EA5E9),
    Color(0xFF60A5FA),
  ),
  orange(
    'orange',
    '焦糖橘猫',
    ThemeCollection.neko,
    '烘培暖棕深底 · 焦糖橘光点缀 · 元气治愈',
    Color(0xFFF59E4C),
    Color(0xFFEA7C24),
    Color(0xFFFBC184),
  ),
  matcha(
    'matcha',
    '抹茶森系',
    ThemeCollection.neko,
    '深林茶绿暗底 · 清透嫩叶暖金 · 护眼森系',
    Color(0xFF86D99A),
    Color(0xFF4BB86C),
    Color(0xFFF3D078),
  ),

  // ── 2. Codex-Manager 控制台主题（8 套） ──
  tech(
    'tech',
    '企业蓝',
    ThemeCollection.codex,
    'Codex-Manager 默认清爽企业蓝 · 蓝白通透控制台',
    Color(0xFF4F63E5),
    Color(0xFF4F63E5),
    Color(0xFF008478),
  ),
  cyberpunk(
    'cyberpunk',
    '赛博朋克',
    ThemeCollection.codex,
    '电光荧光黄 × 暗紫夜幕 · 霓虹玫红赛博控制台',
    Color(0xFFE2FA55),
    Color(0xFFCDE53E),
    Color(0xFFFF62B9),
  ),
  orbit(
    'orbit',
    '深蓝科技',
    ThemeCollection.codex,
    '轨道冰蓝主色 × 深海穹顶暗底 · 高对比数据感',
    Color(0xFF54DCFB),
    Color(0xFF2CC5EC),
    Color(0xFFB39BFF),
  ),
  paper(
    'paper',
    '暖纸',
    ThemeCollection.codex,
    '典雅羊皮暖纸底色 · 陶红与松绿印刷质感',
    Color(0xFFAA482E),
    Color(0xFF963D25),
    Color(0xFF517061),
  ),
  graphite(
    'graphite',
    '石墨黑金',
    ThemeCollection.codex,
    '深邃碳黑石墨底 × 温润香槟流金 · 沉稳高级',
    Color(0xFFEAC27B),
    Color(0xFFD8AE63),
    Color(0xFF79D1B6),
  ),
  grove(
    'grove',
    '青竹庭院',
    ThemeCollection.codex,
    '淡雅青竹纸底 · 黛绿与枯木暖棕东方庭院风',
    Color(0xFF12664E),
    Color(0xFF0E5440),
    Color(0xFFBB7134),
  ),
  iris(
    'iris',
    '极光琉璃',
    ThemeCollection.codex,
    '薰衣草淡紫轻底 · 琉璃紫与蔷薇渐变通透感',
    Color(0xFF6741CA),
    Color(0xFF5532B3),
    Color(0xFFC54787),
  ),
  mono(
    'mono',
    '极简黑白',
    ThemeCollection.codex,
    '纯正黑白灰无彩度设计 · 锐利边界极简控制台',
    Color(0xFF171717),
    Color(0xFF171717),
    Color(0xFF5A5A59),
  ),

  // ── 3. 小柒原有经典主题（8 套） ──
  aurora(
    'aurora',
    '小柒极光',
    ThemeCollection.classic,
    '小柒音乐经典赛博极光绿 × 电光紫（深浅双轴）',
    Color(0xFF00E5B0),
    Color(0xFF00C99B),
    Color(0xFF7C4DFF),
  ),
  emerald(
    'emerald',
    '森之韵',
    ThemeCollection.classic,
    '翡翠青翠 × 湖水清青（深浅双轴经典配色）',
    Color(0xFF34D399),
    Color(0xFF10B981),
    Color(0xFF06B6D4),
  ),
  blue(
    'blue',
    '深海谧',
    ThemeCollection.classic,
    '静谧蔚蓝 × 靛蓝渐变（深浅双轴经典配色）',
    Color(0xFF60A5FA),
    Color(0xFF3B82F6),
    Color(0xFF6366F1),
  ),
  amber(
    'amber',
    '暖阳愿',
    ThemeCollection.classic,
    '琥珀暖阳 × 落日橙金（深浅双轴经典配色）',
    Color(0xFFFBBF24),
    Color(0xFFF59E0B),
    Color(0xFFF97316),
  ),
  violet(
    'violet',
    '紫微星',
    ThemeCollection.classic,
    '星云紫罗兰 × 绯粉点缀（深浅双轴经典配色）',
    Color(0xFFA78BFA),
    Color(0xFF8B5CF6),
    Color(0xFFEC4899),
  ),
  rose(
    'rose',
    '绯红月',
    ThemeCollection.classic,
    '玫瑰绯红 × 魅紫流光（深浅双轴经典配色）',
    Color(0xFFFB7185),
    Color(0xFFF43F5E),
    Color(0xFFA855F7),
  ),
  classicWhite(
    'classic_white',
    '素雅白',
    ThemeCollection.classic,
    '小柒原有极简纯白无彩度主题（浅色纯色）',
    Color(0xFF27272A),
    Color(0xFF18181B),
    Color(0xFF52525B),
  ),
  black(
    'black',
    '石墨黑',
    ThemeCollection.classic,
    '小柒原有极简深灰纯黑无彩度主题（深色纯色）',
    Color(0xFFF4F4F5),
    Color(0xFFE4E4E7),
    Color(0xFFA1A1AA),
  );

  const SuxinAccentTheme(
    this.id,
    this.label,
    this.collection,
    this.tagline,
    this.c400,
    this.c500,
    this.c600,
  );

  final String id;
  final String label;
  final ThemeCollection collection;
  final String tagline;
  final Color c400;
  final Color c500;
  final Color c600;

  static List<SuxinAccentTheme> byCollection(ThemeCollection collection) =>
      values.where((t) => t.collection == collection).toList(growable: false);

  bool get isNekoTheme => collection == ThemeCollection.neko;
  bool get isCodexTheme => collection == ThemeCollection.codex;
  bool get isClassicTheme => collection == ThemeCollection.classic;

  NekoCatSpec get spec => nekoSpecById(isNekoTheme ? id : 'gemini');

  bool get lockedByDefault => isNekoTheme && spec.lockedByDefault;

  /// 纯色/无彩度主题（关闭厚重彩色霓虹光晕）：纯白雪猫、Codex 极简黑白、小柒素雅白/石墨黑。
  bool get isMonochrome =>
      this == SuxinAccentTheme.white ||
      this == SuxinAccentTheme.mono ||
      this == SuxinAccentTheme.classicWhite ||
      this == SuxinAccentTheme.black;

  /// 原生推荐明暗；对于小柒经典双轴彩色主题（aurora/emerald/blue/amber/violet/rose），
  /// 返回 null 表示切换时尊重用户当前的深/浅外观选择。
  SuxinAppearance? get preferredAppearance => switch (this) {
    // NekoGravity 8
    SuxinAccentTheme.white ||
    SuxinAccentTheme.pink ||
    SuxinAccentTheme.cream => SuxinAppearance.light,
    SuxinAccentTheme.gemini ||
    SuxinAccentTheme.dark ||
    SuxinAccentTheme.cyber ||
    SuxinAccentTheme.orange ||
    SuxinAccentTheme.matcha => SuxinAppearance.dark,
    // Codex-Manager 8
    SuxinAccentTheme.tech ||
    SuxinAccentTheme.paper ||
    SuxinAccentTheme.grove ||
    SuxinAccentTheme.iris ||
    SuxinAccentTheme.mono => SuxinAppearance.light,
    SuxinAccentTheme.cyberpunk ||
    SuxinAccentTheme.orbit ||
    SuxinAccentTheme.graphite => SuxinAppearance.dark,
    // 小柒经典 8
    SuxinAccentTheme.classicWhite => SuxinAppearance.light,
    SuxinAccentTheme.black => SuxinAppearance.dark,
    _ => null,
  };

  bool get isLightNative => preferredAppearance == SuxinAppearance.light;

  NekoPalette get nativePalette =>
      paletteFor(isDark: preferredAppearance != SuxinAppearance.light);

  NekoPalette paletteFor({required bool isDark}) {
    if (isNekoTheme) {
      return _resolvePalette(spec.palette, isDark: isDark, monochrome: false);
    }
    if (isCodexTheme) {
      final base = _codexNativePalette(this);
      return _resolvePalette(
        base,
        isDark: isDark,
        monochrome: this == SuxinAccentTheme.mono,
      );
    }
    return _classicPalette(this, isDark: isDark);
  }

  Color get swatchFill => switch (this) {
    SuxinAccentTheme.white => const Color(0xFFFFFFFF),
    SuxinAccentTheme.classicWhite => const Color(0xFFFFFFFF),
    SuxinAccentTheme.black => const Color(0xFF18181B),
    SuxinAccentTheme.mono => const Color(0xFFF6F6F5),
    _ => c400,
  };

  Color get swatchEnd => switch (this) {
    SuxinAccentTheme.white => const Color(0xFFDBEAFE),
    SuxinAccentTheme.classicWhite => const Color(0xFFE4E4E7),
    SuxinAccentTheme.black => const Color(0xFF27272A),
    SuxinAccentTheme.mono => const Color(0xFF171717),
    _ => c600,
  };

  Color get swatchCheckColor => switch (this) {
    SuxinAccentTheme.white => const Color(0xFF2563EB),
    SuxinAccentTheme.classicWhite ||
    SuxinAccentTheme.mono ||
    SuxinAccentTheme.cyberpunk ||
    SuxinAccentTheme.orbit ||
    SuxinAccentTheme.graphite => const Color(0xFF18181B),
    _ => Colors.white,
  };

  static SuxinAccentTheme fromId(String? raw) {
    final norm = raw?.trim().toLowerCase() ?? '';
    for (final v in values) {
      if (v.id == norm) return v;
    }
    switch (norm) {
      case 'neko-gravity-gemini-dark':
        return SuxinAccentTheme.gemini;
      case 'neko-gravity-white-light':
        return SuxinAccentTheme.white;
      case 'light':
      case 'neko-gravity-light':
        return SuxinAccentTheme.pink;
      case 'neko-gravity-cream-light':
        return SuxinAccentTheme.cream;
      case 'neko-gravity-dark':
        return SuxinAccentTheme.dark;
      case 'neko-gravity-cyber-dark':
        return SuxinAccentTheme.cyber;
      case 'neko-gravity-orange-dark':
        return SuxinAccentTheme.orange;
      case 'neko-gravity-matcha-dark':
        return SuxinAccentTheme.matcha;
      // Codex-Manager legacy aliases (from apps/src/lib/appearance.ts)
      case 'dark-one':
        return SuxinAccentTheme.graphite;
      case 'business':
      case 'sunset':
        return SuxinAccentTheme.paper;
      case 'mint':
      case 'forest':
        return SuxinAccentTheme.grove;
      case 'grape':
        return SuxinAccentTheme.iris;
      case 'slate':
        return SuxinAccentTheme.mono;
      case 'ocean':
        return SuxinAccentTheme.tech;
      default:
        return SuxinAccentTheme.gemini;
    }
  }
}

/// 1:1 移植自 qxcnm/Codex-Manager `apps/src/app/globals.css` 的 8 套官方色板。
NekoPalette _codexNativePalette(SuxinAccentTheme theme) {
  return switch (theme) {
    SuxinAccentTheme.tech => const NekoPalette(
      isDark: false,
      background: Color(0xFFEEF1F8),
      sidebar: Color(0xFFE4E9F5),
      sidebarStrong: Color(0xFFD8E0F0),
      surface: Color(0xFFFFFFFF),
      surfaceRaised: Color(0xFFF5F7FC),
      surfaceHigh: Color(0xFFE8EDF8),
      surfaceHover: Color(0xFFDFE6F5),
      surfaceDisabled: Color(0xFFEEF1F7),
      accent: Color(0xFF4F63E5),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFF008478),
      spark: Color(0xFFD46922),
      homeGlow: Color(0x2E4F63E5),
      border: Color(0xFFDCE2EF),
      borderStrong: Color(0xFFB8C4DC),
      cardBorder: Color(0xFFDCE2EF),
      cardBorderStrong: Color(0x524F63E5),
      textPrimary: Color(0xFF1A213E),
      textSecondary: Color(0xFF3E4B68),
      textMuted: Color(0xFF596681),
      textDisabled: Color(0xFF8E9BB3),
      link: Color(0xFF2563EB),
      success: Color(0xFF047857),
      warning: Color(0xFFB45309),
      error: Color(0xFFBE123C),
    ),
    SuxinAccentTheme.cyberpunk => const NekoPalette(
      isDark: true,
      background: Color(0xFF110F1B),
      sidebar: Color(0xFF191526),
      sidebarStrong: Color(0xFF120F1C),
      surface: Color(0xFF1D192B),
      surfaceRaised: Color(0xFF262038),
      surfaceHigh: Color(0xFF2C253D),
      surfaceHover: Color(0xFF352D4B),
      surfaceDisabled: Color(0xFF1E1A2C),
      accent: Color(0xFFE2FA55),
      accentOn: Color(0xFF161320),
      accentSecondary: Color(0xFFFF62B9),
      spark: Color(0xFF3FF5D2),
      homeGlow: Color(0x30E2FA55),
      border: Color(0xFF423553),
      borderStrong: Color(0xFF5D4A76),
      cardBorder: Color(0xFF423553),
      cardBorderStrong: Color(0x5CE2FA55),
      textPrimary: Color(0xFFF5F7FA),
      textSecondary: Color(0xFFD0C7E2),
      textMuted: Color(0xFFAEB6C5),
      textDisabled: Color(0xFF6F6A85),
      link: Color(0xFF77CAFF),
      success: Color(0xFF3FF5D2),
      warning: Color(0xFFFFBF66),
      error: Color(0xFFFF62B9),
    ),
    SuxinAccentTheme.orbit => const NekoPalette(
      isDark: true,
      background: Color(0xFF071420),
      sidebar: Color(0xFF0B1F30),
      sidebarStrong: Color(0xFF06101A),
      surface: Color(0xFF102639),
      surfaceRaised: Color(0xFF17344B),
      surfaceHigh: Color(0xFF1E405C),
      surfaceHover: Color(0xFF244C6D),
      surfaceDisabled: Color(0xFF12283A),
      accent: Color(0xFF54DCFB),
      accentOn: Color(0xFF052030),
      accentSecondary: Color(0xFFB39BFF),
      spark: Color(0xFF4AEBBE),
      homeGlow: Color(0x3054DCFB),
      border: Color(0xFF24516A),
      borderStrong: Color(0xFF347091),
      cardBorder: Color(0xFF24516A),
      cardBorderStrong: Color(0x5C54DCFB),
      textPrimary: Color(0xFFF5F7FA),
      textSecondary: Color(0xFFBFD6E8),
      textMuted: Color(0xFF8FB1C9),
      textDisabled: Color(0xFF56768E),
      link: Color(0xFF63BFFF),
      success: Color(0xFF4AEBBE),
      warning: Color(0xFFFFC270),
      error: Color(0xFFFF849F),
    ),
    SuxinAccentTheme.paper => const NekoPalette(
      isDark: false,
      background: Color(0xFFF2ECDF),
      sidebar: Color(0xFFF9F4E8),
      sidebarStrong: Color(0xFFEAE2D1),
      surface: Color(0xFFFFFCF4),
      surfaceRaised: Color(0xFFF6F0E2),
      surfaceHigh: Color(0xFFECE4D1),
      surfaceHover: Color(0xFFE5DBC5),
      surfaceDisabled: Color(0xFFEFE9DC),
      accent: Color(0xFFAA482E),
      accentOn: Color(0xFFFFFDF7),
      accentSecondary: Color(0xFF517061),
      spark: Color(0xFF925718),
      homeGlow: Color(0x2EAA482E),
      border: Color(0xFFD9CFBC),
      borderStrong: Color(0xFFC2B49A),
      cardBorder: Color(0xFFD9CFBC),
      cardBorderStrong: Color(0x59AA482E),
      textPrimary: Color(0xFF352E29),
      textSecondary: Color(0xFF574D43),
      textMuted: Color(0xFF706455),
      textDisabled: Color(0xFF9C9080),
      link: Color(0xFF455F7A),
      success: Color(0xFF41715E),
      warning: Color(0xFF925718),
      error: Color(0xFFAB3048),
    ),
    SuxinAccentTheme.graphite => const NekoPalette(
      isDark: true,
      background: Color(0xFF141415),
      sidebar: Color(0xFF1B1B1C),
      sidebarStrong: Color(0xFF0F0F10),
      surface: Color(0xFF222224),
      surfaceRaised: Color(0xFF2B2B2C),
      surfaceHigh: Color(0xFF343332),
      surfaceHover: Color(0xFF3E3D3B),
      surfaceDisabled: Color(0xFF212123),
      accent: Color(0xFFEAC27B),
      accentOn: Color(0xFF201C16),
      accentSecondary: Color(0xFF79D1B6),
      spark: Color(0xFFFF9764),
      homeGlow: Color(0x2CEAC27B),
      border: Color(0xFF41403E),
      borderStrong: Color(0xFF5A5854),
      cardBorder: Color(0xFF41403E),
      cardBorderStrong: Color(0x59EAC27B),
      textPrimary: Color(0xFFF5F2EB),
      textSecondary: Color(0xFFD4D0C8),
      textMuted: Color(0xFFBAB6AF),
      textDisabled: Color(0xFF75726C),
      link: Color(0xFF92BCF5),
      success: Color(0xFF79D1B6),
      warning: Color(0xFFFF9764),
      error: Color(0xFFF68495),
    ),
    SuxinAccentTheme.grove => const NekoPalette(
      isDark: false,
      background: Color(0xFFEAF1E8),
      sidebar: Color(0xFFF2F7EE),
      sidebarStrong: Color(0xFFDFEADB),
      surface: Color(0xFFFBFDF7),
      surfaceRaised: Color(0xFFEEF5EB),
      surfaceHigh: Color(0xFFE2EEE0),
      surfaceHover: Color(0xFFD8E7D6),
      surfaceDisabled: Color(0xFFE8EFE6),
      accent: Color(0xFF12664E),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFFBB7134),
      spark: Color(0xFF965E16),
      homeGlow: Color(0x2E12664E),
      border: Color(0xFFCBDACB),
      borderStrong: Color(0xFFA8C0A9),
      cardBorder: Color(0xFFCBDACB),
      cardBorderStrong: Color(0x5212664E),
      textPrimary: Color(0xFF19342E),
      textSecondary: Color(0xFF3B544C),
      textMuted: Color(0xFF52695E),
      textDisabled: Color(0xFF849B90),
      link: Color(0xFF2E6292),
      success: Color(0xFF167652),
      warning: Color(0xFF965E16),
      error: Color(0xFFAC4655),
    ),
    SuxinAccentTheme.iris => const NekoPalette(
      isDark: false,
      background: Color(0xFFF1EFFC),
      sidebar: Color(0xFFF8F6FF),
      sidebarStrong: Color(0xFFE7E2F9),
      surface: Color(0xFFFDFCFF),
      surfaceRaised: Color(0xFFF3F0FE),
      surfaceHigh: Color(0xFFECE8FD),
      surfaceHover: Color(0xFFE2DCFA),
      surfaceDisabled: Color(0xFFEEEBF8),
      accent: Color(0xFF6741CA),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFFC54787),
      spark: Color(0xFF8142B6),
      homeGlow: Color(0x306741CA),
      border: Color(0xFFDCD5F3),
      borderStrong: Color(0xFFBFB3E8),
      cardBorder: Color(0xFFDCD5F3),
      cardBorderStrong: Color(0x526741CA),
      textPrimary: Color(0xFF251E44),
      textSecondary: Color(0xFF49406B),
      textMuted: Color(0xFF665E80),
      textDisabled: Color(0xFF978FB0),
      link: Color(0xFF385FC0),
      success: Color(0xFF087568),
      warning: Color(0xFF995412),
      error: Color(0xFFB13871),
    ),
    SuxinAccentTheme.mono => const NekoPalette(
      isDark: false,
      background: Color(0xFFF6F6F5),
      sidebar: Color(0xFFFFFFFF),
      sidebarStrong: Color(0xFFEAEAE8),
      surface: Color(0xFFFFFFFF),
      surfaceRaised: Color(0xFFEFEFED),
      surfaceHigh: Color(0xFFE5E5E3),
      surfaceHover: Color(0xFFDCDCD9),
      surfaceDisabled: Color(0xFFEDEDEB),
      accent: Color(0xFF171717),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFF5A5A59),
      spark: Color(0xFF36566B),
      homeGlow: Color(0x00000000),
      border: Color(0xFFCECECA),
      borderStrong: Color(0xFFA8A8A3),
      cardBorder: Color(0xFFCECECA),
      cardBorderStrong: Color(0xFF90908A),
      textPrimary: Color(0xFF171717),
      textSecondary: Color(0xFF3F3F3E),
      textMuted: Color(0xFF5A5A59),
      textDisabled: Color(0xFF8E8E8B),
      link: Color(0xFF36566B),
      success: Color(0xFF226452),
      warning: Color(0xFF835219),
      error: Color(0xFFA03843),
    ),
    _ => kNekoCatSpecs.first.palette,
  };
}

/// 1:1 恢复原小柒音乐 8 套双轴经典色板（极光 + 五套经典主题 + 素雅白 / 石墨黑纯色主题）。
NekoPalette _classicPalette(SuxinAccentTheme theme, {required bool isDark}) {
  final isMono =
      theme == SuxinAccentTheme.classicWhite || theme == SuxinAccentTheme.black;
  if (isMono) {
    if (isDark) {
      return const NekoPalette(
        isDark: true,
        background: Color(0xFF0D0D0F),
        sidebar: Color(0xFF111114),
        sidebarStrong: Color(0xFF0A0A0C),
        surface: Color(0xFF16161A),
        surfaceRaised: Color(0xFF1F1F24),
        surfaceHigh: Color(0xFF28282E),
        surfaceHover: Color(0xFF2E2E36),
        surfaceDisabled: Color(0xFF1C1C20),
        accent: Color(0xFFF4F4F5),
        accentOn: Color(0xFF0D0D0F),
        accentSecondary: Color(0xFFA1A1AA),
        spark: Color(0xFFD4D4D8),
        homeGlow: Color(0x00000000),
        border: Color(0xFF27272D),
        borderStrong: Color(0xFF3A3A44),
        cardBorder: Color(0xFF27272D),
        cardBorderStrong: Color(0xFF3A3A44),
        textPrimary: Color(0xFFF4F4F5),
        textSecondary: Color(0xFFB4B4BC),
        textMuted: Color(0xFF7D7D87),
        textDisabled: Color(0xFF52525B),
        link: Color(0xFF60A5FA),
        success: Color(0xFF6EE7B7),
        warning: Color(0xFFFBBF24),
        error: Color(0xFFF87171),
      );
    }
    return const NekoPalette(
      isDark: false,
      background: Color(0xFFF7F7F8),
      sidebar: Color(0xFFF2F2F4),
      sidebarStrong: Color(0xFFE8E8EC),
      surface: Color(0xFFFFFFFF),
      surfaceRaised: Color(0xFFF1F1F3),
      surfaceHigh: Color(0xFFE7E7EB),
      surfaceHover: Color(0xFFECECF0),
      surfaceDisabled: Color(0xFFEEEEF1),
      accent: Color(0xFF18181B),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFF52525B),
      spark: Color(0xFF3F3F46),
      homeGlow: Color(0x00000000),
      border: Color(0xFFE4E4E8),
      borderStrong: Color(0xFFC8C8D0),
      cardBorder: Color(0xFFE4E4E8),
      cardBorderStrong: Color(0xFFC8C8D0),
      textPrimary: Color(0xFF18181B),
      textSecondary: Color(0xFF52525B),
      textMuted: Color(0xFF71717A),
      textDisabled: Color(0xFFA1A1AA),
      link: Color(0xFF2563EB),
      success: Color(0xFF15803D),
      warning: Color(0xFFD97706),
      error: Color(0xFFDC2626),
    );
  }

  if (isDark) {
    return NekoPalette(
      isDark: true,
      background: const Color(0xFF090B10),
      sidebar: const Color(0xFF0C0F17),
      sidebarStrong: const Color(0xFF080A10),
      surface: const Color(0xFF121620),
      surfaceRaised: const Color(0xFF171D2B),
      surfaceHigh: const Color(0xFF1F2738),
      surfaceHover: const Color(0xFF243045),
      surfaceDisabled: const Color(0xFF1B2230),
      accent: theme.c400,
      accentOn: const Color(0xFF061310),
      accentSecondary: theme.c600,
      spark: theme.c400,
      homeGlow: theme.c400.withValues(alpha: 0.18),
      border: const Color(0xFF232C3F),
      borderStrong: const Color(0xFF33415A),
      cardBorder: const Color(0xFF232C3F),
      cardBorderStrong: theme.c400.withValues(alpha: 0.36),
      textPrimary: const Color(0xFFF1F5F9),
      textSecondary: const Color(0xFFB4BFD1),
      textMuted: const Color(0xFF8391A8),
      textDisabled: const Color(0xFF5D6A80),
      link: const Color(0xFF60A5FA),
      success: const Color(0xFF34D399),
      warning: const Color(0xFFFBBF24),
      error: const Color(0xFFF87171),
    );
  }
  return NekoPalette(
    isDark: false,
    background: const Color(0xFFF4F7FA),
    sidebar: const Color(0xFFECF1F7),
    sidebarStrong: const Color(0xFFE2E9F2),
    surface: const Color(0xFFFFFFFF),
    surfaceRaised: const Color(0xFFF0F4F9),
    surfaceHigh: const Color(0xFFE5ECF5),
    surfaceHover: const Color(0xFFE8EFF8),
    surfaceDisabled: const Color(0xFFEBEEF4),
    accent: theme.c500,
    accentOn: Colors.white,
    accentSecondary: theme.c600,
    spark: theme.c600,
    homeGlow: theme.c500.withValues(alpha: 0.12),
    border: const Color(0xFFE1E6EF),
    borderStrong: const Color(0xFFC5CFDF),
    cardBorder: const Color(0xFFE1E6EF),
    cardBorderStrong: theme.c500.withValues(alpha: 0.34),
    textPrimary: const Color(0xFF18202C),
    textSecondary: const Color(0xFF4B5565),
    textMuted: const Color(0xFF6C778A),
    textDisabled: const Color(0xFF9AA4B4),
    link: const Color(0xFF2563EB),
    success: const Color(0xFF15803D),
    warning: const Color(0xFFD97706),
    error: const Color(0xFFDC2626),
  );
}

/// 当主题原生明暗与当前外观一致时返回校准原色；否则自动派生高对比对应深/浅色板。
NekoPalette _resolvePalette(
  NekoPalette native, {
  required bool isDark,
  required bool monochrome,
}) {
  if (native.isDark == isDark) return native;
  if (monochrome) {
    return _classicPalette(
      isDark ? SuxinAccentTheme.black : SuxinAccentTheme.classicWhite,
      isDark: isDark,
    );
  }
  if (isDark) {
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
  final darkenedAccent =
      Color.lerp(native.accent, const Color(0xFF111827), 0.34)!;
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
    accentSecondary:
        Color.lerp(native.accentSecondary, const Color(0xFF1E293B), 0.22)!,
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

/// 全局主题控制器（24 套主题：NekoGravity 8 + Codex-Manager 8 + 小柒经典 8 × 3 外观模式）。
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
        ? (nextAccent.preferredAppearance ?? SuxinAppearance.dark)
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

/// 全端共用的动态视觉色板（统一承载 24 套主题的校准色板与层次语义）。
abstract final class AppColors {
  static SuxinAccentTheme _theme = SuxinAccentTheme.gemini;
  static bool _isDark = true;

  static void apply(SuxinAccentTheme theme, {required bool isDark}) {
    _theme = theme;
    _isDark = isDark;
  }

  static bool get isDark => _isDark;
  static SuxinAccentTheme get currentTheme => _theme;
  static bool get isMonochrome => switch (_theme) {
    SuxinAccentTheme.white => !_isDark,
    SuxinAccentTheme.mono ||
    SuxinAccentTheme.classicWhite ||
    SuxinAccentTheme.black => true,
    _ => false,
  };
  static NekoCatSpec get currentSpec => _theme.spec;

  static NekoPalette get _p => _theme.paletteFor(isDark: _isDark);

  static Color get accent => _p.accent;
  static Color get accentStrong => _p.accent;
  static Color get accentSecondary => _p.accentSecondary;
  static Color get accentDeep => _p.accentSecondary;
  static Color get spark => _p.spark;
  static Color get accentSoft => isMonochrome
      ? (_isDark
            ? Colors.white.withValues(alpha: 0.10)
            : Colors.black.withValues(alpha: 0.06))
      : _p.accent.withValues(alpha: _isDark ? 0.17 : 0.11);
  static Color get accentBorder => isMonochrome
      ? (_isDark
            ? Colors.white.withValues(alpha: 0.24)
            : Colors.black.withValues(alpha: 0.20))
      : _p.accent.withValues(alpha: _isDark ? 0.42 : 0.32);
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

/// 创建完整应用主题（24 套主题：NekoGravity 8 + Codex-Manager 8 + 小柒经典 8）。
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

/// 融合 NekoGravity homeGlow、Codex-Manager 环境渐层与经典极光背景的工作区底图。
BoxDecoration appAmbientBackdropDecoration() {
  final preset = NekoWorkshopController.instance.panelPreset;
  if (AppColors.isMonochrome) {
    return BoxDecoration(color: AppColors.background);
  }
  if (preset == CodexPanelPreset.classic) {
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
      preset == CodexPanelPreset.modern &&
      color == null &&
      !AppColors.isMonochrome;
  return BoxDecoration(
    color: useModernGradient ? null : baseColor,
    gradient: useModernGradient
        ? LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: isSidebar
                ? <Color>[
                    AppColors.sidebar,
                    Color.lerp(
                      AppColors.sidebar,
                      AppColors.sidebarStrong,
                      0.55,
                    )!,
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
    boxShadow: (elevated || preset == CodexPanelPreset.modern) &&
            AppColors.currentTheme != SuxinAccentTheme.mono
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
  final topColor = AppColors.isMonochrome
      ? AppColors.surfaceRaised
      : Color.lerp(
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
