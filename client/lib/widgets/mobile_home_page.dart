import 'dart:async';

import 'package:flutter/material.dart';

import '../api/music_api.dart';
import '../models/client_account.dart';
import '../models/music_source.dart';
import '../models/playlist.dart';
import '../models/song.dart';
import '../platform/app_platform.dart';
import '../theme/app_theme.dart';
import 'music_source_badge.dart';
import 'server_routing_card.dart';
import 'suxin_network_image.dart';
import 'xiaoqi_modals.dart';

const List<String> _fallbackHotKeywords = <String>[
  '周杰伦',
  '林俊杰',
  '邓紫棋',
  '告五人',
  '薛之谦',
  '陈奕迅',
  '毛不易',
  '动漫燃曲',
];

/// 聚合搜索页：支持「全网聚合」与六平台单源搜索、实时热搜词云、无损标签与快捷操作。
class MobileSearchPage extends StatelessWidget {
  const MobileSearchPage({
    super.key,
    required this.controller,
    required this.focusNode,
    required this.searching,
    required this.account,
    required this.source,
    this.aggregateMode = false,
    this.hotKeywords = const <String>[],
    required this.accountAvatarUrl,
    required this.openingAccountLogin,
    required this.songs,
    required this.selectedSong,
    required this.playing,
    required this.error,
    required this.searched,
    required this.lastQuery,
    required this.downloadingSongKeys,
    required this.downloadProgress,
    required this.onSearch,
    this.onQuickKeywordTap,
    this.onSelectAggregate,
    this.onSelectSource,
    required this.onAccountPressed,
    required this.onSelect,
    required this.onTogglePlayback,
    required this.onDownload,
    required this.onPlayMv,
    required this.onAddToPlaylist,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final bool searching;
  final ClientAccountSession? account;
  final MusicSource source;
  final bool aggregateMode;
  final List<String> hotKeywords;
  final String accountAvatarUrl;
  final bool openingAccountLogin;
  final List<Song> songs;
  final Song? selectedSong;
  final bool playing;
  final String? error;
  final bool searched;
  final String lastQuery;
  final Set<String> downloadingSongKeys;
  final Map<String, double?> downloadProgress;
  final VoidCallback onSearch;
  final ValueChanged<String>? onQuickKeywordTap;
  final VoidCallback? onSelectAggregate;
  final ValueChanged<MusicSource>? onSelectSource;
  final VoidCallback onAccountPressed;
  final ValueChanged<Song> onSelect;
  final VoidCallback onTogglePlayback;
  final ValueChanged<Song> onDownload;
  final ValueChanged<Song> onPlayMv;
  final ValueChanged<Song> onAddToPlaylist;

  @override
  Widget build(BuildContext context) {
    final effectiveKeywords =
        hotKeywords.isNotEmpty ? hotKeywords.take(12).toList() : _fallbackHotKeywords;
    return Column(
      key: const ValueKey<String>('mobile-search-page'),
      children: <Widget>[
        _MobileHeader(
          title: '聚合搜索',
          subtitle: aggregateMode
              ? '全网六平台并行聚合 · 无损匹配'
              : '${source.label} · 精准单源直搜',
          trailing: _MobileAccountButton(
            account: account,
            avatarUrl: accountAvatarUrl,
            loading: openingAccountLogin,
            onPressed: onAccountPressed,
          ),
        ),
        if (onSelectSource != null)
          SizedBox(
            height: 34,
            child: ListView(
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: 16),
              children: <Widget>[
                if (onSelectAggregate != null) ...<Widget>[
                  _SearchSourcePill(
                    key: const ValueKey<String>('search-source-all'),
                    label: '全网聚合',
                    active: aggregateMode,
                    onTap: onSelectAggregate!,
                  ),
                  const SizedBox(width: 7),
                ],
                for (final src in MusicSource.values) ...<Widget>[
                  _SearchSourcePill(
                    key: ValueKey<String>('search-source-${src.storageValue}'),
                    label: src.shortLabel,
                    active: !aggregateMode && source == src,
                    onTap: () => onSelectSource!(src),
                  ),
                  const SizedBox(width: 7),
                ],
              ],
            ),
          ),
        const SizedBox(height: 8),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 10),
          child: TextField(
            key: const ValueKey<String>('mobile-search-field'),
            controller: controller,
            focusNode: focusNode,
            textInputAction: TextInputAction.search,
            onSubmitted: (_) => onSearch(),
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: 14,
              fontWeight: FontWeight.w500,
            ),
            decoration: InputDecoration(
              hintText: '搜索歌曲、歌手、专辑或动漫燃曲…',
              prefixIcon: Icon(
                Icons.search_rounded,
                size: 20,
                color: AppColors.accent,
              ),
              suffixIcon: IconButton(
                key: const ValueKey<String>('mobile-search-button'),
                tooltip: '搜索歌曲',
                onPressed: searching ? null : onSearch,
                icon: searching
                    ? const SizedBox.square(
                        dimension: 18,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.arrow_forward_rounded, size: 20),
                color: AppColors.accent,
              ),
              contentPadding: const EdgeInsets.symmetric(vertical: 12),
            ),
          ),
        ),
        Expanded(
          child: _MobileSearchResults(
            songs: songs,
            selectedSong: selectedSong,
            playing: playing,
            searching: searching,
            error: error,
            searched: searched,
            lastQuery: lastQuery,
            hotKeywords: effectiveKeywords,
            onQuickKeywordTap: onQuickKeywordTap,
            downloadingSongKeys: downloadingSongKeys,
            downloadProgress: downloadProgress,
            onSelect: onSelect,
            onTogglePlayback: onTogglePlayback,
            onDownload: onDownload,
            onPlayMv: onPlayMv,
            onAddToPlaylist: onAddToPlaylist,
          ),
        ),
      ],
    );
  }
}

class _SearchSourcePill extends StatelessWidget {
  const _SearchSourcePill({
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
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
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
            fontSize: 11.5,
            fontWeight: active ? FontWeight.w800 : FontWeight.w600,
          ),
        ),
      ),
    );
  }
}

class _MobileSearchResults extends StatelessWidget {
  const _MobileSearchResults({
    required this.songs,
    required this.selectedSong,
    required this.playing,
    required this.searching,
    required this.error,
    required this.searched,
    required this.lastQuery,
    required this.hotKeywords,
    required this.onQuickKeywordTap,
    required this.downloadingSongKeys,
    required this.downloadProgress,
    required this.onSelect,
    required this.onTogglePlayback,
    required this.onDownload,
    required this.onPlayMv,
    required this.onAddToPlaylist,
  });

  final List<Song> songs;
  final Song? selectedSong;
  final bool playing;
  final bool searching;
  final String? error;
  final bool searched;
  final String lastQuery;
  final List<String> hotKeywords;
  final ValueChanged<String>? onQuickKeywordTap;
  final Set<String> downloadingSongKeys;
  final Map<String, double?> downloadProgress;
  final ValueChanged<Song> onSelect;
  final VoidCallback onTogglePlayback;
  final ValueChanged<Song> onDownload;
  final ValueChanged<Song> onPlayMv;
  final ValueChanged<Song> onAddToPlaylist;

  @override
  Widget build(BuildContext context) {
    if (searching && songs.isEmpty) {
      return Center(
        child: CircularProgressIndicator(strokeWidth: 2, color: AppColors.accent),
      );
    }
    if (error != null) {
      return _MobileEmptyState(
        icon: Icons.cloud_off_rounded,
        title: '搜索失败',
        description: error!,
      );
    }
    if (songs.isEmpty) {
      if (searched) {
        return _MobileEmptyState(
          icon: Icons.search_off_rounded,
          title: '没有找到“$lastQuery”',
          description: '试试更短的关键词，或切换“全网聚合”跨平台搜索',
        );
      }
      return ListView(
        padding: const EdgeInsets.fromLTRB(16, 6, 16, 20),
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(
                Icons.local_fire_department_rounded,
                size: 16,
                color: AppColors.accent,
              ),
              const SizedBox(width: 6),
              Text(
                '全网实时热搜',
                style: TextStyle(
                  color: AppColors.textPrimary,
                  fontSize: 13.5,
                  fontWeight: FontWeight.w800,
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              for (final word in hotKeywords)
                ActionChip(
                  label: Text(word),
                  backgroundColor: AppColors.surface,
                  side: BorderSide(color: AppColors.border),
                  labelStyle: TextStyle(
                    color: AppColors.textSecondary,
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                  onPressed: onQuickKeywordTap == null
                      ? null
                      : () => onQuickKeywordTap!(word),
                ),
            ],
          ),
        ],
      );
    }
    return ListView.separated(
      key: const ValueKey<String>('mobile-search-results'),
      padding: const EdgeInsets.fromLTRB(8, 0, 8, 12),
      itemCount: songs.length + 1,
      separatorBuilder: (_, index) => index == 0
          ? const SizedBox.shrink()
          : Divider(height: 1, indent: 66, color: AppColors.border),
      itemBuilder: (context, index) {
        if (index == 0) {
          return Padding(
            padding: const EdgeInsets.fromLTRB(10, 2, 10, 4),
            child: Row(
              children: <Widget>[
                Text(
                  '聚合搜索结果',
                  style: TextStyle(
                    color: AppColors.textSecondary,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const Spacer(),
                Text(
                  '${songs.length} 首',
                  style: TextStyle(color: AppColors.textMuted, fontSize: 10.5),
                ),
              ],
            ),
          );
        }
        final song = songs[index - 1];
        return MobileSongRow(
          song: song,
          selected: selectedSong?.mediaKey == song.mediaKey,
          playing: playing,
          downloading: downloadingSongKeys.contains(song.mediaKey),
          downloadProgress: downloadProgress[song.mediaKey],
          onTap: () => onSelect(song),
          onTogglePlayback: onTogglePlayback,
          onDownload: () => onDownload(song),
          onPlayMv: song.hasMv ? () => onPlayMv(song) : null,
          onAddToPlaylist: () => onAddToPlaylist(song),
        );
      },
    );
  }
}

/// 曲库主页：极光资产卡片 + 四大快捷入口 + 本地歌单 + 远程歌单。
class MobileLibraryPage extends StatelessWidget {
  const MobileLibraryPage({
    super.key,
    required this.snapshot,
    required this.error,
    required this.refreshingRemotePlaylists,
    required this.onCreatePlaylist,
    required this.onImportPlaylist,
    required this.onImportByLink,
    required this.onRefreshRemotePlaylists,
    this.onSelectSource,
    required this.onOpenPlaylist,
    required this.onRenamePlaylist,
    required this.onDeletePlaylist,
    required this.onOpenAccount,
    this.onOpenAccountForSource,
  });

  final LibrarySnapshot? snapshot;
  final String? error;
  final bool refreshingRemotePlaylists;
  final VoidCallback onCreatePlaylist;
  final VoidCallback onImportPlaylist;
  final VoidCallback onImportByLink;
  final Future<void> Function() onRefreshRemotePlaylists;
  final ValueChanged<MusicSource>? onSelectSource;
  final ValueChanged<Playlist> onOpenPlaylist;
  final ValueChanged<Playlist> onRenamePlaylist;
  final ValueChanged<Playlist> onDeletePlaylist;
  final VoidCallback onOpenAccount;
  final ValueChanged<MusicSource>? onOpenAccountForSource;

  @override
  Widget build(BuildContext context) {
    final library = snapshot;
    final localPlaylists = library?.localPlaylists ?? const <Playlist>[];
    final customPlaylists = library?.customPlaylists ?? const <Playlist>[];
    final selectedSource = library?.selectedSource ?? MusicSource.qq;
    final account = library?.accountFor(selectedSource);
    final remotePlaylists =
        library?.remotePlaylistsFor(selectedSource, account?.accountId ?? '') ??
        const <Playlist>[];
    final connectedCount =
        library?.accountsBySource.values
            .where((a) => a != null && a.canSwitch)
            .length ??
        0;
    return Column(
      key: const ValueKey<String>('mobile-library-page'),
      children: <Widget>[
        _MobileHeader(
          title: '我的曲库',
          subtitle: library == null
              ? '正在读取本地数据'
              : '自建 ${customPlaylists.length} 个歌单 · 已连接 $connectedCount 个平台账号',
          trailing: FilledButton.tonalIcon(
            key: const ValueKey<String>('mobile-create-playlist'),
            onPressed: library == null ? null : onCreatePlaylist,
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.accentSoft,
              foregroundColor: AppColors.accentStrong,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              minimumSize: const Size(0, 34),
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: const Icon(Icons.add_rounded, size: 17),
            label: const Text(
              '新建歌单',
              style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700),
            ),
          ),
        ),
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 20),
            children: <Widget>[
              if (error != null)
                Padding(
                  padding: const EdgeInsets.fromLTRB(4, 0, 4, 10),
                  child: Text(
                    error!,
                    style: TextStyle(color: AppColors.warning, fontSize: 12),
                  ),
                ),
              // 极光会员 / 曲库资产顶栏卡片
              Container(
                padding: const EdgeInsets.all(15),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(20),
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[
                      AppColors.accent.withValues(alpha: AppColors.isDark ? 0.18 : 0.14),
                      AppColors.accentSecondary.withValues(
                        alpha: AppColors.isDark ? 0.20 : 0.12,
                      ),
                    ],
                  ),
                  border: Border.all(color: AppColors.accentBorder),
                ),
                child: Row(
                  children: <Widget>[
                    ClipRRect(
                      borderRadius: BorderRadius.circular(12),
                      child: Image.asset(
                        'assets/icon/xiaoqi-music-icon.png',
                        width: 44,
                        height: 44,
                        fit: BoxFit.cover,
                        errorBuilder: (_, _, _) => Container(
                          width: 44,
                          height: 44,
                          decoration: BoxDecoration(
                            gradient: AppColors.brandGradient,
                          ),
                          child: Icon(
                            Icons.library_music_rounded,
                            color: AppColors.accentOn,
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            account?.displayName ?? '${MusicApi.appDisplayName} · 本地曲库',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: AppColors.textPrimary,
                              fontSize: 15,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            '本地 ${localPlaylists.length} 个 · 远程 ${remotePlaylists.length} 个 · 六平台无缝混合',
                            style: TextStyle(
                              color: AppColors.textSecondary,
                              fontSize: 11,
                            ),
                          ),
                        ],
                      ),
                    ),
                    FilledButton.tonal(
                      onPressed: onOpenAccount,
                      style: FilledButton.styleFrom(
                        backgroundColor: AppColors.surface.withValues(alpha: 0.7),
                        foregroundColor: AppColors.accentStrong,
                        padding: const EdgeInsets.symmetric(horizontal: 12),
                      ),
                      child: const Text('账号', style: TextStyle(fontSize: 12)),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 12),
              // 快捷操作入口（链接导入 / 远程同步 / 新建）
              Row(
                children: <Widget>[
                  Expanded(
                    child: _QuickActionTile(
                      key: const ValueKey<String>('mobile-import-link'),
                      icon: Icons.link_rounded,
                      title: '链接/酷狗码导入',
                      subtitle: '六平台一键解析',
                      accent: AppColors.accent,
                      onTap: library == null ? null : onImportByLink,
                    ),
                  ),
                  const SizedBox(width: 9),
                  Expanded(
                    child: _QuickActionTile(
                      key: const ValueKey<String>('mobile-import-playlist'),
                      icon: Icons.cloud_download_rounded,
                      title: '同步远程歌单',
                      subtitle: '导入到本地合集',
                      accent: AppColors.accentSecondary,
                      onTap: library == null ? null : onImportPlaylist,
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              _MobileGroupCard(
                title: '本地歌单',
                subtitle: '自建 ${customPlaylists.length} 个',
                action: TextButton.icon(
                  key: const ValueKey<String>('mobile-local-create-playlist'),
                  onPressed: library == null ? null : onCreatePlaylist,
                  style: TextButton.styleFrom(
                    foregroundColor: AppColors.accentStrong,
                    padding: const EdgeInsets.symmetric(horizontal: 10),
                    minimumSize: const Size(0, 34),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  icon: const Icon(Icons.add_rounded, size: 17),
                  label: const Text(
                    '新建',
                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700),
                  ),
                ),
                children: <Widget>[
                  for (final playlist in localPlaylists)
                    _MobilePlaylistTile(
                      playlist: playlist,
                      onOpen: () => onOpenPlaylist(playlist),
                      onRename: playlist.allowsLocalManagement
                          ? () => onRenamePlaylist(playlist)
                          : null,
                      onDelete: playlist.allowsLocalManagement
                          ? () => onDeletePlaylist(playlist)
                          : null,
                    ),
                  if (customPlaylists.isEmpty)
                    _MobileCreatePlaylistPrompt(
                      key: const ValueKey<String>(
                        'mobile-empty-create-playlist',
                      ),
                      onPressed: library == null ? null : onCreatePlaylist,
                    ),
                ],
              ),
              const SizedBox(height: 10),
              _MobileGroupCard(
                title: '远程歌单',
                subtitle: account?.canSwitch == true
                    ? '已连接 ${selectedSource.shortLabel}'
                    : '未连接 ${selectedSource.shortLabel}',
                action: IconButton(
                  key: const ValueKey<String>('mobile-refresh-remote'),
                  tooltip: '刷新远程歌单',
                  onPressed:
                      account?.canSwitch != true || refreshingRemotePlaylists
                      ? null
                      : () => unawaited(onRefreshRemotePlaylists()),
                  icon: refreshingRemotePlaylists
                      ? const SizedBox.square(
                          dimension: 18,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.refresh_rounded, size: 20),
                ),
                children: <Widget>[
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.fromLTRB(12, 8, 12, 8),
                    decoration: BoxDecoration(
                      border: Border(top: BorderSide(color: AppColors.border)),
                    ),
                    child: Wrap(
                      key: const ValueKey<String>(
                        'mobile-library-remote-platforms',
                      ),
                      spacing: 6,
                      runSpacing: 6,
                      children: <Widget>[
                        for (final src in MusicSource.values)
                          _MobilePlatformChip(
                            key: ValueKey<String>(
                              'mobile-library-platform-${src.storageValue}',
                            ),
                            label: src.shortLabel,
                            selected: src == selectedSource,
                            connected:
                                library?.accountFor(src)?.canSwitch == true,
                            onTap: onSelectSource != null
                                ? () => onSelectSource!(src)
                                : () =>
                                      (onOpenAccountForSource ??
                                              (_) => onOpenAccount())
                                          .call(src),
                          ),
                      ],
                    ),
                  ),
                  if (account?.canSwitch != true)
                    _MobileRemoteLogin(
                      sourceLabel: selectedSource.label,
                      onPressed: () => onOpenAccountForSource != null
                          ? onOpenAccountForSource!(selectedSource)
                          : onOpenAccount(),
                      loading: false,
                    )
                  else if (remotePlaylists.isEmpty)
                    const _MobileGroupEmpty(
                      icon: Icons.cloud_queue_rounded,
                      text: '点击右上角刷新读取远程歌单',
                    )
                  else
                    for (final playlist in remotePlaylists)
                      _MobilePlaylistTile(
                        playlist: playlist,
                        remote: true,
                        onOpen: () => onOpenPlaylist(playlist),
                      ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _QuickActionTile extends StatelessWidget {
  const _QuickActionTile({
    super.key,
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.accent,
    required this.onTap,
  });

  final IconData icon;
  final String title;
  final String subtitle;
  final Color accent;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: AppColors.border),
        ),
        child: Row(
          children: <Widget>[
            Container(
              width: 34,
              height: 34,
              decoration: BoxDecoration(
                color: accent.withValues(alpha: 0.16),
                borderRadius: BorderRadius.circular(10),
              ),
              alignment: Alignment.center,
              child: Icon(icon, size: 18, color: accent),
            ),
            const SizedBox(width: 9),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    subtitle,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 10),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// 单个歌单的移动端详情页。
class MobilePlaylistPage extends StatelessWidget {
  const MobilePlaylistPage({
    super.key,
    required this.playlist,
    required this.songs,
    required this.selectedSong,
    required this.playing,
    required this.loading,
    required this.error,
    required this.downloadingSongKeys,
    required this.downloadProgress,
    required this.onBack,
    required this.onSelect,
    required this.onTogglePlayback,
    required this.onDownload,
    required this.onPlayMv,
    required this.onAddToPlaylist,
    required this.onRemoveSong,
    required this.onRename,
    required this.onDelete,
  });

  final Playlist playlist;
  final List<Song> songs;
  final Song? selectedSong;
  final bool playing;
  final bool loading;
  final String? error;
  final Set<String> downloadingSongKeys;
  final Map<String, double?> downloadProgress;
  final VoidCallback onBack;
  final ValueChanged<Song> onSelect;
  final VoidCallback onTogglePlayback;
  final ValueChanged<Song> onDownload;
  final ValueChanged<Song> onPlayMv;
  final ValueChanged<Song> onAddToPlaylist;
  final ValueChanged<Song> onRemoveSong;
  final VoidCallback onRename;
  final VoidCallback onDelete;

  @override
  Widget build(BuildContext context) {
    return Column(
      key: const ValueKey<String>('mobile-playlist-page'),
      children: <Widget>[
        SizedBox(
          height: 58,
          child: Row(
            children: <Widget>[
              IconButton(
                key: const ValueKey<String>('mobile-playlist-back'),
                tooltip: '返回音乐库',
                onPressed: onBack,
                icon: const Icon(Icons.arrow_back_rounded),
              ),
              Expanded(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      playlist.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 17,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    Text(
                      '${playlist.songs.length} 首歌曲',
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10,
                      ),
                    ),
                  ],
                ),
              ),
              if (songs.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(right: 6),
                  child: FilledButton.tonalIcon(
                    onPressed: () => onSelect(songs.first),
                    style: FilledButton.styleFrom(
                      backgroundColor: AppColors.accentSoft,
                      foregroundColor: AppColors.accentStrong,
                      padding: const EdgeInsets.symmetric(horizontal: 10),
                      minimumSize: const Size(0, 34),
                    ),
                    icon: const Icon(Icons.play_arrow_rounded, size: 16),
                    label: const Text('播放全部', style: TextStyle(fontSize: 11.5)),
                  ),
                ),
              if (playlist.allowsLocalManagement)
                PopupMenuButton<String>(
                  key: const ValueKey<String>('mobile-playlist-actions'),
                  tooltip: '歌单操作',
                  onSelected: (value) {
                    if (value == 'rename') onRename();
                    if (value == 'delete') onDelete();
                  },
                  itemBuilder: (_) => const <PopupMenuEntry<String>>[
                    PopupMenuItem<String>(value: 'rename', child: Text('重命名')),
                    PopupMenuItem<String>(value: 'delete', child: Text('删除')),
                  ],
                ),
            ],
          ),
        ),
        Expanded(child: _buildSongs()),
      ],
    );
  }

  Widget _buildSongs() {
    if (loading && songs.isEmpty) {
      return Center(
        child: CircularProgressIndicator(strokeWidth: 2, color: AppColors.accent),
      );
    }
    if (error != null) {
      return _MobileEmptyState(
        icon: Icons.cloud_off_rounded,
        title: '歌单读取失败',
        description: error!,
      );
    }
    if (songs.isEmpty) {
      return _MobileEmptyState(
        icon: playlist.isRemote
            ? Icons.cloud_queue_rounded
            : Icons.queue_music_rounded,
        title: playlist.isRecentlyPlayed ? '还没有播放记录' : '歌单还是空的',
        description: playlist.isRemote ? '刷新远程歌单后再试' : '从发现页或搜索结果即可加入歌单',
      );
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(8, 0, 8, 16),
      itemCount: songs.length,
      separatorBuilder: (_, _) =>
          Divider(height: 1, indent: 66, color: AppColors.border),
      itemBuilder: (context, index) {
        final song = songs[index];
        return MobileSongRow(
          song: song,
          selected: selectedSong?.mediaKey == song.mediaKey,
          playing: playing,
          downloading: downloadingSongKeys.contains(song.mediaKey),
          downloadProgress: downloadProgress[song.mediaKey],
          onTap: () => onSelect(song),
          onTogglePlayback: onTogglePlayback,
          onDownload: () => onDownload(song),
          onPlayMv: song.hasMv ? () => onPlayMv(song) : null,
          onAddToPlaylist: () => onAddToPlaylist(song),
          onRemove: playlist.isLocal ? () => onRemoveSong(song) : null,
        );
      },
    );
  }
}

/// 「我的」个人中心与设置页（第 4 个 Tab）：个人注册/登录/改密/资料、五平台歌单导入、后台防误杀保活与桌面歌词、6 套多主题、检查更新。
class MobileAccountPage extends StatelessWidget {
  const MobileAccountPage({
    super.key,
    required this.account,
    this.accountsBySource = const <MusicSource, ClientAccountSession?>{},
    required this.source,
    required this.avatarUrl,
    required this.openingAccountLogin,
    required this.localPlaylistCount,
    required this.remotePlaylistCount,
    required this.currentServerUrl,
    this.originPool,
    this.routingMode = OriginRoutingMode.failover,
    this.nodeStatuses = const <ServerNodeStatus>[],
    this.probingNodes = false,
    this.onProbeNodes,
    this.onSwitchServerNode,
    this.onSelectRoutingMode,
    this.syncingRouting = false,
    this.onSyncCloudRouting,
    this.onResetToCloud,
    this.member,
    this.serverOnline = true,
    this.serverLatencyMs,
    this.notificationsGranted = true,
    this.batteryOptimizationIgnored = true,
    this.overlayPermissionGranted = false,
    this.desktopLyricsVisible = false,
    this.lockScreenLyricsEnabled = true,
    this.iosLiveActivityEnabled = false,
    this.desktopLyricsFontSize = 21.0,
    this.precacheBytes = 0,
    this.onMemberLogin,
    this.onMemberRegister,
    this.onEditMemberProfile,
    this.onChangeMemberPassword,
    this.onMemberLogout,
    this.onImportByLink,
    this.onPingServer,
    this.onRequestBatteryOptimization,
    this.onOpenOverlaySettings,
    this.onOpenAppDetailsSettings,
    this.onToggleDesktopLyrics,
    this.onToggleLockScreenLyrics,
    this.onToggleIosLiveActivity,
    this.onDesktopLyricsFontSizeChanged,
    this.onClearPrecache,
    required this.onOpenAccount,
    this.onOpenAccountForSource,
    required this.onEditServerUrl,
    required this.onThemeSelected,
    required this.onAppearanceSelected,
    required this.onOpenNotificationSettings,
    required this.onCheckUpdate,
    required this.currentVersion,
    this.onOpenLocalAdmin,
    this.onOpenNekoWorkshop,
    this.localCoreRunning = false,
    this.localCorePort = 0,
  });

  final MemberProfile? member;
  final ClientAccountSession? account;
  final Map<MusicSource, ClientAccountSession?> accountsBySource;
  final MusicSource source;
  final String avatarUrl;
  final bool openingAccountLogin;
  final int localPlaylistCount;
  final int remotePlaylistCount;
  final String currentServerUrl;
  final OriginPool? originPool;
  final OriginRoutingMode routingMode;
  final List<ServerNodeStatus> nodeStatuses;
  final bool probingNodes;
  final VoidCallback? onProbeNodes;
  final ValueChanged<String>? onSwitchServerNode;
  final ValueChanged<OriginRoutingMode>? onSelectRoutingMode;
  final bool syncingRouting;
  final VoidCallback? onSyncCloudRouting;
  final VoidCallback? onResetToCloud;
  final bool serverOnline;
  final int? serverLatencyMs;
  final bool notificationsGranted;
  final bool batteryOptimizationIgnored;
  final bool overlayPermissionGranted;
  final bool desktopLyricsVisible;
  final bool lockScreenLyricsEnabled;
  final bool iosLiveActivityEnabled;
  final double desktopLyricsFontSize;
  final int precacheBytes;
  final VoidCallback? onMemberLogin;
  final VoidCallback? onMemberRegister;
  final VoidCallback? onEditMemberProfile;
  final VoidCallback? onChangeMemberPassword;
  final VoidCallback? onMemberLogout;
  final VoidCallback? onImportByLink;
  final VoidCallback? onPingServer;
  final VoidCallback? onRequestBatteryOptimization;
  final VoidCallback? onOpenOverlaySettings;
  final VoidCallback? onOpenAppDetailsSettings;
  final VoidCallback? onToggleDesktopLyrics;
  final ValueChanged<bool>? onToggleLockScreenLyrics;
  final ValueChanged<bool>? onToggleIosLiveActivity;
  final ValueChanged<double>? onDesktopLyricsFontSizeChanged;
  final VoidCallback? onClearPrecache;
  final VoidCallback onOpenAccount;
  final ValueChanged<MusicSource>? onOpenAccountForSource;
  final VoidCallback onEditServerUrl;
  final ValueChanged<SuxinAccentTheme> onThemeSelected;
  final ValueChanged<SuxinAppearance> onAppearanceSelected;
  final VoidCallback onOpenNotificationSettings;
  final VoidCallback onCheckUpdate;
  final String currentVersion;
  final void Function({int initialTabIndex})? onOpenLocalAdmin;
  final VoidCallback? onOpenNekoWorkshop;
  final bool localCoreRunning;
  final int localCorePort;

  @override
  Widget build(BuildContext context) {
    final themeCtrl = SuxinThemeController.instance;
    final isAndroid = AppPlatform.current == AppPlatformKind.android;
    final isIOS = AppPlatform.current == AppPlatformKind.iOS;
    return Column(
      key: const ValueKey<String>('mobile-account-page'),
      children: <Widget>[
        _MobileHeader(
          title: '我的',
          subtitle: '${MusicApi.appDisplayName} · 个人中心、歌单导入与设置',
        ),
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 24),
            children: <Widget>[
              // 0. Local Embedded Engine & Native Admin Console Hero Card
              if (onOpenLocalAdmin != null) ...<Widget>[
                Container(
                  key: const ValueKey<String>('mobile-local-admin-card'),
                  padding: const EdgeInsets.all(15),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(AppRadii.tile),
                    gradient: LinearGradient(
                      begin: Alignment.topLeft,
                      end: Alignment.bottomRight,
                      colors: <Color>[
                        AppColors.accent.withValues(
                          alpha: AppColors.isDark ? 0.22 : 0.14,
                        ),
                        AppColors.accentSecondary.withValues(
                          alpha: AppColors.isDark ? 0.18 : 0.10,
                        ),
                      ],
                    ),
                    border: Border.all(color: AppColors.accentBorder),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Row(
                        children: <Widget>[
                          Container(
                            width: 44,
                            height: 44,
                            decoration: BoxDecoration(
                              shape: BoxShape.circle,
                              gradient: AppColors.brandGradient,
                            ),
                            alignment: Alignment.center,
                            child: Icon(
                              Icons.admin_panel_settings_rounded,
                              color: AppColors.accentOn,
                              size: 22,
                            ),
                          ),
                          const SizedBox(width: 12),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                Text(
                                  '本地后台配置中心',
                                  style: TextStyle(
                                    color: AppColors.textPrimary,
                                    fontSize: 15.5,
                                    fontWeight: FontWeight.w800,
                                  ),
                                ),
                                const SizedBox(height: 3),
                                Text(
                                  localCoreRunning
                                      ? '内置引擎运行中 · 127.0.0.1:$localCorePort（零外部服务器）'
                                      : '无需部署服务器 · 直接管理号池、音源、LX 沙箱与代理',
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    color: AppColors.textSecondary,
                                    fontSize: 11.5,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 12),
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: <Widget>[
                          FilledButton.icon(
                            key: const ValueKey<String>('mobile-open-local-admin'),
                            onPressed: () => onOpenLocalAdmin!(initialTabIndex: 0),
                            icon: const Icon(Icons.dashboard_customize_rounded, size: 16),
                            label: const Text('进入后台配置'),
                          ),
                          FilledButton.tonalIcon(
                            onPressed: () => onOpenLocalAdmin!(initialTabIndex: 1),
                            icon: const Icon(Icons.people_alt_rounded, size: 15),
                            label: const Text('六平台号池'),
                          ),
                          OutlinedButton.icon(
                            onPressed: () => onOpenLocalAdmin!(initialTabIndex: 4),
                            icon: const Icon(Icons.code_rounded, size: 15),
                            label: const Text('LX 沙箱'),
                          ),
                          OutlinedButton.icon(
                            onPressed: () => onOpenLocalAdmin!(initialTabIndex: 7),
                            icon: const Icon(Icons.sync_lock_rounded, size: 15),
                            label: const Text('备份/导入'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 12),
              ],

              // 1. Personal Center Card (Member Login / Register / Edit Profile / Change Password / Logout)
              if (onOpenLocalAdmin == null) Container(
                key: const ValueKey<String>('mobile-member-card'),
                padding: const EdgeInsets.all(15),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(AppRadii.tile),
                  gradient: LinearGradient(
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                    colors: <Color>[
                      AppColors.accent.withValues(
                        alpha: AppColors.isDark ? 0.18 : 0.14,
                      ),
                      AppColors.accentSecondary.withValues(
                        alpha: AppColors.isDark ? 0.18 : 0.10,
                      ),
                    ],
                  ),
                  border: Border.all(color: AppColors.accentBorder),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Container(
                          width: 48,
                          height: 48,
                          decoration: BoxDecoration(
                            shape: BoxShape.circle,
                            gradient: AppColors.brandGradient,
                          ),
                          alignment: Alignment.center,
                          child: Text(
                            member != null ? member!.avatarFallbackText : '柒',
                            style: TextStyle(
                              color: AppColors.accentOn,
                              fontSize: 18,
                              fontWeight: FontWeight.w900,
                            ),
                          ),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Text(
                                member != null
                                    ? member!.displayName
                                    : '未登录个人账号',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: AppColors.textPrimary,
                                  fontSize: 16,
                                  fontWeight: FontWeight.w800,
                                ),
                              ),
                              const SizedBox(height: 3),
                              Text(
                                member != null
                                    ? '@${member!.username}${member!.email.isNotEmpty ? ' · ${member!.email}' : ''}'
                                    : '登录或注册个人账号，管理资料与修改密码',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: AppColors.textSecondary,
                                  fontSize: 11.5,
                                ),
                              ),
                            ],
                          ),
                        ),
                        if (member != null)
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 8,
                              vertical: 3,
                            ),
                            decoration: BoxDecoration(
                              color: AppColors.accentSoft,
                              borderRadius: BorderRadius.circular(999),
                              border: Border.all(color: AppColors.accentBorder),
                            ),
                            child: Text(
                              '已登录',
                              style: TextStyle(
                                color: AppColors.accentStrong,
                                fontSize: 10.5,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                          ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    if (member == null)
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: <Widget>[
                          FilledButton.icon(
                            key: const ValueKey<String>('mobile-member-login'),
                            onPressed: onMemberLogin,
                            icon: const Icon(Icons.login_rounded, size: 16),
                            label: const Text('登录账号'),
                          ),
                          OutlinedButton.icon(
                            key: const ValueKey<String>(
                              'mobile-member-register',
                            ),
                            onPressed: onMemberRegister,
                            icon: const Icon(Icons.person_add_rounded, size: 16),
                            label: const Text('注册账号'),
                          ),
                        ],
                      )
                    else
                      Wrap(
                        spacing: 8,
                        runSpacing: 8,
                        children: <Widget>[
                          FilledButton.tonalIcon(
                            key: const ValueKey<String>(
                              'mobile-member-edit-profile',
                            ),
                            onPressed: onEditMemberProfile,
                            icon: const Icon(Icons.edit_rounded, size: 15),
                            label: const Text('修改资料'),
                          ),
                          FilledButton.tonalIcon(
                            key: const ValueKey<String>(
                              'mobile-member-change-password',
                            ),
                            onPressed: onChangeMemberPassword,
                            icon: const Icon(Icons.vpn_key_rounded, size: 15),
                            label: const Text('修改密码'),
                          ),
                          OutlinedButton.icon(
                            key: const ValueKey<String>('mobile-member-logout'),
                            onPressed: onMemberLogout,
                            icon: const Icon(Icons.logout_rounded, size: 15),
                            label: const Text('退出登录'),
                          ),
                        ],
                      ),
                  ],
                ),
              ),
              const SizedBox(height: 12),

              // 2. Five-Platform Playlist Import Card (QQ / Netease / Kuwo / Kugou / Migu ONLY)
              Builder(
                builder: (context) {
                  final connectedCount = accountsBySource.isNotEmpty
                      ? MusicSource.values
                            .where(
                              (src) => accountsBySource[src]?.canSwitch == true,
                            )
                            .length
                      : (account?.canSwitch == true ? 1 : 0);
                  return Container(
                    key: const ValueKey<String>('mobile-playlist-import-card'),
                    padding: const EdgeInsets.all(15),
                    decoration: appPanelDecoration(
                      radius: AppRadii.tile,
                      elevated: true,
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            _MobileAccountButton(
                              account: account,
                              avatarUrl: avatarUrl,
                              loading: openingAccountLogin,
                              onPressed: onOpenAccount,
                              large: true,
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: <Widget>[
                                  Text(
                                    '六平台歌单导入',
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: AppColors.textPrimary,
                                      fontSize: 15,
                                      fontWeight: FontWeight.w800,
                                    ),
                                  ),
                                  const SizedBox(height: 3),
                                  Text(
                                    connectedCount > 0
                                        ? '已连接 $connectedCount/${MusicSource.values.length} 个平台 · 点击下方任意平台登录或同步歌单'
                                        : '点击下方任意平台登录同步，或使用链接/酷狗码导入',
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(
                                      color: AppColors.textMuted,
                                      fontSize: 11,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 10),
                        Wrap(
                          spacing: 6,
                          runSpacing: 6,
                          children: <Widget>[
                            for (final src in MusicSource.values)
                              _MobilePlatformChip(
                                key: ValueKey<String>(
                                  'mobile-import-platform-${src.storageValue}',
                                ),
                                label: src.shortLabel,
                                selected: false,
                                connected:
                                    (accountsBySource[src] ??
                                            (src == source ? account : null))
                                        ?.canSwitch ==
                                    true,
                                onTap: openingAccountLogin
                                    ? null
                                    : () => onOpenAccountForSource != null
                                          ? onOpenAccountForSource!(src)
                                          : onOpenAccount(),
                              ),
                          ],
                        ),
                        const SizedBox(height: 11),
                        Wrap(
                          spacing: 8,
                          runSpacing: 8,
                          children: <Widget>[
                            FilledButton.tonalIcon(
                              key: const ValueKey<String>(
                                'mobile-five-platform-sync',
                              ),
                              onPressed: openingAccountLogin
                                  ? null
                                  : onOpenAccount,
                              style: FilledButton.styleFrom(
                                backgroundColor: AppColors.accentSoft,
                                foregroundColor: AppColors.accentStrong,
                              ),
                              icon: const Icon(Icons.sync_rounded, size: 16),
                              label: Text(
                                connectedCount == 0 ? '六平台账号同步' : '管理六平台账号',
                              ),
                            ),
                            if (onImportByLink != null)
                              OutlinedButton.icon(
                                onPressed: onImportByLink,
                                icon: const Icon(Icons.link_rounded, size: 16),
                                label: const Text('链接 / 酷狗码导入'),
                              ),
                          ],
                        ),
                      ],
                    ),
                  );
                },
              ),
              const SizedBox(height: 12),

              // 2. Background Keep-Alive Anti-Kill & Desktop Floating Lyrics Health Panel
              Container(
                key: const ValueKey<String>('mobile-keepalive-card'),
                padding: const EdgeInsets.all(15),
                decoration: BoxDecoration(
                  color: AppColors.surface,
                  borderRadius: BorderRadius.circular(AppRadii.tile),
                  border: Border.all(color: AppColors.accentBorder),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Icon(
                          Icons.shield_rounded,
                          size: 18,
                          color: AppColors.accent,
                        ),
                        const SizedBox(width: 7),
                        Expanded(
                          child: Text(
                            '后台防误杀保活 & 桌面歌词',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: AppColors.textPrimary,
                              fontSize: 14,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                        ),
                        const SizedBox(width: 6),
                        Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 7,
                            vertical: 2,
                          ),
                          decoration: BoxDecoration(
                            color: AppColors.accentSoft,
                            borderRadius: BorderRadius.circular(999),
                          ),
                          child: Text(
                            isIOS ? 'iOS PiP' : '原生护航',
                            style: TextStyle(
                              color: AppColors.accentStrong,
                              fontSize: 10,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    if (isAndroid) ...<Widget>[
                      _HealthStatusRow(
                        title: '前台媒体播放通知',
                        ok: notificationsGranted,
                        okLabel: '已开启',
                        actionLabel: '去开启',
                        onAction: onOpenNotificationSettings,
                      ),
                      const SizedBox(height: 6),
                      _HealthStatusRow(
                        key: const ValueKey<String>('keepalive-battery-row'),
                        title: '忽略电池优化（息屏防误杀）',
                        ok: batteryOptimizationIgnored,
                        okLabel: '已加白',
                        actionLabel: '一键加白',
                        onAction: onRequestBatteryOptimization ??
                            onOpenAppDetailsSettings ??
                            onOpenNotificationSettings,
                      ),
                      const SizedBox(height: 6),
                      _HealthStatusRow(
                        title: '悬浮窗桌面歌词权限',
                        ok: overlayPermissionGranted,
                        okLabel: '已授权',
                        actionLabel: '去授权',
                        onAction:
                            onOpenOverlaySettings ?? onOpenAppDetailsSettings ?? onOpenNotificationSettings,
                      ),
                      const SizedBox(height: 8),
                      Container(
                        padding: const EdgeInsets.all(10),
                        decoration: BoxDecoration(
                          color: AppColors.surfaceRaised,
                          borderRadius: BorderRadius.circular(12),
                        ),
                        child: Row(
                          children: <Widget>[
                            Expanded(
                              child: Text(
                                '国产 ROM 建议：在应用详情中允许“后台高耗电/自启动”，并在多任务界面下拉加锁。',
                                style: TextStyle(
                                  color: AppColors.textMuted,
                                  fontSize: 10.5,
                                  height: 1.4,
                                ),
                              ),
                            ),
                            if (onOpenAppDetailsSettings != null)
                              TextButton(
                                onPressed: onOpenAppDetailsSettings,
                                child: const Text(
                                  '应用详情',
                                  style: TextStyle(fontSize: 11.5),
                                ),
                              ),
                          ],
                        ),
                      ),
                    ] else if (isIOS) ...<Widget>[
                      _HealthStatusRow(
                        title: 'iOS 后台音频会话（AVAudioSession）',
                        ok: true,
                        okLabel: '常驻运行',
                        actionLabel: '正常',
                        onAction: () {},
                      ),
                      const SizedBox(height: 6),
                      Text(
                        '已启用后台 AudioService 媒体控制中心、灵动岛进度与原生画中画（PiP）悬浮桌面歌词。',
                        style: TextStyle(
                          color: AppColors.textMuted,
                          fontSize: 11,
                          height: 1.4,
                        ),
                      ),
                    ],
                    const SizedBox(height: 10),
                    Divider(height: 1, color: AppColors.border),
                    const SizedBox(height: 8),
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Text(
                                isIOS ? '画中画（PiP）桌面悬浮歌词' : '桌面悬浮歌词窗口',
                                style: TextStyle(
                                  color: AppColors.textPrimary,
                                  fontSize: 13,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                              Text(
                                '切到桌面或其他应用时实时悬浮双语歌词',
                                style: TextStyle(
                                  color: AppColors.textMuted,
                                  fontSize: 10.5,
                                ),
                              ),
                            ],
                          ),
                        ),
                        Switch.adaptive(
                          key: const ValueKey<String>('settings-desktop-lyrics-switch'),
                          value: desktopLyricsVisible,
                          activeTrackColor: AppColors.accent,
                          onChanged: onToggleDesktopLyrics == null
                              ? null
                              : (_) => onToggleDesktopLyrics!(),
                        ),
                      ],
                    ),
                    Row(
                      children: <Widget>[
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Text(
                                '锁屏 / 灵动岛 / 车载蓝牙实时歌词',
                                style: TextStyle(
                                  color: AppColors.textPrimary,
                                  fontSize: 13,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                              Text(
                                '将当前歌词实时同步至系统锁屏与蓝牙耳机/车机',
                                style: TextStyle(
                                  color: AppColors.textMuted,
                                  fontSize: 10.5,
                                ),
                              ),
                            ],
                          ),
                        ),
                        Switch.adaptive(
                          key: const ValueKey<String>('settings-lockscreen-lyrics-switch'),
                          value: lockScreenLyricsEnabled,
                          activeTrackColor: AppColors.accent,
                          onChanged: onToggleLockScreenLyrics,
                        ),
                      ],
                    ),
                    if (isIOS) ...<Widget>[
                      Row(
                        children: <Widget>[
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                Text(
                                  '灵动岛双语实时歌词卡片',
                                  style: TextStyle(
                                    color: AppColors.textPrimary,
                                    fontSize: 13,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                                Text(
                                  '默认关闭以保持单张锁屏播控卡与原生呼吸波纹，开启后启用 ActivityKit 灵动岛双语歌词',
                                  style: TextStyle(
                                    color: AppColors.textMuted,
                                    fontSize: 10.5,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          Switch.adaptive(
                            key: const ValueKey<String>(
                              'settings-ios-live-activity-switch',
                            ),
                            value: iosLiveActivityEnabled,
                            activeTrackColor: AppColors.accent,
                            onChanged: onToggleIosLiveActivity,
                          ),
                        ],
                      ),
                    ],
                    if (onClearPrecache != null) ...<Widget>[
                      const SizedBox(height: 6),
                      Row(
                        children: <Widget>[
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                Text(
                                  '边听边预缓存（离线顺切）',
                                  style: TextStyle(
                                    color: AppColors.textPrimary,
                                    fontSize: 13,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                                Text(
                                  precacheBytes > 0
                                      ? '已预缓存 ${(precacheBytes / (1024 * 1024)).toStringAsFixed(1)} MB（上限 120 MB，单首 ≤20 MB）'
                                      : '自动按队列预缓存后 3 首音频与歌词（上限 120 MB）',
                                  style: TextStyle(
                                    color: AppColors.textMuted,
                                    fontSize: 10.5,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          TextButton(
                            key: const ValueKey<String>(
                              'settings-clear-precache-button',
                            ),
                            onPressed: onClearPrecache,
                            child: const Text(
                              '清理缓存',
                              style: TextStyle(fontSize: 12),
                            ),
                          ),
                        ],
                      ),
                    ],
                    if (onDesktopLyricsFontSizeChanged != null) ...<Widget>[
                      const SizedBox(height: 6),
                      Wrap(
                        spacing: 6,
                        runSpacing: 6,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: <Widget>[
                          Text(
                            '悬浮歌词字号',
                            style: TextStyle(
                              color: AppColors.textSecondary,
                              fontSize: 12,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          for (final sz in const <double>[18, 21, 25])
                            ChoiceChip(
                              label: Text('${sz.round()}'),
                              selected: (desktopLyricsFontSize - sz).abs() < 1.5,
                              visualDensity: VisualDensity.compact,
                              selectedColor: AppColors.accentSoft,
                              onSelected: (_) => onDesktopLyricsFontSizeChanged!(sz),
                            ),
                        ],
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 12),

              // 4. 24-Theme (NekoGravity 8 + Codex-Manager 8 + Classic 8) & 3-Appearance Picker
              Container(
                padding: const EdgeInsets.all(15),
                decoration: appPanelDecoration(radius: AppRadii.tile),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Icon(
                          Icons.palette_rounded,
                          size: 18,
                          color: AppColors.accentStrong,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          '24 套主题与外观模式',
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 14,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                        const Spacer(),
                        if (onOpenNekoWorkshop != null)
                          TextButton.icon(
                            key: const ValueKey<String>(
                              'mobile-open-neko-workshop',
                            ),
                            onPressed: onOpenNekoWorkshop,
                            style: TextButton.styleFrom(
                              minimumSize: const Size(0, 30),
                              padding: const EdgeInsets.symmetric(
                                horizontal: 8,
                                vertical: 2,
                              ),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            ),
                            icon: const Icon(
                              Icons.auto_awesome_outlined,
                              size: 14,
                            ),
                            label: const Text(
                              '猫娘工坊',
                              style: TextStyle(
                                fontSize: 11.5,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          )
                        else
                          Text(
                            themeCtrl.accent.label,
                            style: TextStyle(
                              color: AppColors.accentStrong,
                              fontSize: 12,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    _MobileThemeCollectionPicker(
                      activeTheme: themeCtrl.accent,
                      onThemeSelected: onThemeSelected,
                    ),
                    const SizedBox(height: 14),
                    Row(
                      children: <Widget>[
                        for (final mode in SuxinAppearance.values) ...<Widget>[
                          Expanded(
                            child: InkWell(
                              key: ValueKey<String>('appearance-${mode.id}'),
                              onTap: () => onAppearanceSelected(mode),
                              borderRadius: BorderRadius.circular(10),
                              child: AnimatedContainer(
                                duration: AppDurations.fast,
                                padding: const EdgeInsets.symmetric(vertical: 9),
                                alignment: Alignment.center,
                                decoration: BoxDecoration(
                                  gradient: themeCtrl.appearance == mode
                                      ? AppColors.brandGradient
                                      : null,
                                  color: themeCtrl.appearance == mode
                                      ? null
                                      : AppColors.surfaceRaised,
                                  borderRadius: BorderRadius.circular(10),
                                  border: Border.all(
                                    color: themeCtrl.appearance == mode
                                        ? Colors.transparent
                                        : AppColors.border,
                                  ),
                                ),
                                child: Text(
                                  mode.label,
                                  style: TextStyle(
                                    color: themeCtrl.appearance == mode
                                        ? AppColors.accentOn
                                        : AppColors.textSecondary,
                                    fontSize: 12,
                                    fontWeight: FontWeight.w800,
                                  ),
                                ),
                              ),
                            ),
                          ),
                          if (mode != SuxinAppearance.values.last)
                            const SizedBox(width: 8),
                        ],
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 12),

              if (onOpenLocalAdmin == null &&
                  originPool != null &&
                  onProbeNodes != null &&
                  onSwitchServerNode != null &&
                  onSelectRoutingMode != null) ...<Widget>[
                ServerRoutingCard(
                  pool: originPool!,
                  routingMode: routingMode,
                  nodeStatuses: nodeStatuses,
                  probingNodes: probingNodes,
                  onProbeNodes: onProbeNodes!,
                  onSwitchNode: onSwitchServerNode!,
                  onSelectRoutingMode: onSelectRoutingMode!,
                  syncingRouting: syncingRouting,
                  onSyncCloudRouting: onSyncCloudRouting,
                  onEditServerUrl: onEditServerUrl,
                  onResetToCloud: onResetToCloud,
                ),
                const SizedBox(height: 12),
              ],

              // 5. Server, Latency & Update Info Card
              Container(
                decoration: appPanelDecoration(radius: AppRadii.tile),
                child: Column(
                  children: <Widget>[
                    _MobileInfoRow(
                      key: const ValueKey<String>('mobile-server-url'),
                      icon: onOpenLocalAdmin != null
                          ? Icons.memory_rounded
                          : Icons.dns_rounded,
                      title: onOpenLocalAdmin != null
                          ? '内置音乐核心引擎'
                          : (MusicApi.isCustomServerBuild ||
                                    (originPool?.manualOverride ?? false)
                                ? '自定义 / 局域网服务器'
                                : '服务端节点（点击修改）'),
                      value: onOpenLocalAdmin != null
                          ? (localCoreRunning
                                ? '127.0.0.1:$localCorePort · 本地运行'
                                : '本地纯单机模式')
                          : '${Uri.tryParse(currentServerUrl)?.host ?? currentServerUrl}${serverLatencyMs != null ? ' · ${serverLatencyMs}ms' : ''}',
                      onTap: onOpenLocalAdmin != null
                          ? () => onOpenLocalAdmin!(initialTabIndex: 0)
                          : ((originPool?.allowClientOverride ?? true) ||
                                    MusicApi.isCustomServerBuild
                                ? onEditServerUrl
                                : onPingServer),
                    ),
                    Divider(height: 1, color: AppColors.border),
                    _MobileInfoRow(
                      icon: Icons.queue_music_rounded,
                      title: '本地混合歌单',
                      value: '$localPlaylistCount 个',
                    ),
                    Divider(height: 1, color: AppColors.border),
                    _MobileInfoRow(
                      icon: Icons.cloud_queue_rounded,
                      title: '${source.shortLabel}远程歌单',
                      value: '$remotePlaylistCount 个',
                    ),
                    if (isAndroid) ...<Widget>[
                      Divider(height: 1, color: AppColors.border),
                      _MobileInfoRow(
                        key: const ValueKey('mobile-notification-settings'),
                        icon: Icons.headphones_rounded,
                        title: '后台播放通知',
                        value: '系统设置',
                        onTap: onOpenNotificationSettings,
                      ),
                    ],
                    Divider(height: 1, color: AppColors.border),
                    _MobileInfoRow(
                      key: const ValueKey('mobile-check-update'),
                      icon: Icons.system_update_alt_rounded,
                      title: '检测更新',
                      value: currentVersion == '读取中…'
                          ? '检查新版本'
                          : currentVersion,
                      onTap: onCheckUpdate,
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _HealthStatusRow extends StatelessWidget {
  const _HealthStatusRow({
    super.key,
    required this.title,
    required this.ok,
    required this.okLabel,
    required this.actionLabel,
    required this.onAction,
  });

  final String title;
  final bool ok;
  final String okLabel;
  final String actionLabel;
  final VoidCallback onAction;

  @override
  Widget build(BuildContext context) {
    return Row(
      children: <Widget>[
        Icon(
          ok ? Icons.check_circle_rounded : Icons.warning_amber_rounded,
          size: 16,
          color: ok ? AppColors.accent : AppColors.warning,
        ),
        const SizedBox(width: 7),
        Expanded(
          child: Text(
            title,
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        if (ok)
          Text(
            okLabel,
            style: TextStyle(
              color: AppColors.accentStrong,
              fontSize: 11,
              fontWeight: FontWeight.w700,
            ),
          )
        else
          InkWell(
            onTap: onAction,
            borderRadius: BorderRadius.circular(999),
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 3),
              decoration: BoxDecoration(
                color: AppColors.warningSurface,
                borderRadius: BorderRadius.circular(999),
                border: Border.all(color: AppColors.warningBorder),
              ),
              child: Text(
                actionLabel,
                style: TextStyle(
                  color: AppColors.warning,
                  fontSize: 10.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
          ),
      ],
    );
  }
}

/// 1:1 复刻 xiaoqi_music.tsx 悬浮磨砂迷你播放条（顶部极光进度条 + 旋转微黑胶 + 实时歌词预览 + 切歌/队列）。
class MobileMiniPlayer extends StatefulWidget {
  const MobileMiniPlayer({
    super.key,
    required this.song,
    required this.position,
    required this.duration,
    required this.isPlaying,
    required this.loading,
    required this.error,
    this.activeLyricLine,
    this.qualityTag,
    this.onNext,
    this.onOpenQueue,
    required this.onOpen,
    required this.onTogglePlayback,
  });

  final Song song;
  final Duration position;
  final Duration duration;
  final bool isPlaying;
  final bool loading;
  final String? error;
  final String? activeLyricLine;
  final String? qualityTag;
  final VoidCallback? onNext;
  final VoidCallback? onOpenQueue;
  final VoidCallback onOpen;
  final VoidCallback onTogglePlayback;

  @override
  State<MobileMiniPlayer> createState() => _MobileMiniPlayerState();
}

class _MobileMiniPlayerState extends State<MobileMiniPlayer>
    with SingleTickerProviderStateMixin {
  late final AnimationController _spinCtrl = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 12),
  );

  @override
  void initState() {
    super.initState();
    if (widget.isPlaying) _spinCtrl.repeat();
  }

  @override
  void didUpdateWidget(covariant MobileMiniPlayer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.isPlaying != widget.isPlaying) {
      if (widget.isPlaying) {
        _spinCtrl.repeat();
      } else {
        _spinCtrl.stop(canceled: false);
      }
    }
  }

  @override
  void dispose() {
    _spinCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final total = widget.duration.inMilliseconds;
    final value = total <= 0
        ? 0.0
        : (widget.position.inMilliseconds / total).clamp(0.0, 1.0);
    final subtitleText = widget.error ??
        ((widget.activeLyricLine?.trim().isNotEmpty == true)
            ? widget.activeLyricLine!.trim()
            : widget.song.artistText);
    return Container(
      key: const ValueKey<String>('mobile-mini-player'),
      margin: const EdgeInsets.fromLTRB(10, 6, 10, 4),
      decoration: BoxDecoration(
        color: AppColors.surfaceRaised,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: AppColors.accentBorder.withValues(alpha: 0.65)),
        boxShadow: <BoxShadow>[
          BoxShadow(
            color: AppColors.shadow,
            blurRadius: 18,
            offset: const Offset(0, 8),
          ),
        ],
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          SizedBox(
            height: 2.5,
            child: LayoutBuilder(
              builder: (_, box) => Align(
                alignment: Alignment.centerLeft,
                child: Container(
                  width: box.maxWidth * value,
                  decoration: BoxDecoration(gradient: AppColors.brandGradient),
                ),
              ),
            ),
          ),
          SizedBox(
            height: 60,
            child: Row(
              children: <Widget>[
                Expanded(
                  child: InkWell(
                    key: const ValueKey<String>('mobile-open-now-playing'),
                    onTap: widget.onOpen,
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(10, 7, 4, 7),
                      child: Row(
                        children: <Widget>[
                          RotationTransition(
                            turns: _spinCtrl,
                            child: Container(
                              width: 42,
                              height: 42,
                              padding: const EdgeInsets.all(2),
                              decoration: BoxDecoration(
                                shape: BoxShape.circle,
                                gradient: AppColors.brandGradient,
                              ),
                              child: ClipOval(
                                child: widget.song.coverUrl.trim().isNotEmpty
                                    ? SuxinNetworkImage(
                                        url: widget.song.coverUrl,
                                        fit: BoxFit.cover,
                                        errorBuilder: (_, _, _) =>
                                            _miniCoverFallback(),
                                      )
                                    : _miniCoverFallback(),
                              ),
                            ),
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              mainAxisAlignment: MainAxisAlignment.center,
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                Row(
                                  children: <Widget>[
                                    Expanded(
                                      child: Text(
                                        widget.song.name,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: AppColors.textPrimary,
                                          fontSize: 13,
                                          fontWeight: FontWeight.w700,
                                        ),
                                      ),
                                    ),
                                    if (widget.qualityTag?.isNotEmpty == true) ...<Widget>[
                                      const SizedBox(width: 4),
                                      Container(
                                        padding: const EdgeInsets.symmetric(
                                          horizontal: 4.5,
                                          vertical: 1,
                                        ),
                                        decoration: BoxDecoration(
                                          color: AppColors.accentSoft,
                                          borderRadius: BorderRadius.circular(4),
                                        ),
                                        child: Text(
                                          widget.qualityTag!,
                                          style: TextStyle(
                                            color: AppColors.accentStrong,
                                            fontSize: 8.5,
                                            fontWeight: FontWeight.w900,
                                          ),
                                        ),
                                      ),
                                    ],
                                  ],
                                ),
                                const SizedBox(height: 3),
                                Row(
                                  children: <Widget>[
                                    MusicSourceBadge(
                                      source: widget.song.source,
                                      compact: true,
                                    ),
                                    const SizedBox(width: 5),
                                    Expanded(
                                      child: Text(
                                        subtitleText,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: widget.error == null
                                              ? AppColors.textMuted
                                              : AppColors.warning,
                                          fontSize: 10.5,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                InkWell(
                  key: const ValueKey<String>('mobile-mini-toggle'),
                  onTap: widget.loading ? null : widget.onTogglePlayback,
                  borderRadius: BorderRadius.circular(999),
                  child: Container(
                    width: 36,
                    height: 36,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      gradient: widget.loading ? null : AppColors.brandGradient,
                      color: widget.loading ? AppColors.surfaceHigh : null,
                    ),
                    child: widget.loading
                        ? const SizedBox.square(
                            dimension: 16,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : Icon(
                            widget.isPlaying
                                ? Icons.pause_rounded
                                : Icons.play_arrow_rounded,
                            size: 20,
                            color: AppColors.accentOn,
                          ),
                  ),
                ),
                if (widget.onNext != null)
                  IconButton(
                    tooltip: '下一首',
                    visualDensity: VisualDensity.compact,
                    onPressed: widget.onNext,
                    icon: Icon(
                      Icons.skip_next_rounded,
                      size: 22,
                      color: AppColors.textSecondary,
                    ),
                  ),
                if (widget.onOpenQueue != null)
                  IconButton(
                    tooltip: '播放队列',
                    visualDensity: VisualDensity.compact,
                    onPressed: widget.onOpenQueue,
                    icon: Icon(
                      Icons.queue_music_rounded,
                      size: 20,
                      color: AppColors.textSecondary,
                    ),
                  ),
                const SizedBox(width: 4),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _miniCoverFallback() {
    return Container(
      color: AppColors.surfaceHigh,
      alignment: Alignment.center,
      child: Text(
        _firstCharacter(widget.song.name),
        style: TextStyle(
          color: AppColors.accent,
          fontSize: 14,
          fontWeight: FontWeight.w800,
        ),
      ),
    );
  }
}

/// 底部 4-Tab 磨砂导航栏（发现 / 搜索 / 曲库 / 我的）。
class MobileBottomNavigation extends StatelessWidget {
  const MobileBottomNavigation({
    super.key,
    required this.selectedIndex,
    required this.onSelected,
  });

  final int selectedIndex;
  final ValueChanged<int> onSelected;

  @override
  Widget build(BuildContext context) {
    return Container(
      key: const ValueKey<String>('mobile-bottom-navigation'),
      height: 60,
      decoration: BoxDecoration(
        color: AppColors.surface,
        border: Border(top: BorderSide(color: AppColors.border)),
      ),
      child: Row(
        children: <Widget>[
          _MobileNavItem(
            key: const ValueKey<String>('mobile-tab-discover'),
            icon: Icons.explore_rounded,
            label: '发现',
            selected: selectedIndex == 0,
            onTap: () => onSelected(0),
          ),
          _MobileNavItem(
            key: const ValueKey<String>('mobile-tab-search'),
            icon: Icons.search_rounded,
            label: '搜索',
            selected: selectedIndex == 1,
            onTap: () => onSelected(1),
          ),
          _MobileNavItem(
            key: const ValueKey<String>('mobile-tab-library'),
            icon: Icons.library_music_rounded,
            label: '曲库',
            selected: selectedIndex == 2,
            onTap: () => onSelected(2),
          ),
          _MobileNavItem(
            key: const ValueKey<String>('mobile-tab-account'),
            icon: Icons.person_rounded,
            label: '我的',
            selected: selectedIndex == 3,
            onTap: () => onSelected(3),
          ),
        ],
      ),
    );
  }
}

class MobileSongRow extends StatelessWidget {
  const MobileSongRow({
    super.key,
    required this.song,
    required this.selected,
    required this.playing,
    required this.downloading,
    required this.downloadProgress,
    required this.onTap,
    required this.onTogglePlayback,
    required this.onDownload,
    this.onPlayMv,
    this.onAddToPlaylist,
    this.onRemove,
  });

  final Song song;
  final bool selected;
  final bool playing;
  final bool downloading;
  final double? downloadProgress;
  final VoidCallback onTap;
  final VoidCallback onTogglePlayback;
  final VoidCallback onDownload;
  final VoidCallback? onPlayMv;
  final VoidCallback? onAddToPlaylist;
  final VoidCallback? onRemove;

  @override
  Widget build(BuildContext context) {
    final qBadge = song.availableQualities.isNotEmpty
        ? shortQualityBadge(song.availableQualities.first)
        : '';
    return Material(
      color: selected
          ? AppColors.accentSoft.withValues(alpha: 0.54)
          : Colors.transparent,
      borderRadius: BorderRadius.circular(AppRadii.tile),
      child: InkWell(
        key: ValueKey<String>('mobile-song-${song.mediaKey}'),
        onTap: onTap,
        borderRadius: BorderRadius.circular(AppRadii.tile),
        child: SizedBox(
          height: 68,
          child: Row(
            children: <Widget>[
              const SizedBox(width: 6),
              Stack(
                alignment: Alignment.center,
                children: <Widget>[
                  _MobileCover(
                    url: song.coverUrl,
                    size: 50,
                    fallbackText: _firstCharacter(song.name),
                  ),
                  if (selected)
                    Container(
                      width: 50,
                      height: 50,
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.38),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: IconButton(
                        key: const ValueKey<String>('mobile-song-toggle'),
                        tooltip: playing ? '暂停' : '播放',
                        onPressed: onTogglePlayback,
                        padding: EdgeInsets.zero,
                        icon: Icon(
                          playing
                              ? Icons.pause_rounded
                              : Icons.play_arrow_rounded,
                          color: AppColors.accent,
                        ),
                      ),
                    ),
                ],
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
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
                              color: selected
                                  ? AppColors.accentStrong
                                  : AppColors.textPrimary,
                              fontSize: 14,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        const SizedBox(width: 5),
                        MusicSourceBadge(source: song.source, compact: true),
                        if (qBadge.isNotEmpty) ...<Widget>[
                          const SizedBox(width: 4),
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 4.5,
                              vertical: 1.5,
                            ),
                            decoration: BoxDecoration(
                              color: AppColors.accentSoft,
                              borderRadius: BorderRadius.circular(4),
                            ),
                            child: Text(
                              qBadge,
                              style: TextStyle(
                                color: AppColors.accentStrong,
                                fontSize: 8.5,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                          ),
                        ],
                        if (song.hasMv) ...<Widget>[
                          const SizedBox(width: 4),
                          const _MobileMvBadge(),
                        ],
                      ],
                    ),
                    const SizedBox(height: 4),
                    Text(
                      '${song.artistText} · ${song.album}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10.5,
                      ),
                    ),
                  ],
                ),
              ),
              Text(
                _formatDuration(Duration(seconds: song.durationSeconds)),
                style: TextStyle(
                  color: AppColors.textMuted,
                  fontSize: 9.5,
                  fontFeatures: const <FontFeature>[
                    FontFeature.tabularFigures(),
                  ],
                ),
              ),
              if (downloading)
                const Padding(
                  padding: EdgeInsets.symmetric(horizontal: 13),
                  child: SizedBox.square(
                    dimension: 17,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                )
              else
                PopupMenuButton<String>(
                  key: ValueKey<String>('mobile-song-more-${song.mediaKey}'),
                  tooltip: '更多操作',
                  icon: const Icon(Icons.more_horiz_rounded, size: 20),
                  onSelected: (value) {
                    switch (value) {
                      case 'download':
                        onDownload();
                      case 'mv':
                        onPlayMv?.call();
                      case 'playlist':
                        onAddToPlaylist?.call();
                      case 'remove':
                        onRemove?.call();
                    }
                  },
                  itemBuilder: (_) => <PopupMenuEntry<String>>[
                    const PopupMenuItem<String>(
                      value: 'download',
                      child: Text('无损下载'),
                    ),
                    if (onPlayMv != null)
                      const PopupMenuItem<String>(
                        value: 'mv',
                        child: Text('播放 MV'),
                      ),
                    if (onAddToPlaylist != null)
                      const PopupMenuItem<String>(
                        value: 'playlist',
                        child: Text('添加到歌单'),
                      ),
                    if (onRemove != null) ...<PopupMenuEntry<String>>[
                      const PopupMenuDivider(),
                      const PopupMenuItem<String>(
                        value: 'remove',
                        child: Text('从歌单移除'),
                      ),
                    ],
                  ],
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MobileHeader extends StatelessWidget {
  const _MobileHeader({
    required this.title,
    required this.subtitle,
    this.trailing,
  });

  final String title;
  final String subtitle;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: 58,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Row(
          children: <Widget>[
            Expanded(
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    title,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 19,
                      fontWeight: FontWeight.w800,
                      letterSpacing: -0.3,
                    ),
                  ),
                  Text(
                    subtitle,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 10.5),
                  ),
                ],
              ),
            ),
            ?trailing,
          ],
        ),
      ),
    );
  }
}

class _MobileAccountButton extends StatelessWidget {
  const _MobileAccountButton({
    required this.account,
    required this.avatarUrl,
    required this.loading,
    required this.onPressed,
    this.large = false,
  });

  final ClientAccountSession? account;
  final String avatarUrl;
  final bool loading;
  final VoidCallback onPressed;
  final bool large;

  @override
  Widget build(BuildContext context) {
    final size = large ? 50.0 : 34.0;
    return Tooltip(
      message: '六平台音乐账号管理',
      child: InkWell(
        key: const ValueKey<String>('mobile-account-button'),
        onTap: loading ? null : onPressed,
        borderRadius: BorderRadius.circular(size / 2),
        child: Container(
          width: size,
          height: size,
          clipBehavior: Clip.antiAlias,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: AppColors.surfaceHigh,
            border: Border.all(color: AppColors.accentBorder),
          ),
          alignment: Alignment.center,
          child: loading
              ? SizedBox.square(
                  dimension: large ? 20 : 15,
                  child: const CircularProgressIndicator(strokeWidth: 2),
                )
              : avatarUrl.trim().isEmpty
              ? Text(
                  account?.avatarFallbackText ?? '柒',
                  style: TextStyle(
                    color: AppColors.accentStrong,
                    fontSize: large ? 17 : 12,
                    fontWeight: FontWeight.w800,
                  ),
                )
              : SuxinNetworkImage(
                  url: avatarUrl,
                  width: size,
                  height: size,
                  fit: BoxFit.cover,
                  errorBuilder: (_, _, _) => Text(
                    account?.avatarFallbackText ?? '柒',
                    style: TextStyle(
                      color: AppColors.accentStrong,
                      fontSize: large ? 17 : 12,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
        ),
      ),
    );
  }
}

class _MobileGroupCard extends StatelessWidget {
  const _MobileGroupCard({
    required this.title,
    required this.subtitle,
    required this.action,
    required this.children,
  });

  final String title;
  final String subtitle;
  final Widget action;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Container(
      decoration: appPanelDecoration(radius: AppRadii.tile),
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: <Widget>[
          SizedBox(
            height: 50,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(14, 0, 4, 0),
              child: Row(
                children: <Widget>[
                  Text(
                    title,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 13.5,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const Spacer(),
                  Text(
                    subtitle,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 10.5),
                  ),
                  action,
                ],
              ),
            ),
          ),
          for (final child in children) child,
        ],
      ),
    );
  }
}

class _MobilePlaylistTile extends StatelessWidget {
  const _MobilePlaylistTile({
    required this.playlist,
    required this.onOpen,
    this.remote = false,
    this.onRename,
    this.onDelete,
  });

  final Playlist playlist;
  final VoidCallback onOpen;
  final bool remote;
  final VoidCallback? onRename;
  final VoidCallback? onDelete;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: Colors.transparent,
      child: InkWell(
        key: ValueKey<String>('mobile-playlist-${playlist.id}'),
        onTap: onOpen,
        child: Container(
          constraints: const BoxConstraints(minHeight: 48),
          padding: const EdgeInsets.fromLTRB(12, 6, 4, 6),
          decoration: BoxDecoration(
            border: Border(top: BorderSide(color: AppColors.border)),
          ),
          child: Row(
            children: <Widget>[
              Container(
                width: 34,
                height: 34,
                decoration: BoxDecoration(
                  color: remote ? AppColors.accentSoft : AppColors.surfaceHigh,
                  borderRadius: BorderRadius.circular(8),
                ),
                alignment: Alignment.center,
                child: Icon(
                  remote
                      ? Icons.cloud_queue_rounded
                      : playlist.isRecentlyPlayed
                      ? Icons.history_rounded
                      : Icons.queue_music_rounded,
                  color: remote || playlist.isRecentlyPlayed
                      ? AppColors.accentStrong
                      : AppColors.textSecondary,
                  size: 17,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      playlist.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 13.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Text(
                      playlist.isRecentlyPlayed
                          ? '本地歌单 · ${playlist.songs.length} 首'
                          : '${remote ? '远程歌单' : '本地歌单'} · ${playlist.songs.length} 首',
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 10.5,
                      ),
                    ),
                  ],
                ),
              ),
              if (onRename != null || onDelete != null)
                PopupMenuButton<String>(
                  tooltip: '歌单操作',
                  onSelected: (value) {
                    if (value == 'rename') onRename?.call();
                    if (value == 'delete') onDelete?.call();
                  },
                  itemBuilder: (_) => const <PopupMenuEntry<String>>[
                    PopupMenuItem<String>(value: 'rename', child: Text('重命名')),
                    PopupMenuItem<String>(value: 'delete', child: Text('删除')),
                  ],
                )
              else
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 14),
                  child: Icon(
                    Icons.chevron_right_rounded,
                    size: 18,
                    color: AppColors.textMuted,
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MobilePlatformChip extends StatelessWidget {
  const _MobilePlatformChip({
    super.key,
    required this.label,
    required this.selected,
    required this.connected,
    required this.onTap,
  });

  final String label;
  final bool selected;
  final bool connected;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: selected ? AppColors.accentSoft : AppColors.surfaceRaised,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: selected
                ? AppColors.accentBorder
                : connected
                ? AppColors.accent.withValues(alpha: 0.38)
                : AppColors.border,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Container(
              width: 6,
              height: 6,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: connected
                    ? AppColors.accent
                    : AppColors.textDisabled.withValues(alpha: 0.45),
              ),
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                color: selected || connected
                    ? AppColors.accentStrong
                    : AppColors.textSecondary,
                fontSize: 11.5,
                fontWeight: selected ? FontWeight.w800 : FontWeight.w600,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _MobileCreatePlaylistPrompt extends StatelessWidget {
  const _MobileCreatePlaylistPrompt({super.key, required this.onPressed});

  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 11, 12, 12),
      decoration: BoxDecoration(
        border: Border(top: BorderSide(color: AppColors.border)),
      ),
      child: Row(
        children: <Widget>[
          Container(
            width: 34,
            height: 34,
            decoration: BoxDecoration(
              color: AppColors.accentSoft,
              borderRadius: BorderRadius.circular(8),
            ),
            alignment: Alignment.center,
            child: Icon(
              Icons.playlist_add_rounded,
              size: 18,
              color: AppColors.accentStrong,
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  '还没有自建歌单',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 12.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  '新建本地歌单后即可收藏喜欢的歌曲',
                  style: TextStyle(color: AppColors.textMuted, fontSize: 10.5),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          FilledButton.tonalIcon(
            onPressed: onPressed,
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.accentSoft,
              foregroundColor: AppColors.accentStrong,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              minimumSize: const Size(0, 32),
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: const Icon(Icons.add_rounded, size: 16),
            label: const Text(
              '新建歌单',
              style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w700),
            ),
          ),
        ],
      ),
    );
  }
}

class _MobileRemoteLogin extends StatelessWidget {
  const _MobileRemoteLogin({
    required this.onPressed,
    required this.loading,
    this.sourceLabel = '',
  });

  final VoidCallback onPressed;
  final bool loading;
  final String sourceLabel;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
      child: Row(
        children: <Widget>[
          Expanded(
            child: Text(
              sourceLabel.isEmpty
                  ? '登录后可读取六平台个人收藏歌单'
                  : '登录$sourceLabel可同步该平台个人歌单',
              style: TextStyle(color: AppColors.textMuted, fontSize: 11),
            ),
          ),
          TextButton(
            onPressed: loading ? null : onPressed,
            child: Text(loading ? '登录中' : '去登录'),
          ),
        ],
      ),
    );
  }
}

class _MobileInfoRow extends StatelessWidget {
  const _MobileInfoRow({
    super.key,
    required this.icon,
    required this.title,
    required this.value,
    this.onTap,
  });

  final IconData icon;
  final String title;
  final String value;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final row = Row(
      children: <Widget>[
        Icon(icon, size: 19, color: AppColors.accentStrong),
        const SizedBox(width: 11),
        Expanded(
          child: Text(
            title,
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        Flexible(
          child: Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
          ),
        ),
        if (onTap != null) ...<Widget>[
          const SizedBox(width: 4),
          Icon(
            Icons.chevron_right_rounded,
            size: 18,
            color: AppColors.textMuted,
          ),
        ],
      ],
    );
    if (onTap == null) {
      return Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
        child: row,
      );
    }
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
        child: row,
      ),
    );
  }
}

class _MobileNavItem extends StatelessWidget {
  const _MobileNavItem({
    super.key,
    required this.icon,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Expanded(
      child: InkWell(
        onTap: onTap,
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: <Widget>[
            Icon(
              icon,
              size: 21,
              color: selected ? AppColors.accent : AppColors.textMuted,
            ),
            const SizedBox(height: 3),
            Text(
              label,
              style: TextStyle(
                color: selected ? AppColors.accentStrong : AppColors.textMuted,
                fontSize: 10.5,
                fontWeight: selected ? FontWeight.w800 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _MobileCover extends StatelessWidget {
  const _MobileCover({
    required this.url,
    required this.size,
    required this.fallbackText,
  });

  final String url;
  final double size;
  final String fallbackText;

  @override
  Widget build(BuildContext context) {
    final trimmed = url.trim();
    return ClipRRect(
      borderRadius: BorderRadius.circular(10),
      child: Container(
        width: size,
        height: size,
        color: AppColors.surfaceHigh,
        alignment: Alignment.center,
        child: trimmed.isEmpty
            ? _fallback()
            : SuxinNetworkImage(
                url: trimmed,
                width: size,
                height: size,
                fit: BoxFit.cover,
                errorBuilder: (_, _, _) => _fallback(),
              ),
      ),
    );
  }

  Widget _fallback() {
    return Text(
      fallbackText,
      style: TextStyle(
        color: AppColors.accentStrong,
        fontSize: size * 0.34,
        fontWeight: FontWeight.w800,
      ),
    );
  }
}

class _MobileMvBadge extends StatelessWidget {
  const _MobileMvBadge();

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1.5),
      decoration: BoxDecoration(
        color: AppColors.infoSurface,
        borderRadius: BorderRadius.circular(4),
      ),
      child: Text(
        'MV',
        style: TextStyle(
          color: AppColors.info,
          fontSize: 8.5,
          fontWeight: FontWeight.w800,
        ),
      ),
    );
  }
}

class _MobileEmptyState extends StatelessWidget {
  const _MobileEmptyState({
    required this.icon,
    required this.title,
    required this.description,
  });

  final IconData icon;
  final String title;
  final String description;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(icon, size: 36, color: AppColors.textDisabled),
            const SizedBox(height: 10),
            Text(
              title,
              style: TextStyle(
                color: AppColors.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w700,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              description,
              textAlign: TextAlign.center,
              style: TextStyle(color: AppColors.textMuted, fontSize: 12),
            ),
          ],
        ),
      ),
    );
  }
}

class _MobileGroupEmpty extends StatelessWidget {
  const _MobileGroupEmpty({required this.icon, required this.text});

  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 18, horizontal: 12),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.center,
        children: <Widget>[
          Icon(icon, size: 17, color: AppColors.textMuted),
          const SizedBox(width: 7),
          Text(
            text,
            style: TextStyle(color: AppColors.textMuted, fontSize: 12),
          ),
        ],
      ),
    );
  }
}

String _firstCharacter(String value) {
  final trimmed = value.trim();
  if (trimmed.isEmpty) return '♪';
  return trimmed.substring(0, 1).toUpperCase();
}

String _formatDuration(Duration duration) {
  final total = duration.inSeconds.clamp(0, 359999);
  return '${total ~/ 60}:${(total % 60).toString().padLeft(2, '0')}';
}

/// 手机端「我的」页三分组（猫娘 8 / Codex 8 / 经典 8）24 套主题选择器。
class _MobileThemeCollectionPicker extends StatefulWidget {
  const _MobileThemeCollectionPicker({
    required this.activeTheme,
    required this.onThemeSelected,
  });

  final SuxinAccentTheme activeTheme;
  final ValueChanged<SuxinAccentTheme> onThemeSelected;

  @override
  State<_MobileThemeCollectionPicker> createState() =>
      _MobileThemeCollectionPickerState();
}

class _MobileThemeCollectionPickerState
    extends State<_MobileThemeCollectionPicker> {
  late ThemeCollection _selectedCollection = widget.activeTheme.collection;

  @override
  void didUpdateWidget(covariant _MobileThemeCollectionPicker oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.activeTheme != widget.activeTheme) {
      _selectedCollection = widget.activeTheme.collection;
    }
  }

  @override
  Widget build(BuildContext context) {
    final items = SuxinAccentTheme.byCollection(_selectedCollection);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Container(
          padding: const EdgeInsets.all(3),
          decoration: BoxDecoration(
            color: AppColors.surfaceRaised,
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: AppColors.border),
          ),
          child: Row(
            children: <Widget>[
              for (final col in ThemeCollection.values)
                Expanded(
                  child: GestureDetector(
                    key: ValueKey<String>('mobile-theme-collection-${col.id}'),
                    onTap: () => setState(() => _selectedCollection = col),
                    child: AnimatedContainer(
                      duration: AppDurations.fast,
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      alignment: Alignment.center,
                      decoration: BoxDecoration(
                        color: _selectedCollection == col
                            ? AppColors.accentSoft
                            : Colors.transparent,
                        borderRadius: BorderRadius.circular(7),
                        border: Border.all(
                          color: _selectedCollection == col
                              ? AppColors.accentBorder
                              : Colors.transparent,
                        ),
                      ),
                      child: Text(
                        col.label,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: _selectedCollection == col
                              ? AppColors.accentStrong
                              : AppColors.textSecondary,
                          fontSize: 11,
                          fontWeight: _selectedCollection == col
                              ? FontWeight.w800
                              : FontWeight.w600,
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        Wrap(
          spacing: 12,
          runSpacing: 12,
          alignment: WrapAlignment.spaceBetween,
          children: <Widget>[
            for (final preset in items)
              GestureDetector(
                key: ValueKey<String>('theme-preset-${preset.id}'),
                onTap: () => widget.onThemeSelected(preset),
                child: SizedBox(
                  width: 52,
                  child: Column(
                    children: <Widget>[
                      AnimatedContainer(
                        duration: AppDurations.fast,
                        width: 36,
                        height: 36,
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topLeft,
                            end: Alignment.bottomRight,
                            colors: <Color>[preset.swatchFill, preset.swatchEnd],
                          ),
                          shape: BoxShape.circle,
                          border: Border.all(
                            color: widget.activeTheme == preset
                                ? AppColors.textPrimary
                                : (preset.isMonochrome
                                      ? AppColors.borderStrong
                                      : Colors.transparent),
                            width: widget.activeTheme == preset ? 2.5 : 1.2,
                          ),
                          boxShadow:
                              widget.activeTheme == preset &&
                                  !preset.isMonochrome
                              ? <BoxShadow>[
                                  BoxShadow(
                                    color: preset.c400.withValues(alpha: 0.50),
                                    blurRadius: 12,
                                  ),
                                ]
                              : null,
                        ),
                        child: widget.activeTheme == preset
                            ? Icon(
                                Icons.check_rounded,
                                size: 17,
                                color: preset.swatchCheckColor,
                              )
                            : null,
                      ),
                      const SizedBox(height: 5),
                      Text(
                        preset.label,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: widget.activeTheme == preset
                              ? AppColors.textPrimary
                              : AppColors.textMuted,
                          fontSize: 10,
                          fontWeight: widget.activeTheme == preset
                              ? FontWeight.w700
                              : FontWeight.w400,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ],
    );
  }
}
