import 'dart:convert';
import 'dart:ui';

import 'package:flutter/foundation.dart';

/// 飘落粒子几何形态（与 NekoGravity 8 套主题一一对应，零 Emoji，纯线性/矢量绘制）。
enum NekoParticleKind {
  star,
  snow,
  petal,
  diamond,
  leaf,
}

/// 盲盒轮换时各角色的专属进退场动效风格。
enum NekoAnimStyle {
  starlight('星芒瞬移浮现 / 星轨微旋消散'),
  snow('雪舞斜飘滑降 / 冰晶轻浮消融'),
  sakura('春风试探软弹 / 害羞歪头缩边'),
  pudding('布丁 Q 弹果冻 / 香草软糯融滑'),
  shadow('紫金暗影浮现 / 夜雾残影瞬隐'),
  glitch('全息 Glitch 解码 / 信号断线闪逝'),
  hop('元气三连小蹦哒 / 欢快滑溜钻边'),
  breeze('竹影微风轻摇 / 萤火静谧淡退');

  const NekoAnimStyle(this.description);
  final String description;
}

/// Codex-Manager 启发的面板质感模式（默认轻玻璃 vs 渐变玻璃层次）。
enum CodexPanelPreset {
  classic('classic', '默认轻玻璃', '更克制的玻璃边框与清爽表面层次'),
  modern('modern', '渐变质感', '渐层环境光晕、立体卡片层次与高光边框');

  const CodexPanelPreset(this.id, this.label, this.description);

  final String id;
  final String label;
  final String description;

  static CodexPanelPreset fromId(String? raw) {
    return raw?.trim().toLowerCase() == 'classic'
        ? CodexPanelPreset.classic
        : CodexPanelPreset.modern;
  }
}

/// 单套主题完整对比度校准色板（移植自 NekoGravity 8 套 seeds + Codex-Manager 层次语义）。
class NekoPalette {
  const NekoPalette({
    required this.isDark,
    required this.background,
    required this.sidebar,
    required this.sidebarStrong,
    required this.surface,
    required this.surfaceRaised,
    required this.surfaceHigh,
    required this.surfaceHover,
    required this.surfaceDisabled,
    required this.accent,
    required this.accentOn,
    required this.accentSecondary,
    required this.spark,
    required this.homeGlow,
    required this.border,
    required this.borderStrong,
    required this.cardBorder,
    required this.cardBorderStrong,
    required this.textPrimary,
    required this.textSecondary,
    required this.textMuted,
    required this.textDisabled,
    required this.link,
    required this.success,
    required this.warning,
    required this.error,
  });

  final bool isDark;
  final Color background;
  final Color sidebar;
  final Color sidebarStrong;
  final Color surface;
  final Color surfaceRaised;
  final Color surfaceHigh;
  final Color surfaceHover;
  final Color surfaceDisabled;
  final Color accent;
  final Color accentOn;
  final Color accentSecondary;
  final Color spark;
  final Color homeGlow;
  final Color border;
  final Color borderStrong;
  final Color cardBorder;
  final Color cardBorderStrong;
  final Color textPrimary;
  final Color textSecondary;
  final Color textMuted;
  final Color textDisabled;
  final Color link;
  final Color success;
  final Color warning;
  final Color error;
}

/// 单个 NekoGravity 主题/猫娘角色的离线原画、像素锁死眨眼贴片、6 帧陪伴与配色规格。
class NekoCatSpec {
  const NekoCatSpec({
    required this.id,
    required this.themeLabel,
    required this.catName,
    required this.tagline,
    required this.isLight,
    required this.lockedByDefault,
    required this.frameWidth,
    required this.frameHeight,
    required this.patchRect,
    required this.wallpaperOpacity,
    required this.particleKind,
    required this.particleColor,
    required this.sparkColor,
    required this.heartColor,
    required this.zzzColor,
    required this.animStyle,
    required this.palette,
  });

  final String id;
  final String themeLabel;
  final String catName;
  final String tagline;
  final bool isLight;
  final bool lockedByDefault;
  final double frameWidth;
  final double frameHeight;
  /// 1344 × 756 原画画布中 blink/wink 贴片的精确像素坐标（像素锁死）。
  final Rect patchRect;
  final double wallpaperOpacity;
  final NekoParticleKind particleKind;
  final Color particleColor;
  final Color sparkColor;
  final Color heartColor;
  final Color zzzColor;
  final NekoAnimStyle animStyle;
  final NekoPalette palette;

  String get avatarAsset => 'assets/neko/avatars/$id.webp';
  String get wallpaperBaseAsset => 'assets/neko/wallpapers/$id/base.webp';
  String get wallpaperBlinkAsset => 'assets/neko/wallpapers/$id/blink.webp';
  String get wallpaperWinkAsset => 'assets/neko/wallpapers/$id/wink.webp';

  String frameAsset(int frame1To6) =>
      'assets/neko/cats/$id/f${frame1To6.clamp(1, 6)}.webp';
}

/// 8 套对比度校准主题与猫娘角色静态注册表（100% 离线，零外链）。
const List<NekoCatSpec> kNekoCatSpecs = <NekoCatSpec>[
  NekoCatSpec(
    id: 'gemini',
    themeLabel: 'Gemini 星光',
    catName: 'Gemini 星光猫',
    tagline: '蓝紫渐变长卷发 · 金粉异色瞳 · 四角星配饰',
    isLight: false,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 345,
    patchRect: Rect.fromLTWH(560, 180, 228, 191),
    wallpaperOpacity: 0.96,
    particleKind: NekoParticleKind.star,
    particleColor: Color(0xFF9C94FF),
    sparkColor: Color(0xFFFBBF24),
    heartColor: Color(0xFFF472B6),
    zzzColor: Color(0xFFA5B4FC),
    animStyle: NekoAnimStyle.starlight,
    palette: NekoPalette(
      isDark: true,
      background: Color(0xFF0D0F1C),
      sidebar: Color(0xFF090B15),
      sidebarStrong: Color(0xFF060810),
      surface: Color(0xFF15182B),
      surfaceRaised: Color(0xFF1C2038),
      surfaceHigh: Color(0xFF242946),
      surfaceHover: Color(0xFF2B3154),
      surfaceDisabled: Color(0xFF171B2E),
      accent: Color(0xFF9C94FF),
      accentOn: Color(0xFF0D0B1E),
      accentSecondary: Color(0xFFF472B6),
      spark: Color(0xFFFBBF24),
      homeGlow: Color(0x309C94FF),
      border: Color(0x269C94FF),
      borderStrong: Color(0x4D9C94FF),
      cardBorder: Color(0x339C94FF),
      cardBorderStrong: Color(0x59F472B6),
      textPrimary: Color(0xFFEEF1FF),
      textSecondary: Color(0xFFC2C9E6),
      textMuted: Color(0xFF8F99BD),
      textDisabled: Color(0xFF5F688A),
      link: Color(0xFF7CC4FF),
      success: Color(0xFF6EE7B7),
      warning: Color(0xFFFCD34D),
      error: Color(0xFFFB7185),
    ),
  ),
  NekoCatSpec(
    id: 'white',
    themeLabel: '纯白雪猫',
    catName: '纯白雪猫',
    tagline: '极简纯白画布 · 冰蓝清爽点缀 · 默认保护锁',
    isLight: true,
    lockedByDefault: true,
    frameWidth: 210,
    frameHeight: 406,
    patchRect: Rect.fromLTWH(479, 83, 315, 297),
    wallpaperOpacity: 0.98,
    particleKind: NekoParticleKind.snow,
    particleColor: Color(0xFF7BB1F0),
    sparkColor: Color(0xFF60A5FA),
    heartColor: Color(0xFF60A5FA),
    zzzColor: Color(0xFF6899E0),
    animStyle: NekoAnimStyle.snow,
    palette: NekoPalette(
      isDark: false,
      background: Color(0xFFFFFFFF),
      sidebar: Color(0xFFF6F8FB),
      sidebarStrong: Color(0xFFEDF1F7),
      surface: Color(0xFFFAFBFE),
      surfaceRaised: Color(0xFFF3F6FB),
      surfaceHigh: Color(0xFFE9EFF8),
      surfaceHover: Color(0xFFE4ECF7),
      surfaceDisabled: Color(0xFFF0F3F7),
      accent: Color(0xFF3B6FD8),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFF60A5FA),
      spark: Color(0xFF2C59B8),
      homeGlow: Color(0x3893C5FD),
      border: Color(0x2664748B),
      borderStrong: Color(0x4D64748B),
      cardBorder: Color(0x3364748B),
      cardBorderStrong: Color(0x6164748B),
      textPrimary: Color(0xFF1E2430),
      textSecondary: Color(0xFF475569),
      textMuted: Color(0xFF677083),
      textDisabled: Color(0xFF94A3B8),
      link: Color(0xFF2563EB),
      success: Color(0xFF16794F),
      warning: Color(0xFFA35B00),
      error: Color(0xFFC92C54),
    ),
  ),
  NekoCatSpec(
    id: 'pink',
    themeLabel: '樱花粉猫',
    catName: '樱花粉猫',
    tagline: '柔和樱粉浅底 · 蔷薇高对比主色 · 春风花瓣',
    isLight: true,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 447,
    patchRect: Rect.fromLTWH(569, 141, 200, 160),
    wallpaperOpacity: 0.92,
    particleKind: NekoParticleKind.petal,
    particleColor: Color(0xFFF263A8),
    sparkColor: Color(0xFFF59E0B),
    heartColor: Color(0xFFF263A8),
    zzzColor: Color(0xFFB87ED8),
    animStyle: NekoAnimStyle.sakura,
    palette: NekoPalette(
      isDark: false,
      background: Color(0xFFFFF8FB),
      sidebar: Color(0xFFFDF0F6),
      sidebarStrong: Color(0xFFF9E4EE),
      surface: Color(0xFFFFFFFF),
      surfaceRaised: Color(0xFFFFFBFD),
      surfaceHigh: Color(0xFFFCE9F2),
      surfaceHover: Color(0xFFF9DFEC),
      surfaceDisabled: Color(0xFFF8EEF3),
      accent: Color(0xFFC8327A),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFFFF8EC7),
      spark: Color(0xFFB52B6E),
      homeGlow: Color(0x38FF8EC7),
      border: Color(0x24C8327A),
      borderStrong: Color(0x45C8327A),
      cardBorder: Color(0x2EC8327A),
      cardBorderStrong: Color(0x55C8327A),
      textPrimary: Color(0xFF342330),
      textSecondary: Color(0xFF5D4255),
      textMuted: Color(0xFF7F6073),
      textDisabled: Color(0xFFA98FA0),
      link: Color(0xFF2868C7),
      success: Color(0xFF1E7E56),
      warning: Color(0xFFA85D00),
      error: Color(0xFFC92A55),
    ),
  ),
  NekoCatSpec(
    id: 'cream',
    themeLabel: '奶油布丁',
    catName: '奶油布丁',
    tagline: '温润香草暖纸 · 焦糖琥珀点缀 · 轻甜柔和',
    isLight: true,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 507,
    patchRect: Rect.fromLTWH(571, 137, 206, 198),
    wallpaperOpacity: 0.94,
    particleKind: NekoParticleKind.star,
    particleColor: Color(0xFFD99B38),
    sparkColor: Color(0xFFC98528),
    heartColor: Color(0xFFE08C45),
    zzzColor: Color(0xFFC68A3E),
    animStyle: NekoAnimStyle.pudding,
    palette: NekoPalette(
      isDark: false,
      background: Color(0xFFFDF8EC),
      sidebar: Color(0xFFF7EFDC),
      sidebarStrong: Color(0xFFF0E4CA),
      surface: Color(0xFFFFFDF7),
      surfaceRaised: Color(0xFFFFFAF0),
      surfaceHigh: Color(0xFFF5E9D0),
      surfaceHover: Color(0xFFEEE0C2),
      surfaceDisabled: Color(0xFFF4EDE0),
      accent: Color(0xFFA15C10),
      accentOn: Color(0xFFFFFFFF),
      accentSecondary: Color(0xFFF5B858),
      spark: Color(0xFF9A520C),
      homeGlow: Color(0x38F5B858),
      border: Color(0x24A15C10),
      borderStrong: Color(0x45A15C10),
      cardBorder: Color(0x30A15C10),
      cardBorderStrong: Color(0x55A15C10),
      textPrimary: Color(0xFF332A1E),
      textSecondary: Color(0xFF5D4D39),
      textMuted: Color(0xFF7D6B54),
      textDisabled: Color(0xFFA99880),
      link: Color(0xFF2563AB),
      success: Color(0xFF1E7A4F),
      warning: Color(0xFF9C5600),
      error: Color(0xFFC43548),
    ),
  ),
  NekoCatSpec(
    id: 'dark',
    themeLabel: '暗夜黑猫',
    catName: '暗夜黑猫',
    tagline: '深紫夜幕暗底 · 紫金星曜微光 · 优雅静谧',
    isLight: false,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 413,
    patchRect: Rect.fromLTWH(560, 159, 207, 238),
    wallpaperOpacity: 0.94,
    particleKind: NekoParticleKind.petal,
    particleColor: Color(0xFFC084FC),
    sparkColor: Color(0xFFFCD34D),
    heartColor: Color(0xFFC084FC),
    zzzColor: Color(0xFFA5B4FC),
    animStyle: NekoAnimStyle.shadow,
    palette: NekoPalette(
      isDark: true,
      background: Color(0xFF110F17),
      sidebar: Color(0xFF0C0A11),
      sidebarStrong: Color(0xFF08070D),
      surface: Color(0xFF1B1725),
      surfaceRaised: Color(0xFF221D30),
      surfaceHigh: Color(0xFF2B253B),
      surfaceHover: Color(0xFF332C46),
      surfaceDisabled: Color(0xFF1E1A28),
      accent: Color(0xFFC084FC),
      accentOn: Color(0xFF170C24),
      accentSecondary: Color(0xFFE9C46A),
      spark: Color(0xFFFCD34D),
      homeGlow: Color(0x30C084FC),
      border: Color(0x24C084FC),
      borderStrong: Color(0x47C084FC),
      cardBorder: Color(0x30C084FC),
      cardBorderStrong: Color(0x59C084FC),
      textPrimary: Color(0xFFF2EEF9),
      textSecondary: Color(0xFFC7BED8),
      textMuted: Color(0xFF9387A8),
      textDisabled: Color(0xFF665C78),
      link: Color(0xFFA5B4FC),
      success: Color(0xFF6EE7B7),
      warning: Color(0xFFFCD34D),
      error: Color(0xFFFB7185),
    ),
  ),
  NekoCatSpec(
    id: 'cyber',
    themeLabel: '赛博电玩',
    catName: '赛博电玩',
    tagline: '深蓝霓虹电光 · 全息青蓝脉冲 · 赛博节奏',
    isLight: false,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 505,
    patchRect: Rect.fromLTWH(561, 149, 211, 214),
    wallpaperOpacity: 0.94,
    particleKind: NekoParticleKind.diamond,
    particleColor: Color(0xFF38E8FF),
    sparkColor: Color(0xFF7DD3FC),
    heartColor: Color(0xFFF472B6),
    zzzColor: Color(0xFF7DD3FC),
    animStyle: NekoAnimStyle.glitch,
    palette: NekoPalette(
      isDark: true,
      background: Color(0xFF0E1320),
      sidebar: Color(0xFF0A0E19),
      sidebarStrong: Color(0xFF070A13),
      surface: Color(0xFF161E31),
      surfaceRaised: Color(0xFF1C263E),
      surfaceHigh: Color(0xFF23304E),
      surfaceHover: Color(0xFF2A3A5E),
      surfaceDisabled: Color(0xFF182034),
      accent: Color(0xFF38E8FF),
      accentOn: Color(0xFF061923),
      accentSecondary: Color(0xFF60A5FA),
      spark: Color(0xFF7DD3FC),
      homeGlow: Color(0x2E38E8FF),
      border: Color(0x2438E8FF),
      borderStrong: Color(0x4738E8FF),
      cardBorder: Color(0x2E38E8FF),
      cardBorderStrong: Color(0x5938E8FF),
      textPrimary: Color(0xFFEAF2FF),
      textSecondary: Color(0xFFA9BCD8),
      textMuted: Color(0xFF8498BA),
      textDisabled: Color(0xFF566886),
      link: Color(0xFF60A5FA),
      success: Color(0xFF4ADE80),
      warning: Color(0xFFFBBF24),
      error: Color(0xFFF472B6),
    ),
  ),
  NekoCatSpec(
    id: 'orange',
    themeLabel: '焦糖橘猫',
    catName: '焦糖橘猫',
    tagline: '烘培暖棕深底 · 焦糖橘光点缀 · 元气治愈',
    isLight: false,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 497,
    patchRect: Rect.fromLTWH(560, 136, 213, 159),
    wallpaperOpacity: 0.94,
    particleKind: NekoParticleKind.petal,
    particleColor: Color(0xFFF59E4C),
    sparkColor: Color(0xFFFDE047),
    heartColor: Color(0xFFFB923C),
    zzzColor: Color(0xFFFCD34D),
    animStyle: NekoAnimStyle.hop,
    palette: NekoPalette(
      isDark: true,
      background: Color(0xFF1B1512),
      sidebar: Color(0xFF140F0D),
      sidebarStrong: Color(0xFF0F0B09),
      surface: Color(0xFF261E19),
      surfaceRaised: Color(0xFF2F251F),
      surfaceHigh: Color(0xFF3A2E26),
      surfaceHover: Color(0xFF45372D),
      surfaceDisabled: Color(0xFF241D18),
      accent: Color(0xFFF59E4C),
      accentOn: Color(0xFF211206),
      accentSecondary: Color(0xFFFBC184),
      spark: Color(0xFFFDE047),
      homeGlow: Color(0x30F59E4C),
      border: Color(0x24F59E4C),
      borderStrong: Color(0x47F59E4C),
      cardBorder: Color(0x30F59E4C),
      cardBorderStrong: Color(0x59F59E4C),
      textPrimary: Color(0xFFF8EFE6),
      textSecondary: Color(0xFFCFBEAF),
      textMuted: Color(0xFFA89484),
      textDisabled: Color(0xFF756458),
      link: Color(0xFF93C5FD),
      success: Color(0xFF86EFAC),
      warning: Color(0xFFFDE047),
      error: Color(0xFFFCA5A5),
    ),
  ),
  NekoCatSpec(
    id: 'matcha',
    themeLabel: '抹茶森系',
    catName: '抹茶森系',
    tagline: '深林茶绿暗底 · 清透嫩叶暖金 · 护眼森系',
    isLight: false,
    lockedByDefault: false,
    frameWidth: 210,
    frameHeight: 501,
    patchRect: Rect.fromLTWH(578, 201, 194, 114),
    wallpaperOpacity: 0.94,
    particleKind: NekoParticleKind.leaf,
    particleColor: Color(0xFF86D99A),
    sparkColor: Color(0xFFFDE68A),
    heartColor: Color(0xFFF28B82),
    zzzColor: Color(0xFFB7EBC3),
    animStyle: NekoAnimStyle.breeze,
    palette: NekoPalette(
      isDark: true,
      background: Color(0xFF171F1A),
      sidebar: Color(0xFF111814),
      sidebarStrong: Color(0xFF0D120F),
      surface: Color(0xFF202B24),
      surfaceRaised: Color(0xFF28362D),
      surfaceHigh: Color(0xFF314238),
      surfaceHover: Color(0xFF3A4E42),
      surfaceDisabled: Color(0xFF1F2923),
      accent: Color(0xFF86D99A),
      accentOn: Color(0xFF0D1F12),
      accentSecondary: Color(0xFFF3D078),
      spark: Color(0xFFFDE68A),
      homeGlow: Color(0x2E86D99A),
      border: Color(0x2486D99A),
      borderStrong: Color(0x4786D99A),
      cardBorder: Color(0x3086D99A),
      cardBorderStrong: Color(0x5986D99A),
      textPrimary: Color(0xFFEDF5EE),
      textSecondary: Color(0xFFB8CCBC),
      textMuted: Color(0xFF8FA695),
      textDisabled: Color(0xFF607465),
      link: Color(0xFF8DD3E8),
      success: Color(0xFF86EFAC),
      warning: Color(0xFFF3D078),
      error: Color(0xFFF28B82),
    ),
  ),
];

NekoCatSpec nekoSpecById(String? raw) {
  final norm = _normalizeLegacyNekoId(raw);
  for (final spec in kNekoCatSpecs) {
    if (spec.id == norm) return spec;
  }
  return kNekoCatSpecs.first;
}

String _normalizeLegacyNekoId(String? raw) {
  switch (raw?.trim().toLowerCase() ?? '') {
    case 'gemini':
    case 'aurora':
    case 'violet':
    case 'neko-gravity-gemini-dark':
      return 'gemini';
    case 'white':
    case 'neko-gravity-white-light':
      return 'white';
    case 'pink':
    case 'rose':
    case 'light':
    case 'neko-gravity-light':
      return 'pink';
    case 'cream':
    case 'neko-gravity-cream-light':
      return 'cream';
    case 'dark':
    case 'black':
    case 'neko-gravity-dark':
      return 'dark';
    case 'cyber':
    case 'blue':
    case 'neko-gravity-cyber-dark':
      return 'cyber';
    case 'orange':
    case 'amber':
    case 'neko-gravity-orange-dark':
      return 'orange';
    case 'matcha':
    case 'emerald':
    case 'neko-gravity-matcha-dark':
      return 'matcha';
    default:
      return 'gemini';
  }
}

/// 单个主题的猫娘工坊混搭配置（单只 / 2-7 只盲盒 / 8 只全员盲盒 + 停留时长 + 首页动态壁纸角色）。
class NekoThemeMixConfig {
  const NekoThemeMixConfig({
    required this.cats,
    required this.staySeconds,
    required this.homeCat,
  });

  factory NekoThemeMixConfig.defaultFor(String themeId) {
    final id = nekoSpecById(themeId).id;
    return NekoThemeMixConfig(
      cats: <String>[id],
      staySeconds: 24,
      homeCat: id,
    );
  }

  final List<String> cats;
  final int staySeconds;
  final String homeCat;

  bool get isSingle => cats.length <= 1;
  bool get isAllBlindBox => cats.length >= kNekoCatSpecs.length;
  bool get isBlindBox => cats.length > 1;

  bool isDefaultFor(String themeId) {
    final id = nekoSpecById(themeId).id;
    return cats.length == 1 && cats.first == id && homeCat == id;
  }

  String statusBadgeText(String themeId, {required bool isLocked}) {
    if (isLocked && isDefaultFor(themeId)) {
      return '已锁定 · 默认雪猫';
    }
    if (isAllBlindBox) {
      return '全员盲盒 · ${cats.length}只';
    }
    if (isBlindBox) {
      return '盲盒 · ${cats.length}只';
    }
    final first = nekoSpecById(cats.isEmpty ? themeId : cats.first);
    return '单只 · ${first.catName}';
  }

  NekoThemeMixConfig copyWith({
    List<String>? cats,
    int? staySeconds,
    String? homeCat,
  }) {
    final nextCats = (cats ?? this.cats)
        .map((c) => nekoSpecById(c).id)
        .toSet()
        .toList(growable: false);
    return NekoThemeMixConfig(
      cats: nextCats.isEmpty ? <String>[nekoSpecById(this.homeCat).id] : nextCats,
      staySeconds: (staySeconds ?? this.staySeconds).clamp(12, 45),
      homeCat: nekoSpecById(homeCat ?? this.homeCat).id,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
    'cats': cats,
    'staySeconds': staySeconds,
    'homeCat': homeCat,
  };

  factory NekoThemeMixConfig.fromJson(
    String themeId,
    Map<String, dynamic>? json,
  ) {
    final def = NekoThemeMixConfig.defaultFor(themeId);
    if (json == null) return def;
    final rawCats = json['cats'];
    final parsedCats = rawCats is List
        ? rawCats
              .map((e) => nekoSpecById(e?.toString()).id)
              .toSet()
              .toList(growable: false)
        : def.cats;
    final stay = int.tryParse(json['staySeconds']?.toString() ?? '') ?? 24;
    final home = json['homeCat']?.toString();
    return NekoThemeMixConfig(
      cats: parsedCats.isEmpty ? def.cats : parsedCats,
      staySeconds: stay.clamp(12, 45),
      homeCat: home == null || home.trim().isEmpty
          ? def.homeCat
          : nekoSpecById(home).id,
    );
  }
}

/// NekoGravity 猫娘工坊全局状态管理器（离线持久化 + 纯白主题会话级保护锁）。
class NekoWorkshopController extends ChangeNotifier {
  NekoWorkshopController._();

  static final NekoWorkshopController instance = NekoWorkshopController._();

  bool _wallpaperEnabled = true;
  bool _particlesEnabled = true;
  bool _peekerEnabled = true;
  bool _peekerOnAllThemes = false;
  CodexPanelPreset _panelPreset = CodexPanelPreset.modern;

  /// 纯白主题保护锁：每次应用启动默认锁定（不持久化），需在工坊点击「临时解锁」才允许当前会话修改。
  bool _whiteSessionUnlocked = false;

  final Map<String, NekoThemeMixConfig> _mixes = <String, NekoThemeMixConfig>{
    for (final spec in kNekoCatSpecs)
      spec.id: NekoThemeMixConfig.defaultFor(spec.id),
  };

  ValueChanged<String>? _onPersistJson;

  bool get wallpaperEnabled => _wallpaperEnabled;
  bool get particlesEnabled => _particlesEnabled;
  bool get peekerEnabled => _peekerEnabled;
  bool get peekerOnAllThemes => _peekerOnAllThemes;
  CodexPanelPreset get panelPreset => _panelPreset;
  bool get whiteSessionUnlocked => _whiteSessionUnlocked;

  void bindPersistence(ValueChanged<String>? callback) {
    _onPersistJson = callback;
  }

  bool isThemeLocked(String themeId) {
    final spec = nekoSpecById(themeId);
    return spec.lockedByDefault && !_whiteSessionUnlocked;
  }

  NekoThemeMixConfig mixFor(String themeId) {
    final id = nekoSpecById(themeId).id;
    return _mixes[id] ?? NekoThemeMixConfig.defaultFor(id);
  }

  /// 为测试或切换会话重置纯白临时解锁态。
  void resetSessionLocks() {
    if (!_whiteSessionUnlocked) return;
    _whiteSessionUnlocked = false;
    notifyListeners();
  }

  void unlockWhiteForSession() {
    if (_whiteSessionUnlocked) return;
    _whiteSessionUnlocked = true;
    notifyListeners();
  }

  void lockWhiteAgain() {
    if (!_whiteSessionUnlocked) return;
    _whiteSessionUnlocked = false;
    notifyListeners();
  }

  void setWallpaperEnabled(bool value) {
    if (_wallpaperEnabled == value) return;
    _wallpaperEnabled = value;
    _saveAndNotify();
  }

  void setParticlesEnabled(bool value) {
    if (_particlesEnabled == value) return;
    _particlesEnabled = value;
    _saveAndNotify();
  }

  void setPeekerEnabled(bool value) {
    if (_peekerEnabled == value) return;
    _peekerEnabled = value;
    _saveAndNotify();
  }

  void setPeekerOnAllThemes(bool value) {
    if (_peekerOnAllThemes == value) return;
    _peekerOnAllThemes = value;
    _saveAndNotify();
  }

  void setPanelPreset(CodexPanelPreset preset) {
    if (_panelPreset == preset) return;
    _panelPreset = preset;
    _saveAndNotify();
  }

  /// 在 4×2 八宫格中切换某个猫娘是否在当前主题的随机轮换池中（至少保留 1 只）。
  bool toggleCatInPool(String themeId, String catId) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    final cid = nekoSpecById(catId).id;
    final cur = mixFor(tid);
    final next = List<String>.from(cur.cats);
    if (next.contains(cid)) {
      if (next.length <= 1) return false;
      next.remove(cid);
    } else {
      next.add(cid);
    }
    _mixes[tid] = cur.copyWith(cats: next);
    _saveAndNotify();
    return true;
  }

  bool setSingleCat(String themeId, String catId) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    final cid = nekoSpecById(catId).id;
    final cur = mixFor(tid);
    _mixes[tid] = cur.copyWith(cats: <String>[cid]);
    _saveAndNotify();
    return true;
  }

  bool setAllCatsBlindBox(String themeId) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    final cur = mixFor(tid);
    _mixes[tid] = cur.copyWith(
      cats: kNekoCatSpecs.map((s) => s.id).toList(growable: false),
    );
    _saveAndNotify();
    return true;
  }

  bool setStaySeconds(String themeId, int seconds) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    final cur = mixFor(tid);
    _mixes[tid] = cur.copyWith(staySeconds: seconds);
    _saveAndNotify();
    return true;
  }

  bool setHomeCat(String themeId, String catId) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    final cur = mixFor(tid);
    _mixes[tid] = cur.copyWith(homeCat: catId);
    _saveAndNotify();
    return true;
  }

  bool resetThemeMix(String themeId) {
    final tid = nekoSpecById(themeId).id;
    if (isThemeLocked(tid)) return false;
    _mixes[tid] = NekoThemeMixConfig.defaultFor(tid);
    _saveAndNotify();
    return true;
  }

  void loadFromJsonString(String raw) {
    if (raw.trim().isEmpty) return;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) return;
      _wallpaperEnabled = decoded['wallpaperEnabled'] != false;
      _particlesEnabled = decoded['particlesEnabled'] != false;
      _peekerEnabled = decoded['peekerEnabled'] != false;
      _peekerOnAllThemes = decoded['peekerOnAllThemes'] == true;
      _panelPreset = CodexPanelPreset.fromId(decoded['panelPreset']?.toString());
      final mixesRaw = decoded['mixes'];
      if (mixesRaw is Map) {
        for (final spec in kNekoCatSpecs) {
          final entry = mixesRaw[spec.id];
          if (entry is Map<String, dynamic>) {
            _mixes[spec.id] = NekoThemeMixConfig.fromJson(spec.id, entry);
          } else if (entry is Map) {
            _mixes[spec.id] = NekoThemeMixConfig.fromJson(
              spec.id,
              entry.map((k, v) => MapEntry(k.toString(), v)),
            );
          }
        }
      }
      notifyListeners();
    } on Object {
      // Malformed JSON falls back safely to defaults.
    }
  }

  String toJsonString() {
    return jsonEncode(<String, dynamic>{
      'wallpaperEnabled': _wallpaperEnabled,
      'particlesEnabled': _particlesEnabled,
      'peekerEnabled': _peekerEnabled,
      'peekerOnAllThemes': _peekerOnAllThemes,
      'panelPreset': _panelPreset.id,
      'mixes': <String, dynamic>{
        for (final entry in _mixes.entries) entry.key: entry.value.toJson(),
      },
    });
  }

  void _saveAndNotify() {
    _onPersistJson?.call(toJsonString());
    notifyListeners();
  }
}
