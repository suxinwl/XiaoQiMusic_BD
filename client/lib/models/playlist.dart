import 'package:flutter/material.dart';

import '../api/origin_pool.dart';
import 'client_account.dart';
import 'music_source.dart';

/// 内置“最近播放”歌单的固定 ID。
const String recentlyPlayedPlaylistId = 'recently-played';

/// 生成远程歌单在本地 SQLite 中的稳定 ID。
String remotePlaylistStorageId(
  String accountId,
  String remoteId, {
  required MusicSource source,
}) {
  return 'remote:${source.storageValue}:${accountId.trim()}:${remoteId.trim()}';
}

/// 歌单内的一首平台歌曲引用（同时支持数字 ID 与酷狗/咪咕字符串 ID）。
class PlaylistSongRef {
  /// 创建歌曲引用。
  const PlaylistSongRef({
    required this.source,
    required this.songId,
    this.rawSongId = '',
  });

  /// 歌曲所属平台。
  final MusicSource source;

  /// 数字歌曲 ID（用于 QQ/网易云兼容）。
  final int songId;

  /// 字符串歌曲 ID（用于酷狗 Hash / 咪咕 CopyrightID / 酷我 RID）。
  final String rawSongId;

  String get effectiveSongId =>
      rawSongId.trim().isNotEmpty ? rawSongId.trim() : '$songId';

  /// 跨平台唯一键。
  String get mediaKey => '${source.storageValue}:$effectiveSongId';
}

/// 歌单数据来源。
enum PlaylistSource { local, remote }

/// 歌单来源的数据库取值与界面辅助方法。
extension PlaylistSourceDetails on PlaylistSource {
  String get storageValue => switch (this) {
    PlaylistSource.local => 'local',
    PlaylistSource.remote => 'remote',
  };

  String get label => switch (this) {
    PlaylistSource.local => '本地歌单',
    PlaylistSource.remote => '远程歌单',
  };

  static PlaylistSource fromStorage(String? value) {
    return switch (value?.trim().toLowerCase()) {
      'local' => PlaylistSource.local,
      'remote' => PlaylistSource.remote,
      _ => throw FormatException('无效的歌单来源: ${value ?? ''}'),
    };
  }
}

/// 当前队列的播放模式。
enum PlayMode { sequentialLoop, repeatOne, shuffle }

/// 播放模式的持久化值与界面文案。
extension PlayModeDetails on PlayMode {
  String get storageValue => switch (this) {
    PlayMode.sequentialLoop => 'sequential_loop',
    PlayMode.repeatOne => 'repeat_one',
    PlayMode.shuffle => 'shuffle',
  };

  String get label => switch (this) {
    PlayMode.sequentialLoop => '顺序循环',
    PlayMode.repeatOne => '单曲循环',
    PlayMode.shuffle => '随机播放',
  };

  IconData get icon => switch (this) {
    PlayMode.sequentialLoop => Icons.repeat_rounded,
    PlayMode.repeatOne => Icons.repeat_one_rounded,
    PlayMode.shuffle => Icons.shuffle_rounded,
  };

  static PlayMode fromStorage(String? value) {
    return switch (value?.trim().toLowerCase()) {
      'sequential_loop' => PlayMode.sequentialLoop,
      'repeat_one' => PlayMode.repeatOne,
      'shuffle' => PlayMode.shuffle,
      _ => PlayMode.sequentialLoop,
    };
  }
}

/// 歌单及其跨平台歌曲顺序。
class Playlist {
  Playlist({
    required this.id,
    required this.name,
    required List<PlaylistSongRef> songs,
    required this.builtIn,
    this.source = PlaylistSource.local,
    this.musicSource,
    this.accountId = '',
    this.remoteId = '',
    this.coverUrl = '',
    this.updatedAt,
  }) : songs = List<PlaylistSongRef>.unmodifiable(songs);

  final String id;
  final String name;
  final List<PlaylistSongRef> songs;
  final bool builtIn;
  final PlaylistSource source;
  final MusicSource? musicSource;
  final String accountId;
  final String remoteId;
  final String coverUrl;
  final DateTime? updatedAt;

  bool get isRemote => source == PlaylistSource.remote;
  bool get isLocal => source == PlaylistSource.local;
  bool get isRecentlyPlayed => id == recentlyPlayedPlaylistId;
  bool get allowsManualAdd => isLocal && !builtIn;
  bool get allowsReorder => isLocal && !builtIn;
  bool get allowsLocalManagement => isLocal && !builtIn;
}

/// 后端返回的单次远程歌单快照。
class RemotePlaylistSnapshot {
  RemotePlaylistSnapshot({
    required this.id,
    required this.source,
    required this.name,
    required this.coverUrl,
    required this.songCount,
    required List<int> trackIds,
    List<String> rawTrackIds = const <String>[],
  }) : trackIds = List<int>.unmodifiable(trackIds),
       rawTrackIds = List<String>.unmodifiable(rawTrackIds);

  final String id;
  final MusicSource source;
  final String name;
  final String coverUrl;
  final int songCount;
  final List<int> trackIds;
  final List<String> rawTrackIds;
}

/// 一次读取得到的歌单、六平台账号、主题与服务器偏好快照。
class LibrarySnapshot {
  LibrarySnapshot({
    required List<Playlist> playlists,
    required this.playMode,
    required this.volume,
    required this.selectedSource,
    required this.preferredQualityQq,
    required this.preferredQualityNetease,
    required List<ClientAccountSession> clientAccounts,
    required this.qqAccount,
    required this.neteaseAccount,
    Map<MusicSource, ClientAccountSession?> accountsBySource =
        const <MusicSource, ClientAccountSession?>{},
    Map<MusicSource, String> preferredQualities = const <MusicSource, String>{},
    this.customServerUrl = '',
    this.routingMode = OriginRoutingMode.failover,
    this.themeId = 'aurora',
    this.appearanceId = 'dark',
  }) : playlists = List<Playlist>.unmodifiable(playlists),
       clientAccounts = List<ClientAccountSession>.unmodifiable(clientAccounts),
       accountsBySource = Map<MusicSource, ClientAccountSession?>.unmodifiable(
         <MusicSource, ClientAccountSession?>{
           MusicSource.qq: qqAccount,
           MusicSource.netease: neteaseAccount,
           ...accountsBySource,
         },
       ),
       preferredQualities = Map<MusicSource, String>.unmodifiable(
         <MusicSource, String>{
           MusicSource.qq: preferredQualityQq,
           MusicSource.netease: preferredQualityNetease,
           MusicSource.kuwo: 'flac',
           MusicSource.kugou: 'flac',
           MusicSource.migu: 'flac',
           MusicSource.soda: 'flac',
           ...preferredQualities,
         },
       );

  final List<Playlist> playlists;
  final PlayMode playMode;
  final double volume;
  final MusicSource selectedSource;
  final String preferredQualityQq;
  final String preferredQualityNetease;
  final List<ClientAccountSession> clientAccounts;
  final ClientAccountSession? qqAccount;
  final ClientAccountSession? neteaseAccount;
  final Map<MusicSource, ClientAccountSession?> accountsBySource;
  final Map<MusicSource, String> preferredQualities;
  final String customServerUrl;
  final OriginRoutingMode routingMode;
  final String themeId;
  final String appearanceId;

  /// 指定平台当前账号（支持全部 6 平台）。
  ClientAccountSession? accountFor(MusicSource source) =>
      accountsBySource[source];

  /// 指定平台保存的账号列表。
  List<ClientAccountSession> accountsFor(MusicSource source) => clientAccounts
      .where((account) => account.source == source)
      .toList(growable: false);

  /// 指定平台的首选音质。
  String preferredQualityFor(MusicSource source) =>
      preferredQualities[source] ?? 'flac';

  Playlist get recentlyPlayed => playlists.firstWhere(
    (playlist) => playlist.isLocal && playlist.isRecentlyPlayed,
    orElse: () => Playlist(
      id: recentlyPlayedPlaylistId,
      name: '最近播放',
      songs: const <PlaylistSongRef>[],
      builtIn: true,
    ),
  );

  List<Playlist> get localPlaylists =>
      playlists.where((playlist) => playlist.isLocal).toList(growable: false);

  List<Playlist> remotePlaylistsFor(MusicSource source, String accountId) {
    final normalized = accountId.trim();
    if (normalized.isEmpty) return const <Playlist>[];
    return playlists
        .where(
          (playlist) =>
              playlist.isRemote &&
              playlist.musicSource == source &&
              playlist.accountId == normalized,
        )
        .toList(growable: false);
  }

  List<Playlist> get customPlaylists => playlists
      .where((playlist) => playlist.isLocal && !playlist.builtIn)
      .toList(growable: false);

  Playlist? playlistById(String id) {
    for (final playlist in playlists) {
      if (playlist.id == id) return playlist;
    }
    return null;
  }
}
