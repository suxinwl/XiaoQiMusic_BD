import 'package:flutter/material.dart';

import '../api/music_api.dart';
import '../models/music_source.dart';
import '../models/playlist.dart';
import '../models/song.dart';
import '../theme/app_theme.dart';
import 'music_source_badge.dart';
import 'neko/neko_dynamic_wallpaper.dart';
import 'suxin_network_image.dart';

/// 情绪频段电台项（点击触发后端真实搜索并直接播放）。
class MoodStation {
  const MoodStation({
    required this.id,
    required this.title,
    required this.subtitle,
    required this.query,
    required this.icon,
    required this.accent,
  });

  final String id;
  final String title;
  final String subtitle;
  final String query;
  final IconData icon;
  final Color accent;
}

const List<MoodStation> kXiaoQiMoodStations = <MoodStation>[
  MoodStation(
    id: 'cyber',
    title: '赛博霓虹',
    subtitle: '电子 / 沉浸',
    query: '电音 节奏',
    icon: Icons.bolt_rounded,
    accent: Color(0xFF00E5B0),
  ),
  MoodStation(
    id: 'lofi',
    title: '深夜微醺',
    subtitle: '民谣 / 疗愈',
    query: '深夜 治愈',
    icon: Icons.nightlight_round,
    accent: Color(0xFF8B5CF6),
  ),
  MoodStation(
    id: 'acg',
    title: '热血次元',
    subtitle: 'ACG / 燃向',
    query: '动漫 燃曲',
    icon: Icons.local_fire_department_rounded,
    accent: Color(0xFFF43F5E),
  ),
];

const List<(String, String)> kDiscoverPlatformFilters = <(String, String)>[
  ('all', '聚合'),
  ('wy', '网易云'),
  ('tx', 'QQ'),
  ('kg', '酷狗'),
  ('kw', '酷我'),
  ('mg', '咪咕'),
  ('qs', '汽水'),
];

const List<String> kNeteaseSceneTags = <String>[
  '全部',
  '华语',
  '流行',
  '怀旧',
  '古风',
  '摇滚',
  '民谣',
  '轻音乐',
  '电子',
  '欧美',
  '日语',
  '说唱',
  'ACG',
  '治愈',
];

/// 1:1 复刻 xiaoqi_music.tsx 发现页：极光 Hero Banner、情绪电台、实时聚合热歌榜、官方六平台榜单、个人歌单与精选歌单广场。
class XiaoQiDiscoverPage extends StatefulWidget {
  const XiaoQiDiscoverPage({
    super.key,
    required this.selectedSource,
    required this.aggregateMode,
    required this.serverOnline,
    required this.serverLatencyMs,
    required this.desktopLyricsVisible,
    required this.loadingDiscover,
    required this.hotSongs,
    required this.songLists,
    required this.leaderboards,
    required this.selectedSong,
    required this.isPlaying,
    required this.onTapSearchBar,
    required this.onSelectSource,
    required this.onSelectAggregate,
    required this.onPlayHeroDaily,
    required this.onOpenVinylMode,
    required this.onTapMoodStation,
    required this.onPlayHotSong,
    required this.onDownloadSong,
    required this.onAddSongToPlaylist,
    required this.onOpenSongList,
    required this.onOpenLeaderboard,
    required this.onImportByLink,
    required this.onToggleDesktopLyrics,
    required this.onToggleQuickAppearance,
    required this.onRefresh,
    this.member,
    this.onTapMember,
    this.personalPlaylists = const <Playlist>[],
    this.onOpenPersonalPlaylist,
    this.coverUrlResolver,
    this.boardSource = 'all',
    this.onSelectBoardSource,
    this.squareSource = 'all',
    this.onSelectSquareSource,
    this.squareTag = '全部',
    this.onSelectSquareTag,
    this.onOpenAccountImport,
    this.accessLocked = false,
    this.accessLockMode = 'open',
    this.onUnlockAccess,
    this.embeddedInDesktopWorkspace = false,
  });

  final MusicSource selectedSource;
  final bool aggregateMode;
  final bool serverOnline;
  final int? serverLatencyMs;
  final bool desktopLyricsVisible;
  final bool loadingDiscover;
  final List<Song> hotSongs;
  final List<DiscoverSongList> songLists;
  final List<DiscoverLeaderboard> leaderboards;
  final Song? selectedSong;
  final bool isPlaying;
  final MemberProfile? member;
  final VoidCallback? onTapMember;
  final List<Playlist> personalPlaylists;
  final ValueChanged<Playlist>? onOpenPersonalPlaylist;
  final String Function(String url, {int size})? coverUrlResolver;
  final String boardSource;
  final ValueChanged<String>? onSelectBoardSource;
  final String squareSource;
  final ValueChanged<String>? onSelectSquareSource;
  final String squareTag;
  final ValueChanged<String>? onSelectSquareTag;
  final VoidCallback? onOpenAccountImport;
  final bool accessLocked;
  final String accessLockMode;
  final VoidCallback? onUnlockAccess;
  final bool embeddedInDesktopWorkspace;
  final VoidCallback onTapSearchBar;
  final ValueChanged<MusicSource> onSelectSource;
  final VoidCallback onSelectAggregate;
  final VoidCallback onPlayHeroDaily;
  final VoidCallback onOpenVinylMode;
  final ValueChanged<MoodStation> onTapMoodStation;
  final void Function(List<Song> queue, int index) onPlayHotSong;
  final ValueChanged<Song> onDownloadSong;
  final ValueChanged<Song> onAddSongToPlaylist;
  final ValueChanged<DiscoverSongList> onOpenSongList;
  final ValueChanged<DiscoverLeaderboard> onOpenLeaderboard;
  final VoidCallback onImportByLink;
  final VoidCallback onToggleDesktopLyrics;
  final VoidCallback onToggleQuickAppearance;
  final Future<void> Function() onRefresh;

  @override
  State<XiaoQiDiscoverPage> createState() => _XiaoQiDiscoverPageState();
}

class _XiaoQiDiscoverPageState extends State<XiaoQiDiscoverPage>
    with SingleTickerProviderStateMixin {
  late final AnimationController _vinylCtrl = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 12),
  );
  bool _ultraCompact = false;
  bool _showAllBoards = false;
  bool _showAllSquare = false;

  String _resolveCover(String url, {int size = 300}) {
    final trimmed = url.trim();
    if (trimmed.isEmpty) return '';
    return widget.coverUrlResolver?.call(trimmed, size: size) ?? trimmed;
  }

  @override
  void initState() {
    super.initState();
    if (widget.isPlaying) _vinylCtrl.repeat();
  }

  @override
  void didUpdateWidget(covariant XiaoQiDiscoverPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.isPlaying != widget.isPlaying) {
      if (widget.isPlaying) {
        _vinylCtrl.repeat();
      } else {
        _vinylCtrl.stop(canceled: false);
      }
    }
  }

  @override
  void dispose() {
    _vinylCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final embedded = widget.embeddedInDesktopWorkspace;
    return RefreshIndicator(
      color: AppColors.accent,
      onRefresh: widget.onRefresh,
      child: ListView(
        key: ValueKey<String>(
          embedded ? 'desktop-discover-page' : 'mobile-discover-page',
        ),
        padding: EdgeInsets.fromLTRB(16, embedded ? 14 : 10, 16, 20),
        children: <Widget>[
          if (embedded) _buildDesktopEmbeddedHeader() else _buildBrandHeader(),
          if (widget.accessLocked && widget.onUnlockAccess != null) ...<Widget>[
            const SizedBox(height: 12),
            _buildAccessLockedBanner(),
          ],
          if (!embedded) ...<Widget>[
            const SizedBox(height: 14),
            _buildSearchTrigger(),
            const SizedBox(height: 10),
            _buildSourcePills(),
          ],
          const SizedBox(height: 16),
          _buildHeroBanner(),
          const SizedBox(height: 20),
          _buildMoodStations(),
          const SizedBox(height: 20),
          _buildHotSongsSection(),
          const SizedBox(height: 18),
          _buildOfficialLeaderboardsSection(),
          const SizedBox(height: 18),
          _buildPersonalPlaylistsSection(),
          const SizedBox(height: 18),
          _buildFeaturedPlaylistsSection(),
        ],
      ),
    );
  }

  Widget _buildDesktopEmbeddedHeader() {
    final latencyText = widget.serverOnline
        ? '本地六平台无损引擎${widget.serverLatencyMs != null ? ' · ${widget.serverLatencyMs}ms' : ' · 就绪'}'
        : '本地引擎连接检测中…';
    return Row(
      children: <Widget>[
        Icon(Icons.explore_rounded, size: 20, color: AppColors.accentStrong),
        const SizedBox(width: 8),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                '发现音乐',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: AppColors.textPrimary,
                  fontSize: 17,
                  fontWeight: FontWeight.w800,
                ),
              ),
              const SizedBox(height: 2),
              Row(
                children: <Widget>[
                  Container(
                    width: 6,
                    height: 6,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      color: widget.serverOnline
                          ? AppColors.accent
                          : AppColors.warning,
                    ),
                  ),
                  const SizedBox(width: 5),
                  Flexible(
                    child: Text(
                      latencyText,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 11,
                      ),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        _SquareHeaderBtn(
          key: const ValueKey<String>('discover-refresh-btn'),
          tooltip: '刷新榜单与精选歌单',
          active: false,
          onTap: () => widget.onRefresh(),
          child: Icon(
            Icons.refresh_rounded,
            size: 18,
            color: AppColors.textSecondary,
          ),
        ),
        const SizedBox(width: 7),
        _SquareHeaderBtn(
          key: const ValueKey<String>('discover-appearance-btn'),
          tooltip: '切换暗夜/浅色模式',
          active: false,
          onTap: widget.onToggleQuickAppearance,
          child: Icon(
            AppColors.isDark
                ? Icons.light_mode_rounded
                : Icons.dark_mode_rounded,
            size: 18,
            color: AppColors.textSecondary,
          ),
        ),
      ],
    );
  }

  Widget _buildAccessLockedBanner() {
    final isMember = widget.accessLockMode == 'member';
    return Container(
      key: const ValueKey<String>('discover-access-lock-banner'),
      padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 11),
      decoration: BoxDecoration(
        color: AppColors.accentSoft,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.accentBorder),
      ),
      child: Row(
        children: <Widget>[
          Icon(
            isMember ? Icons.verified_user_rounded : Icons.lock_outline_rounded,
            size: 19,
            color: AppColors.accentStrong,
          ),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              isMember
                  ? '服务端已开启会员访问保护，登录后即可加载六平台官方榜单与歌单广场'
                  : '服务端已开启访问口令保护，输入口令即可解锁官方榜单与歌单广场',
              style: TextStyle(
                color: AppColors.textPrimary,
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          const SizedBox(width: 8),
          FilledButton.tonal(
            key: const ValueKey<String>('discover-unlock-access-btn'),
            onPressed: widget.onUnlockAccess,
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.accent,
              foregroundColor: AppColors.accentOn,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              minimumSize: const Size(0, 32),
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            child: Text(
              isMember ? '去登录' : '输口令',
              style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w800),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildBrandHeader() {
    final latencyText = widget.serverOnline
        ? '六平台无损聚合${widget.serverLatencyMs != null ? ' · ${widget.serverLatencyMs}ms' : ' · 在线'}'
        : '节点连接检测中…';
    return Row(
      children: <Widget>[
        Container(
          width: 42,
          height: 42,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            boxShadow: <BoxShadow>[
              BoxShadow(
                color: AppColors.accent.withValues(alpha: 0.30),
                blurRadius: 14,
              ),
            ],
          ),
          clipBehavior: Clip.antiAlias,
          child: Image.asset(
            'assets/icon/xiaoqi-music-icon.png',
            fit: BoxFit.cover,
            errorBuilder: (_, _, _) => Container(
              decoration: BoxDecoration(gradient: AppColors.brandGradient),
              alignment: Alignment.center,
              child: Icon(
                Icons.music_note_rounded,
                size: 20,
                color: AppColors.accentOn,
              ),
            ),
          ),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Flexible(
                    child: Text(
                      MusicApi.appDisplayName,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 18,
                        fontWeight: FontWeight.w800,
                        letterSpacing: -0.3,
                      ),
                    ),
                  ),
                  const SizedBox(width: 6),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 2,
                    ),
                    decoration: BoxDecoration(
                      gradient: AppColors.brandGradient,
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Text(
                      'Hi-Res',
                      style: TextStyle(
                        color: AppColors.accentOn,
                        fontSize: 9,
                        fontWeight: FontWeight.w900,
                        letterSpacing: 0.4,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 2),
              Row(
                children: <Widget>[
                  Container(
                    width: 6,
                    height: 6,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      color: widget.serverOnline
                          ? AppColors.accent
                          : AppColors.warning,
                    ),
                  ),
                  const SizedBox(width: 5),
                  Flexible(
                    child: Text(
                      latencyText,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10.5,
                      ),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        if (widget.onTapMember != null) ...<Widget>[
          _SquareHeaderBtn(
            key: const ValueKey<String>('discover-member-btn'),
            tooltip: widget.member != null
                ? '个人中心 · ${widget.member!.displayName}'
                : '登录 / 注册个人账号',
            active: widget.member != null,
            onTap: widget.onTapMember!,
            child: widget.member != null
                ? Text(
                    widget.member!.avatarFallbackText,
                    style: TextStyle(
                      color: AppColors.accentStrong,
                      fontSize: 13,
                      fontWeight: FontWeight.w900,
                    ),
                  )
                : Icon(
                    Icons.person_outline_rounded,
                    size: 18,
                    color: AppColors.textSecondary,
                  ),
          ),
          const SizedBox(width: 7),
        ],
        _SquareHeaderBtn(
          key: const ValueKey<String>('discover-desktop-lyrics-btn'),
          tooltip: widget.desktopLyricsVisible ? '关闭桌面歌词' : '开启桌面歌词',
          active: widget.desktopLyricsVisible,
          onTap: widget.onToggleDesktopLyrics,
          child: Text(
            '词',
            style: TextStyle(
              color: widget.desktopLyricsVisible
                  ? AppColors.accent
                  : AppColors.textSecondary,
              fontSize: 13,
              fontWeight: FontWeight.w800,
            ),
          ),
        ),
        const SizedBox(width: 7),
        _SquareHeaderBtn(
          key: const ValueKey<String>('discover-appearance-btn'),
          tooltip: '切换暗夜/浅色模式',
          active: false,
          onTap: widget.onToggleQuickAppearance,
          child: Icon(
            AppColors.isDark
                ? Icons.light_mode_rounded
                : Icons.dark_mode_rounded,
            size: 18,
            color: AppColors.textSecondary,
          ),
        ),
      ],
    );
  }

  Widget _buildSearchTrigger() {
    return InkWell(
      key: const ValueKey<String>('discover-search-trigger'),
      onTap: widget.onTapSearchBar,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 11),
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: AppColors.border),
        ),
        child: Row(
          children: <Widget>[
            Icon(Icons.search_rounded, size: 19, color: AppColors.accent),
            const SizedBox(width: 9),
            Expanded(
              child: Text(
                '搜索全网无损歌曲、歌手或专辑…',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: AppColors.textMuted, fontSize: 12.5),
              ),
            ),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
              decoration: BoxDecoration(
                color: AppColors.accentSecondary.withValues(alpha: 0.16),
                borderRadius: BorderRadius.circular(8),
              ),
              child: Text(
                '6大音源聚合',
                style: TextStyle(
                  color: AppColors.accentSecondary,
                  fontSize: 10,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildSourcePills() {
    return SizedBox(
      height: 34,
      child: ListView(
        scrollDirection: Axis.horizontal,
        children: <Widget>[
          _SourceCapsule(
            key: const ValueKey<String>('music-source-all'),
            label: '全网聚合',
            active: widget.aggregateMode,
            onTap: widget.onSelectAggregate,
          ),
          const SizedBox(width: 7),
          for (final src in MusicSource.values) ...<Widget>[
            _SourceCapsule(
              key: ValueKey<String>('music-source-${src.storageValue}'),
              label: src.shortLabel,
              active: !widget.aggregateMode && widget.selectedSource == src,
              onTap: () => widget.onSelectSource(src),
            ),
            const SizedBox(width: 7),
          ],
        ],
      ),
    );
  }

  Widget _buildHeroBanner() {
    final workshop = NekoWorkshopController.instance;
    final themeCtrl = SuxinThemeController.instance;
    final isLight = !AppColors.isDark;
    final heroTitleColor = AppColors.textPrimary;
    final heroSubColor = AppColors.textSecondary;
    final pillBg = AppColors.accentSoft;
    final pillTextColor = AppColors.accentStrong;
    final vinylBtnBg = AppColors.surfaceRaised.withValues(alpha: 0.86);
    final vinylBtnBorder = AppColors.cardBorderStrong;
    final vinylBtnFg = AppColors.textPrimary;

    return AnimatedBuilder(
      animation: Listenable.merge(<Listenable>[workshop, themeCtrl]),
      builder: (context, _) {
        final activeTheme = themeCtrl.accent;
        final isNeko = activeTheme.isNekoTheme;
        final liveMix = workshop.mixFor(activeTheme.id);
        final liveSpec = nekoSpecById(liveMix.homeCat);
        final showNekoLayer =
            isNeko && (workshop.wallpaperEnabled || workshop.particlesEnabled);
        return Container(
          key: const ValueKey<String>('discover-hero-banner'),
          clipBehavior: Clip.antiAlias,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(22),
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: isLight
                  ? <Color>[
                      AppColors.surface,
                      Color.lerp(
                        AppColors.surface,
                        AppColors.isMonochrome
                            ? AppColors.surfaceRaised
                            : AppColors.sidebar,
                        0.72,
                      )!,
                    ]
                  : <Color>[
                      AppColors.surface,
                      Color.lerp(
                        AppColors.background,
                        AppColors.isMonochrome
                            ? AppColors.surfaceHigh
                            : AppColors.accentSecondary,
                        0.16,
                      )!,
                      AppColors.sidebar,
                    ],
            ),
            border: Border.all(color: AppColors.cardBorderStrong),
            boxShadow: <BoxShadow>[
              BoxShadow(
                color: isLight || AppColors.isMonochrome
                    ? AppColors.shadowSoft
                    : AppColors.accent.withValues(alpha: 0.16),
                blurRadius: isLight ? 18 : 24,
                offset: const Offset(0, 8),
              ),
            ],
          ),
          child: Stack(
            children: <Widget>[
              if (showNekoLayer)
                Positioned.fill(
                  child: NekoDynamicWallpaper(
                    spec: liveSpec,
                    showArtwork: workshop.wallpaperEnabled,
                    showParticles: workshop.particlesEnabled,
                    artworkOpacity: isLight ? 0.56 : 0.46,
                    alignment: Alignment.centerRight,
                  ),
                ),
              if (showNekoLayer)
                // Contrast-calibrated readability scrim preserving artwork on right side
                Positioned.fill(
                  child: IgnorePointer(
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.centerLeft,
                          end: Alignment.centerRight,
                          colors: <Color>[
                            AppColors.surface.withValues(
                              alpha: isLight ? 0.84 : 0.86,
                            ),
                            AppColors.surface.withValues(
                              alpha: isLight ? 0.42 : 0.52,
                            ),
                            AppColors.surface.withValues(
                              alpha: isLight ? 0.04 : 0.12,
                            ),
                          ],
                          stops: const <double>[0.0, 0.56, 1.0],
                        ),
                      ),
                    ),
                  ),
                ),
              Padding(
                padding: const EdgeInsets.all(18),
                child: Row(
                  children: <Widget>[
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 9,
                              vertical: 3,
                            ),
                            decoration: BoxDecoration(
                              color: pillBg,
                              borderRadius: BorderRadius.circular(999),
                              border: Border.all(color: AppColors.accentBorder),
                            ),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: <Widget>[
                                Icon(
                                  Icons.auto_awesome_outlined,
                                  size: 12,
                                  color: pillTextColor,
                                ),
                                const SizedBox(width: 4),
                                Flexible(
                                  child: Text(
                                    isNeko
                                        ? '${liveSpec.catName} · 每日无损灵感推荐'
                                        : '${activeTheme.label} · 每日无损灵感推荐',
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: pillTextColor,
                                      fontSize: 10.5,
                                      fontWeight: FontWeight.w700,
                                    ),
                                  ),
                                ),
                              ],
                            ),
                          ),
                          const SizedBox(height: 9),
                          Text(
                            '星光漫游：打破次元壁的热血与深邃',
                            style: TextStyle(
                              color: heroTitleColor,
                              fontSize: 17,
                              fontWeight: FontWeight.w800,
                              height: 1.28,
                            ),
                          ),
                          const SizedBox(height: 5),
                          Text(
                            '网易云 · QQ · 酷狗 · 酷我 · 咪咕 · 汽水 官方榜单与无损直推',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: heroSubColor, fontSize: 11),
                          ),
                      const SizedBox(height: 12),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: <Widget>[
                          InkWell(
                            key: const ValueKey<String>('discover-hero-play'),
                            onTap: widget.onPlayHeroDaily,
                            borderRadius: BorderRadius.circular(999),
                            child: Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 14,
                                vertical: 8,
                              ),
                              decoration: BoxDecoration(
                                gradient: AppColors.brandGradient,
                                borderRadius: BorderRadius.circular(999),
                              ),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: <Widget>[
                                  Icon(
                                    Icons.play_arrow_rounded,
                                    size: 16,
                                    color: AppColors.accentOn,
                                  ),
                                  const SizedBox(width: 4),
                                  Text(
                                    '一键畅听',
                                    style: TextStyle(
                                      color: AppColors.accentOn,
                                      fontSize: 12,
                                      fontWeight: FontWeight.w800,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                          InkWell(
                            key: const ValueKey<String>('discover-hero-vinyl'),
                            onTap: widget.onOpenVinylMode,
                            borderRadius: BorderRadius.circular(999),
                            child: Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 12,
                                vertical: 8,
                              ),
                              decoration: BoxDecoration(
                                color: vinylBtnBg,
                                borderRadius: BorderRadius.circular(999),
                                border: Border.all(color: vinylBtnBorder),
                              ),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: <Widget>[
                                  Icon(
                                    Icons.album_rounded,
                                    size: 15,
                                    color: vinylBtnFg,
                                  ),
                                  const SizedBox(width: 4),
                                  Text(
                                    '黑胶模式',
                                    style: TextStyle(
                                      color: vinylBtnFg,
                                      fontSize: 12,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 10),
                GestureDetector(
                  onTap: widget.onPlayHeroDaily,
                  child: RotationTransition(
                    turns: _vinylCtrl,
                    child: Container(
                      width: 72,
                      height: 72,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: const RadialGradient(
                          colors: <Color>[
                            Color(0xFF262D38),
                            Color(0xFF10131A),
                            Color(0xFF05070B),
                          ],
                        ),
                        border: Border.all(
                          color: AppColors.isMonochrome
                              ? AppColors.borderStrong
                              : AppColors.accent.withValues(alpha: 0.45),
                          width: 1.5,
                        ),
                        boxShadow: AppColors.isMonochrome
                            ? null
                            : <BoxShadow>[
                                BoxShadow(
                                  color: AppColors.accent.withValues(
                                    alpha: 0.25,
                                  ),
                                  blurRadius: 16,
                                ),
                              ],
                      ),
                      alignment: Alignment.center,
                      child: Container(
                        width: 28,
                        height: 28,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          gradient: AppColors.brandGradient,
                        ),
                        child: Icon(
                          Icons.play_arrow_rounded,
                          size: 16,
                          color: AppColors.accentOn,
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
        );
      },
    );
  }

  Widget _buildMoodStations() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(
          children: <Widget>[
            Icon(Icons.radio_rounded, size: 17, color: AppColors.accent),
            const SizedBox(width: 6),
            Text(
              '情绪频段电台',
              style: TextStyle(
                color: AppColors.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w800,
              ),
            ),
            const Spacer(),
            Text(
              '无损流式直推',
              style: TextStyle(color: AppColors.textMuted, fontSize: 10.5),
            ),
          ],
        ),
        const SizedBox(height: 10),
        Row(
          children: <Widget>[
            for (var i = 0; i < kXiaoQiMoodStations.length; i++) ...<Widget>[
              Expanded(
                child: _MoodStationCard(
                  station: kXiaoQiMoodStations[i],
                  onTap: () => widget.onTapMoodStation(kXiaoQiMoodStations[i]),
                ),
              ),
              if (i < kXiaoQiMoodStations.length - 1) const SizedBox(width: 9),
            ],
          ],
        ),
      ],
    );
  }

  Widget _buildHotSongsSection() {
    final preview = widget.hotSongs.take(8).toList(growable: false);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Row(
          children: <Widget>[
            Icon(
              Icons.local_fire_department_rounded,
              size: 18,
              color: AppColors.isMonochrome
                  ? AppColors.textPrimary
                  : const Color(0xFFFF6B4A),
            ),
            const SizedBox(width: 6),
            Text(
              '全网聚合热歌榜',
              style: TextStyle(
                color: AppColors.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w800,
              ),
            ),
            const Spacer(),
            InkWell(
              onTap: widget.onTapSearchBar,
              child: Text(
                '聚合搜索 →',
                style: TextStyle(
                  color: AppColors.accentStrong,
                  fontSize: 11.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 10),
        if (widget.loadingDiscover && preview.isEmpty)
          Container(
            padding: const EdgeInsets.symmetric(vertical: 28),
            decoration: appPanelDecoration(radius: 18),
            alignment: Alignment.center,
            child: Column(
              children: <Widget>[
                SizedBox.square(
                  dimension: 22,
                  child: CircularProgressIndicator(
                    strokeWidth: 2,
                    color: AppColors.accent,
                  ),
                ),
                const SizedBox(height: 10),
                Text(
                  '正在拉取实时榜单曲目…',
                  style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                ),
              ],
            ),
          )
        else if (preview.isEmpty)
          Container(
            padding: const EdgeInsets.symmetric(vertical: 22, horizontal: 16),
            decoration: appPanelDecoration(radius: 18),
            child: Row(
              children: <Widget>[
                Icon(Icons.music_note_rounded, color: AppColors.accent),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    '点击上方搜索框或情绪电台，立即畅听六平台无损曲库',
                    style: TextStyle(
                      color: AppColors.textSecondary,
                      fontSize: 12,
                    ),
                  ),
                ),
              ],
            ),
          )
        else
          Column(
            children: <Widget>[
              for (var i = 0; i < preview.length; i++) ...<Widget>[
                _HotSongCard(
                  rank: i + 1,
                  song: preview[i],
                  resolvedCoverUrl: _resolveCover(preview[i].coverUrl, size: 120),
                  active: widget.selectedSong?.mediaKey == preview[i].mediaKey,
                  isPlaying: widget.isPlaying,
                  onTap: () => widget.onPlayHotSong(widget.hotSongs, i),
                  onDownload: () => widget.onDownloadSong(preview[i]),
                  onAddToPlaylist: () => widget.onAddSongToPlaylist(preview[i]),
                ),
                if (i < preview.length - 1) const SizedBox(height: 8),
              ],
            ],
          ),
      ],
    );
  }

  String _platformShortLabel(String raw) {
    return switch (raw.toLowerCase()) {
      'wy' || 'netease' => '网易云',
      'tx' || 'qq' => 'QQ',
      'kg' || 'kugou' => '酷狗',
      'kw' || 'kuwo' => '酷我',
      'mg' || 'migu' => '咪咕',
      'qs' || 'qishui' || 'soda' || 'douyin' => '汽水',
      _ => raw.toUpperCase(),
    };
  }

  Widget _buildMiniFilterRow({
    required Key key,
    required List<(String, String)> items,
    required String activeId,
    required ValueChanged<String>? onSelect,
    String keyPrefix = 'filter',
  }) {
    return SizedBox(
      key: key,
      height: 30,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        itemCount: items.length,
        separatorBuilder: (_, _) => const SizedBox(width: 6),
        itemBuilder: (context, index) {
          final (id, label) = items[index];
          final active = activeId == id;
          return InkWell(
            key: ValueKey<String>('$keyPrefix-$id'),
            onTap: onSelect == null ? null : () => onSelect(id),
            borderRadius: BorderRadius.circular(999),
            child: AnimatedContainer(
              duration: AppDurations.fast,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: active ? AppColors.accentSoft : AppColors.surface,
                borderRadius: BorderRadius.circular(999),
                border: Border.all(
                  color: active ? AppColors.accentBorder : AppColors.border,
                ),
              ),
              child: Text(
                label,
                style: TextStyle(
                  color: active
                      ? AppColors.accentStrong
                      : AppColors.textSecondary,
                  fontSize: 11,
                  fontWeight: active ? FontWeight.w800 : FontWeight.w600,
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  int _gridColumnsForWidth(double width) {
    if (width >= 1080) return _ultraCompact ? 12 : 6;
    if (width >= 580) return _ultraCompact ? 8 : 6;
    return _ultraCompact ? 6 : 4;
  }

  Widget _buildDensityToggle(double width) {
    final normalLabel = width >= 580 ? '6列' : '4列';
    final compactLabel = width >= 1080 ? '12列' : '6列';
    return Container(
      key: const ValueKey<String>('discover-density-toggle'),
      padding: const EdgeInsets.all(2),
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: AppColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          _DensityPill(
            label: normalLabel,
            active: !_ultraCompact,
            onTap: () => setState(() => _ultraCompact = false),
          ),
          _DensityPill(
            label: compactLabel,
            active: _ultraCompact,
            onTap: () => setState(() => _ultraCompact = true),
          ),
        ],
      ),
    );
  }

  Widget _buildOfficialLeaderboardsSection() {
    final total = widget.leaderboards.length;
    final boards = _showAllBoards
        ? widget.leaderboards
        : widget.leaderboards.take(12).toList(growable: false);
    return LayoutBuilder(
      builder: (context, constraints) {
        final cols = _gridColumnsForWidth(constraints.maxWidth);
        return Column(
          key: const ValueKey<String>('discover-official-boards-section'),
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Icon(Icons.emoji_events_rounded, size: 17, color: AppColors.accent),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    '官方自带榜单',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 14.5,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                if (total > 12) ...<Widget>[
                  InkWell(
                    key: const ValueKey<String>('discover-boards-expand-btn'),
                    onTap: () => setState(() => _showAllBoards = !_showAllBoards),
                    borderRadius: BorderRadius.circular(999),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                      child: Text(
                        _showAllBoards ? '收起' : '全部($total)',
                        style: TextStyle(
                          color: AppColors.accentStrong,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 4),
                ],
                _buildDensityToggle(constraints.maxWidth),
              ],
            ),
            const SizedBox(height: 8),
            _buildMiniFilterRow(
              key: const ValueKey<String>('discover-board-platform-switcher'),
              items: kDiscoverPlatformFilters,
              activeId: widget.boardSource,
              onSelect: (id) {
                setState(() => _showAllBoards = false);
                widget.onSelectBoardSource?.call(id);
              },
              keyPrefix: 'board-source',
            ),
            const SizedBox(height: 9),
            if (boards.isNotEmpty)
              GridView.builder(
                shrinkWrap: true,
                physics: const NeverScrollableScrollPhysics(),
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: cols,
                  mainAxisSpacing: cols >= 6 ? 6 : 8,
                  crossAxisSpacing: cols >= 6 ? 6 : 8,
                  childAspectRatio: cols >= 6 ? 0.74 : 0.78,
                ),
                itemCount: boards.length,
                itemBuilder: (context, index) {
                  final item = boards[index];
                  final plat = _platformShortLabel(item.source);
                  return _FeaturedCoverCard(
                    title: item.name,
                    badge: plat,
                    coverUrl: _resolveCover(item.coverUrl, size: 300),
                    compact: cols >= 6,
                    onTap: () => widget.onOpenLeaderboard(item),
                  );
                },
              )
            else
              Container(
                padding: const EdgeInsets.all(12),
                decoration: appPanelDecoration(radius: 14),
                child: Row(
                  children: <Widget>[
                    Icon(Icons.leaderboard_rounded, size: 18, color: AppColors.accent),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        widget.loadingDiscover
                            ? '正在拉取网易云 / QQ / 酷狗 / 酷我 / 咪咕 / 汽水官方榜单…'
                            : '下拉刷新加载热歌榜、飙升榜、新歌榜、国风榜与黑胶 VIP 榜',
                        style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
                      ),
                    ),
                  ],
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _buildFeaturedPlaylistsSection() {
    final total = widget.songLists.length;
    final lists = _showAllSquare
        ? widget.songLists
        : widget.songLists.take(12).toList(growable: false);
    return LayoutBuilder(
      builder: (context, constraints) {
        final cols = _gridColumnsForWidth(constraints.maxWidth);
        return Column(
          key: const ValueKey<String>('discover-curated-square-section'),
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Icon(Icons.auto_awesome_rounded, size: 17, color: AppColors.accentSecondary),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    '精选跨平台歌单广场',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 14.5,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                if (total > 12)
                  InkWell(
                    key: const ValueKey<String>('discover-square-expand-btn'),
                    onTap: () => setState(() => _showAllSquare = !_showAllSquare),
                    borderRadius: BorderRadius.circular(999),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                      child: Text(
                        _showAllSquare ? '收起' : '全部($total)',
                        style: TextStyle(
                          color: AppColors.accentStrong,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 8),
            _buildMiniFilterRow(
              key: const ValueKey<String>('discover-square-platform-switcher'),
              items: kDiscoverPlatformFilters,
              activeId: widget.squareSource,
              onSelect: (id) {
                setState(() => _showAllSquare = false);
                widget.onSelectSquareSource?.call(id);
              },
              keyPrefix: 'square-source',
            ),
            if (widget.squareSource == 'wy') ...<Widget>[
              const SizedBox(height: 7),
              _buildMiniFilterRow(
                key: const ValueKey<String>('discover-square-netease-tags'),
                items: <(String, String)>[
                  for (final tag in kNeteaseSceneTags) (tag, tag),
                ],
                activeId: widget.squareTag,
                onSelect: (tag) {
                  setState(() => _showAllSquare = false);
                  widget.onSelectSquareTag?.call(tag);
                },
                keyPrefix: 'square-tag',
              ),
            ],
            const SizedBox(height: 9),
            if (lists.isNotEmpty)
              GridView.builder(
                shrinkWrap: true,
                physics: const NeverScrollableScrollPhysics(),
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: cols,
                  mainAxisSpacing: cols >= 6 ? 6 : 8,
                  crossAxisSpacing: cols >= 6 ? 6 : 8,
                  childAspectRatio: cols >= 6 ? 0.74 : 0.78,
                ),
                itemCount: lists.length,
                itemBuilder: (context, index) {
                  final item = lists[index];
                  return _FeaturedCoverCard(
                    title: item.name,
                    badge: item.playCount.isNotEmpty
                        ? item.playCount
                        : _platformShortLabel(item.source),
                    coverUrl: _resolveCover(item.coverUrl, size: 300),
                    compact: cols >= 6,
                    onTap: () => widget.onOpenSongList(item),
                  );
                },
              )
            else
              Container(
                padding: const EdgeInsets.all(12),
                decoration: appPanelDecoration(radius: 14),
                child: Row(
                  children: <Widget>[
                    Icon(Icons.playlist_play_rounded, size: 18, color: AppColors.accent),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        widget.loadingDiscover
                            ? '正在加载六平台精选歌单广场…'
                            : '切换上方平台标签或下拉刷新浏览六平台精选歌单',
                        style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
                      ),
                    ),
                  ],
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _buildPersonalPlaylistsSection() {
    final items = widget.personalPlaylists.take(12).toList(growable: false);
    return LayoutBuilder(
      builder: (context, constraints) {
        final cols = _gridColumnsForWidth(constraints.maxWidth);
        return Column(
          key: const ValueKey<String>('discover-personal-playlists-section'),
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Icon(Icons.folder_special_rounded, size: 17, color: AppColors.accent),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    '个人导入的歌单 (${widget.personalPlaylists.length})',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 14.5,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                if (widget.onOpenAccountImport != null) ...<Widget>[
                  InkWell(
                    key: const ValueKey<String>('discover-personal-account-sync-btn'),
                    onTap: widget.onOpenAccountImport,
                    borderRadius: BorderRadius.circular(999),
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3.5),
                      decoration: BoxDecoration(
                        color: AppColors.accentSoft,
                        borderRadius: BorderRadius.circular(999),
                        border: Border.all(color: AppColors.accentBorder),
                      ),
                      child: Text(
                        '账号同步',
                        style: TextStyle(
                          color: AppColors.accentStrong,
                          fontSize: 10.5,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 6),
                ],
                InkWell(
                  key: const ValueKey<String>('discover-personal-link-import-btn'),
                  onTap: widget.onImportByLink,
                  borderRadius: BorderRadius.circular(999),
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3.5),
                    decoration: BoxDecoration(
                      color: AppColors.surface,
                      borderRadius: BorderRadius.circular(999),
                      border: Border.all(color: AppColors.border),
                    ),
                    child: Text(
                      '链接导入',
                      style: TextStyle(
                        color: AppColors.textSecondary,
                        fontSize: 10.5,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 9),
            if (items.isNotEmpty)
              GridView.builder(
                shrinkWrap: true,
                physics: const NeverScrollableScrollPhysics(),
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: cols,
                  mainAxisSpacing: cols >= 6 ? 6 : 8,
                  crossAxisSpacing: cols >= 6 ? 6 : 8,
                  childAspectRatio: cols >= 6 ? 0.74 : 0.78,
                ),
                itemCount: items.length,
                itemBuilder: (context, index) {
                  final pl = items[index];
                  return _FeaturedCoverCard(
                    title: pl.name,
                    badge: '${pl.songs.length}首',
                    coverUrl: _resolveCover(pl.coverUrl, size: 300),
                    compact: cols >= 6,
                    onTap: () => widget.onOpenPersonalPlaylist?.call(pl),
                  );
                },
              )
            else
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
                decoration: appPanelDecoration(radius: 14),
                child: Row(
                  children: <Widget>[
                    Icon(Icons.link_rounded, size: 17, color: AppColors.accent),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        '支持六平台（含汽水音乐）账号登录同步或粘贴歌单链接/酷狗码导入',
                        style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
                      ),
                    ),
                  ],
                ),
              ),
          ],
        );
      },
    );
  }
}

class _SquareHeaderBtn extends StatelessWidget {
  const _SquareHeaderBtn({
    super.key,
    required this.tooltip,
    required this.active,
    required this.onTap,
    required this.child,
  });

  final String tooltip;
  final bool active;
  final VoidCallback onTap;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(12),
        child: Container(
          width: 36,
          height: 36,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? AppColors.accentSoft : AppColors.surface,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(
              color: active ? AppColors.accentBorder : AppColors.border,
            ),
          ),
          child: child,
        ),
      ),
    );
  }
}

class _SourceCapsule extends StatelessWidget {
  const _SourceCapsule({
    super.key,
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: AnimatedContainer(
        duration: AppDurations.fast,
        padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 6),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          gradient: active ? AppColors.brandGradient : null,
          color: active ? null : AppColors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active ? Colors.transparent : AppColors.border,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: active ? AppColors.accentOn : AppColors.textSecondary,
            fontSize: 12,
            fontWeight: active ? FontWeight.w800 : FontWeight.w600,
          ),
        ),
      ),
    );
  }
}

class _MoodStationCard extends StatelessWidget {
  const _MoodStationCard({required this.station, required this.onTap});

  final MoodStation station;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final isMono = AppColors.isMonochrome;
    final iconColor = isMono ? AppColors.textPrimary : station.accent;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.all(11),
        decoration: BoxDecoration(
          color: isMono ? AppColors.surface : null,
          gradient: isMono
              ? null
              : LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: <Color>[
                    station.accent.withValues(
                      alpha: AppColors.isDark ? 0.20 : 0.14,
                    ),
                    AppColors.surface,
                  ],
                ),
          borderRadius: BorderRadius.circular(16),
          border: Border.all(
            color: isMono
                ? AppColors.border
                : station.accent.withValues(alpha: 0.34),
          ),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: <Widget>[
                Icon(station.icon, size: 18, color: iconColor),
                Icon(
                  Icons.play_circle_filled_rounded,
                  size: 17,
                  color: isMono ? AppColors.textSecondary : station.accent,
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              station.title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: AppColors.textPrimary,
                fontSize: 12.5,
                fontWeight: FontWeight.w800,
              ),
            ),
            const SizedBox(height: 2),
            Text(
              station.subtitle,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: AppColors.textMuted, fontSize: 10),
            ),
          ],
        ),
      ),
    );
  }
}

class _HotSongCard extends StatelessWidget {
  const _HotSongCard({
    required this.rank,
    required this.song,
    required this.resolvedCoverUrl,
    required this.active,
    required this.isPlaying,
    required this.onTap,
    required this.onDownload,
    required this.onAddToPlaylist,
  });

  final int rank;
  final Song song;
  final String resolvedCoverUrl;
  final bool active;
  final bool isPlaying;
  final VoidCallback onTap;
  final VoidCallback onDownload;
  final VoidCallback onAddToPlaylist;

  String get _qualityTag {
    final qs = song.availableQualities;
    if (qs.contains('master')) return 'HR';
    if (qs.contains('flac')) return 'SQ';
    return 'HQ';
  }

  @override
  Widget build(BuildContext context) {
    final rankColor = AppColors.isMonochrome
        ? switch (rank) {
            1 => AppColors.textPrimary,
            2 => AppColors.textSecondary,
            3 => AppColors.textSecondary,
            _ => AppColors.textMuted,
          }
        : switch (rank) {
            1 => const Color(0xFF00E5B0),
            2 => const Color(0xFF7C4DFF),
            3 => const Color(0xFFF59E0B),
            _ => AppColors.textMuted,
          };
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.fromLTRB(10, 9, 6, 9),
        decoration: BoxDecoration(
          color: active ? AppColors.accentSoft : AppColors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(
            color: active ? AppColors.accentBorder : AppColors.border,
          ),
        ),
        child: Row(
          children: <Widget>[
            SizedBox(
              width: 24,
              child: Text(
                rank.toString().padLeft(2, '0'),
                textAlign: TextAlign.center,
                style: TextStyle(
                  color: rankColor,
                  fontSize: 12.5,
                  fontWeight: FontWeight.w900,
                ),
              ),
            ),
            const SizedBox(width: 6),
            ClipRRect(
              borderRadius: BorderRadius.circular(10),
              child: SizedBox(
                width: 44,
                height: 44,
                child: resolvedCoverUrl.trim().isNotEmpty
                    ? SuxinNetworkImage(
                        url: resolvedCoverUrl,
                        fit: BoxFit.cover,
                        errorBuilder: (_, _, _) => _fallbackCover(),
                      )
                    : _fallbackCover(),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Flexible(
                        child: Text(
                          song.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: active
                                ? AppColors.accentStrong
                                : AppColors.textPrimary,
                            fontSize: 13.5,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                      const SizedBox(width: 5),
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 5,
                          vertical: 1.5,
                        ),
                        decoration: BoxDecoration(
                          color: AppColors.accentSoft,
                          borderRadius: BorderRadius.circular(5),
                        ),
                        child: Text(
                          _qualityTag,
                          style: TextStyle(
                            color: AppColors.accentStrong,
                            fontSize: 9,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 3),
                  Row(
                    children: <Widget>[
                      MusicSourceBadge(source: song.source, compact: true),
                      const SizedBox(width: 5),
                      Expanded(
                        child: Text(
                          song.album.isNotEmpty
                              ? '${song.artistText} · ${song.album}'
                              : song.artistText,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: AppColors.textMuted,
                            fontSize: 10.5,
                          ),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
            IconButton(
              tooltip: '下载歌曲',
              onPressed: onDownload,
              visualDensity: VisualDensity.compact,
              icon: Icon(
                Icons.download_rounded,
                size: 18,
                color: AppColors.textMuted,
              ),
            ),
            IconButton(
              tooltip: '添加到歌单',
              onPressed: onAddToPlaylist,
              visualDensity: VisualDensity.compact,
              icon: Icon(
                Icons.playlist_add_rounded,
                size: 19,
                color: AppColors.textMuted,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _fallbackCover() {
    return Container(
      color: AppColors.surfaceHigh,
      alignment: Alignment.center,
      child: Icon(Icons.music_note_rounded, size: 18, color: AppColors.accent),
    );
  }
}

class _DensityPill extends StatelessWidget {
  const _DensityPill({
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
        decoration: BoxDecoration(
          color: active ? AppColors.accent : Colors.transparent,
          borderRadius: BorderRadius.circular(999),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: active ? AppColors.accentOn : AppColors.textMuted,
            fontSize: 9.5,
            fontWeight: FontWeight.w800,
          ),
        ),
      ),
    );
  }
}

class _FeaturedCoverCard extends StatelessWidget {
  const _FeaturedCoverCard({
    required this.title,
    required this.badge,
    required this.coverUrl,
    required this.onTap,
    this.compact = false,
  });

  final String title;
  final String badge;
  final String coverUrl;
  final VoidCallback onTap;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final radius = compact ? 9.0 : 11.0;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(radius),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(radius),
              child: Stack(
                fit: StackFit.expand,
                children: <Widget>[
                  coverUrl.trim().isNotEmpty
                      ? SuxinNetworkImage(
                          url: coverUrl,
                          fit: BoxFit.cover,
                          errorBuilder: (_, _, _) => Container(
                            decoration: BoxDecoration(
                              gradient: AppColors.brandGradient,
                            ),
                            child: Icon(
                              Icons.queue_music_rounded,
                              color: Colors.white,
                              size: compact ? 18 : 22,
                            ),
                          ),
                        )
                      : Container(
                          decoration: BoxDecoration(
                            gradient: AppColors.brandGradient,
                          ),
                          child: Icon(
                            Icons.queue_music_rounded,
                            color: Colors.white,
                            size: compact ? 18 : 22,
                          ),
                        ),
                  Positioned(
                    right: 3,
                    top: 3,
                    child: Container(
                      padding: EdgeInsets.symmetric(
                        horizontal: compact ? 3.5 : 4.5,
                        vertical: 1.5,
                      ),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.56),
                        borderRadius: BorderRadius.circular(5),
                      ),
                      child: Text(
                        badge,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: Colors.white,
                          fontSize: compact ? 7.0 : 8.0,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 4),
          Text(
            title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: compact ? 9.5 : 10.5,
              fontWeight: FontWeight.w600,
              height: 1.2,
            ),
          ),
        ],
      ),
    );
  }
}
