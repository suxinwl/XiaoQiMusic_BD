import 'package:flutter/material.dart';

import '../models/playback.dart';
import '../models/song.dart';
import '../theme/app_theme.dart';
import 'music_source_badge.dart';

const List<String> kXiaoQiDspPresets = <String>[
  '极光空间环绕',
  '纯净原声直出',
  '动感超重低音',
  '清澈人声增强',
  'Hi-Fi 音乐厅',
  '深夜轻柔护耳',
];

/// 无损下载音质选择底部抽屉（复刻 xiaoqi_music.tsx DownloadModal）。
Future<String?> showXiaoQiDownloadSheet(
  BuildContext context, {
  required Song song,
  required List<String> availableQualities,
}) {
  final options = <(String id, String title, String subtitle, String badge)>[
    ('master', '母带级 Hi-Res', '至高 24bit / 96kHz 沉浸母带', 'HR'),
    ('flac', '无损音质 FLAC', 'CD 级无损压缩音频', 'SQ'),
    ('320mp3', '极高音质 320k', '320kbps 高码率 MP3', 'HQ'),
    ('128mp3', '标准音质 128k', '省流快速缓存', 'STD'),
  ];
  return showModalBottomSheet<String>(
    context: context,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (sheetCtx) => Container(
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
        border: Border.all(color: AppColors.borderStrong),
      ),
      padding: const EdgeInsets.fromLTRB(18, 10, 18, 22),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Center(
            child: Container(
              width: 36,
              height: 4,
              decoration: BoxDecoration(
                color: AppColors.borderStrong,
                borderRadius: BorderRadius.circular(99),
              ),
            ),
          ),
          const SizedBox(height: 14),
          Row(
            children: <Widget>[
              Icon(Icons.download_rounded, color: AppColors.accent, size: 20),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      '选择无损下载音质',
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 16,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    Text(
                      '${song.name} · ${song.artistText}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          for (final opt in options) ...<Widget>[
            InkWell(
              onTap: () => Navigator.of(sheetCtx).pop(opt.$1),
              borderRadius: BorderRadius.circular(14),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                decoration: BoxDecoration(
                  color: AppColors.surfaceRaised,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(
                    color: availableQualities.contains(opt.$1)
                        ? AppColors.accentBorder
                        : AppColors.border,
                  ),
                ),
                child: Row(
                  children: <Widget>[
                    Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 7,
                        vertical: 3,
                      ),
                      decoration: BoxDecoration(
                        gradient: AppColors.brandGradient,
                        borderRadius: BorderRadius.circular(7),
                      ),
                      child: Text(
                        opt.$4,
                        style: TextStyle(
                          color: AppColors.accentOn,
                          fontSize: 10,
                          fontWeight: FontWeight.w900,
                        ),
                      ),
                    ),
                    const SizedBox(width: 11),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            opt.$2,
                            style: TextStyle(
                              color: AppColors.textPrimary,
                              fontSize: 13.5,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          Text(
                            opt.$3,
                            style: TextStyle(
                              color: AppColors.textMuted,
                              fontSize: 10.5,
                            ),
                          ),
                        ],
                      ),
                    ),
                    Icon(
                      Icons.download_for_offline_rounded,
                      color: AppColors.accent,
                      size: 20,
                    ),
                  ],
                ),
              ),
            ),
            const SizedBox(height: 8),
          ],
        ],
      ),
    ),
  );
}

/// 播放队列底部抽屉（复刻 xiaoqi_music.tsx QueueDrawer）。
Future<void> showXiaoQiQueueSheet(
  BuildContext context, {
  required List<Song> queue,
  required Song? currentSong,
  required bool isPlaying,
  required ValueChanged<int> onSelectIndex,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (sheetCtx) => FractionallySizedBox(
      heightFactor: 0.65,
      child: Container(
        key: const ValueKey<String>('mobile-queue-sheet'),
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
          border: Border.all(color: AppColors.borderStrong),
        ),
        child: Column(
          children: <Widget>[
            const SizedBox(height: 10),
            Container(
              width: 36,
              height: 4,
              decoration: BoxDecoration(
                color: AppColors.borderStrong,
                borderRadius: BorderRadius.circular(99),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(18, 12, 10, 10),
              child: Row(
                children: <Widget>[
                  Icon(Icons.queue_music_rounded, color: AppColors.accent),
                  const SizedBox(width: 8),
                  Text(
                    '当前播放队列',
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 16,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                  const SizedBox(width: 6),
                  Text(
                    '(${queue.length} 首)',
                    style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                  ),
                  const Spacer(),
                  IconButton(
                    onPressed: () => Navigator.of(sheetCtx).pop(),
                    icon: const Icon(Icons.close_rounded),
                  ),
                ],
              ),
            ),
            Divider(height: 1, color: AppColors.border),
            Expanded(
              child: queue.isEmpty
                  ? Center(
                      child: Text(
                        '播放队列为空',
                        style: TextStyle(color: AppColors.textMuted),
                      ),
                    )
                  : ListView.separated(
                      padding: const EdgeInsets.fromLTRB(12, 8, 12, 20),
                      itemCount: queue.length,
                      separatorBuilder: (_, _) =>
                          Divider(height: 1, color: AppColors.border),
                      itemBuilder: (_, index) {
                        final song = queue[index];
                        final active = currentSong?.mediaKey == song.mediaKey;
                        return ListTile(
                          dense: true,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(12),
                          ),
                          tileColor: active ? AppColors.accentSoft : null,
                          leading: active
                              ? Icon(
                                  isPlaying
                                      ? Icons.graphic_eq_rounded
                                      : Icons.pause_circle_rounded,
                                  color: AppColors.accent,
                                  size: 20,
                                )
                              : Text(
                                  '${index + 1}',
                                  style: TextStyle(
                                    color: AppColors.textMuted,
                                    fontSize: 12,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                          title: Text(
                            song.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: active
                                  ? AppColors.accentStrong
                                  : AppColors.textPrimary,
                              fontWeight:
                                  active ? FontWeight.w700 : FontWeight.w500,
                              fontSize: 13.5,
                            ),
                          ),
                          subtitle: Row(
                            children: <Widget>[
                              MusicSourceBadge(
                                source: song.source,
                                compact: true,
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: Text(
                                  song.artistText,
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
                          onTap: () {
                            Navigator.of(sheetCtx).pop();
                            onSelectIndex(index);
                          },
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    ),
  );
}

/// 声学 DSP 音效与桌面歌词字号调谐面板（复刻 xiaoqi_music.tsx AudioEngineModal）。
Future<void> showXiaoQiAudioEngineSheet(
  BuildContext context, {
  required String currentPreset,
  required double lyricsFontSize,
  required bool desktopLyricsVisible,
  required ValueChanged<String> onPresetChanged,
  required ValueChanged<double> onLyricsFontSizeChanged,
  required VoidCallback onToggleDesktopLyrics,
}) {
  var selectedPreset = currentPreset;
  var fontSize = lyricsFontSize;
  return showModalBottomSheet<void>(
    context: context,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (sheetCtx) => StatefulBuilder(
      builder: (context, setModalState) => Container(
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
          border: Border.all(color: AppColors.borderStrong),
        ),
        padding: const EdgeInsets.fromLTRB(18, 10, 18, 24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            Center(
              child: Container(
                width: 36,
                height: 4,
                decoration: BoxDecoration(
                  color: AppColors.borderStrong,
                  borderRadius: BorderRadius.circular(99),
                ),
              ),
            ),
            const SizedBox(height: 12),
            Row(
              children: <Widget>[
                Icon(Icons.equalizer_rounded, color: AppColors.accent),
                const SizedBox(width: 8),
                Text(
                  '小柒 DSP 声场与歌词调谐',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 16,
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                for (final preset in kXiaoQiDspPresets)
                  ChoiceChip(
                    label: Text(preset),
                    selected: selectedPreset == preset,
                    selectedColor: AppColors.accentSoft,
                    labelStyle: TextStyle(
                      color: selectedPreset == preset
                          ? AppColors.accentStrong
                          : AppColors.textSecondary,
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                    ),
                    onSelected: (_) {
                      setModalState(() => selectedPreset = preset);
                      onPresetChanged(preset);
                    },
                  ),
              ],
            ),
            const SizedBox(height: 16),
            Row(
              children: <Widget>[
                Text(
                  '桌面悬浮歌词字号',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 13,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const Spacer(),
                Text(
                  '${fontSize.round()} sp',
                  style: TextStyle(
                    color: AppColors.accentStrong,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ],
            ),
            Slider(
              value: fontSize.clamp(16, 28),
              min: 16,
              max: 28,
              divisions: 6,
              activeColor: AppColors.accent,
              onChanged: (v) {
                setModalState(() => fontSize = v);
                onLyricsFontSizeChanged(v);
              },
            ),
            const SizedBox(height: 6),
            FilledButton.icon(
              onPressed: () {
                Navigator.of(sheetCtx).pop();
                onToggleDesktopLyrics();
              },
              icon: const Icon(Icons.subtitles_rounded, size: 18),
              label: Text(desktopLyricsVisible ? '关闭悬浮桌面歌词' : '立即开启悬浮桌面歌词'),
            ),
          ],
        ),
      ),
    ),
  );
}

/// 发现页歌单 / 榜单详情抽屉（支持一键播放全部与单曲点播）。
Future<void> showXiaoQiDiscoverDetailSheet(
  BuildContext context, {
  required String title,
  required String subtitle,
  required Future<List<Song>> songsFuture,
  required void Function(List<Song> queue, int index) onPlayTrack,
  required ValueChanged<Song> onAddToPlaylist,
}) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    backgroundColor: Colors.transparent,
    builder: (sheetCtx) => FractionallySizedBox(
      heightFactor: 0.78,
      child: Container(
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
          border: Border.all(color: AppColors.borderStrong),
        ),
        child: FutureBuilder<List<Song>>(
          future: songsFuture,
          builder: (context, snap) {
            final songs = snap.data ?? const <Song>[];
            return Column(
              children: <Widget>[
                const SizedBox(height: 10),
                Container(
                  width: 36,
                  height: 4,
                  decoration: BoxDecoration(
                    color: AppColors.borderStrong,
                    borderRadius: BorderRadius.circular(99),
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(18, 12, 12, 12),
                  child: Row(
                    children: <Widget>[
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
                                fontSize: 16,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                            Text(
                              songs.isNotEmpty
                                  ? '$subtitle · ${songs.length} 首曲目'
                                  : subtitle,
                              style: TextStyle(
                                color: AppColors.textMuted,
                                fontSize: 11,
                              ),
                            ),
                          ],
                        ),
                      ),
                      if (songs.isNotEmpty)
                        FilledButton.icon(
                          onPressed: () {
                            Navigator.of(sheetCtx).pop();
                            onPlayTrack(songs, 0);
                          },
                          icon: const Icon(Icons.play_arrow_rounded, size: 17),
                          label: const Text('播放全部'),
                        ),
                    ],
                  ),
                ),
                Divider(height: 1, color: AppColors.border),
                Expanded(
                  child: snap.connectionState == ConnectionState.waiting
                      ? Center(
                          child: CircularProgressIndicator(
                            color: AppColors.accent,
                            strokeWidth: 2,
                          ),
                        )
                      : songs.isEmpty
                      ? Center(
                          child: Text(
                            snap.hasError ? '加载曲目失败，请稍后重试' : '暂无曲目',
                            style: TextStyle(color: AppColors.textMuted),
                          ),
                        )
                      : ListView.separated(
                          padding: const EdgeInsets.fromLTRB(12, 8, 12, 24),
                          itemCount: songs.length,
                          separatorBuilder: (_, _) =>
                              Divider(height: 1, color: AppColors.border),
                          itemBuilder: (_, index) {
                            final song = songs[index];
                            return ListTile(
                              dense: true,
                              leading: SizedBox(
                                width: 24,
                                child: Text(
                                  '${index + 1}',
                                  textAlign: TextAlign.center,
                                  style: TextStyle(
                                    color: AppColors.textMuted,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                              ),
                              title: Text(
                                song.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: AppColors.textPrimary,
                                  fontWeight: FontWeight.w600,
                                  fontSize: 13.5,
                                ),
                              ),
                              subtitle: Row(
                                children: <Widget>[
                                  MusicSourceBadge(
                                    source: song.source,
                                    compact: true,
                                  ),
                                  const SizedBox(width: 6),
                                  Expanded(
                                    child: Text(
                                      song.artistText,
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
                              trailing: IconButton(
                                tooltip: '添加到歌单',
                                onPressed: () => onAddToPlaylist(song),
                                icon: Icon(
                                  Icons.playlist_add_rounded,
                                  size: 19,
                                  color: AppColors.textMuted,
                                ),
                              ),
                              onTap: () {
                                Navigator.of(sheetCtx).pop();
                                onPlayTrack(songs, index);
                              },
                            );
                          },
                        ),
                ),
              ],
            );
          },
        ),
      ),
    ),
  );
}

/// 格式化音质短标签（HR / SQ / HQ / STD）。
String shortQualityBadge(String? quality) {
  final q = (quality ?? '').toLowerCase();
  if (q == 'master' || q.contains('hires') || q.contains('24bit')) return 'HR';
  if (q == 'flac') return 'SQ';
  if (q == '320mp3' || q == '320k') return 'HQ';
  return formatQualityLabel(q).isEmpty ? 'HQ' : 'STD';
}
