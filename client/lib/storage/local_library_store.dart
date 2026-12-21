import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:path_provider/path_provider.dart';

import '../api/origin_pool.dart';
import '../models/client_account.dart';
import '../models/music_source.dart';
import '../models/playlist.dart';
import '../models/song.dart';
import 'sqlite_database.dart';

const int _localLibrarySchemaVersion = 4;

/// SQLite 支持的本地歌单、五平台账号、主题偏好与歌曲元数据缓存存储。
class LocalLibraryStore {
  LocalLibraryStore._(this._database);

  final SqliteDatabase _database;
  bool _closed = false;

  /// 打开默认应用数据目录中的 SQLite 数据库。
  static Future<LocalLibraryStore> openDefault() async {
    final baseDirectory = await getApplicationSupportDirectory();
    final dataDirectory = Directory('${baseDirectory.path}/xiaoqi_music');
    await dataDirectory.create(recursive: true);
    return open('${dataDirectory.path}/library.sqlite3');
  }

  static LocalLibraryStore open(String databasePath) {
    if (databasePath != ':memory:') {
      final parent = Directory(File(databasePath).parent.path);
      parent.createSync(recursive: true);
    }
    final database = SqliteDatabase.open(databasePath);
    final store = LocalLibraryStore._(database);
    try {
      store._initializeSchema();
      return store;
    } on Object {
      database.dispose();
      rethrow;
    }
  }

  static LocalLibraryStore inMemory() => open(':memory:');

  void _initializeSchema() {
    final versionRows = _database.select('PRAGMA user_version;');
    final currentVersion = versionRows.isEmpty
        ? 0
        : _asInt(versionRows.first['user_version']);
    if (currentVersion > _localLibrarySchemaVersion) {
      throw StateError(
        '本地数据库版本 $currentVersion 高于当前客户端支持的 $_localLibrarySchemaVersion',
      );
    }
    final rebuild =
        currentVersion != _localLibrarySchemaVersion || !_hasCurrentSchema();
    _database.execute('PRAGMA foreign_keys = OFF;');
    try {
      _database.transaction(() {
        if (rebuild) _dropLibraryTables();
        _createCurrentSchema();
        _seedDefaults();
        _migrateRetiredServerSettings();
        _database.execute('PRAGMA user_version = $_localLibrarySchemaVersion;');
      });
    } finally {
      _database.execute('PRAGMA foreign_keys = ON;');
    }
  }

  bool _hasCurrentSchema() {
    return _tableExists('settings') &&
        _hasExactColumns('settings', const <String>{'key', 'value'}) &&
        _hasExactColumns('playlists', const <String>{
          'id',
          'name',
          'built_in',
          'sort_order',
          'playlist_type',
          'source',
          'account_id',
          'remote_id',
          'cover_url',
          'updated_at',
        }) &&
        _hasExactColumns('playlist_songs', const <String>{
          'playlist_id',
          'source',
          'song_id',
          'sort_order',
        }) &&
        _hasExactColumns('client_accounts', const <String>{
          'account_type',
          'account_id',
          'access_key',
          'nickname',
          'avatar_url',
          'updated_at',
        });
  }

  void _dropLibraryTables() {
    _database.execute('''
      DROP TABLE IF EXISTS playlist_songs;
      DROP TABLE IF EXISTS playlists;
      DROP TABLE IF EXISTS client_accounts;
      DROP TABLE IF EXISTS settings;
      DROP TABLE IF EXISTS song_metadata_cache;
    ''');
  }

  void _createCurrentSchema() {
    _database.execute('''
      CREATE TABLE IF NOT EXISTS playlists (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
        built_in INTEGER NOT NULL DEFAULT 0,
        sort_order INTEGER NOT NULL,
        playlist_type TEXT NOT NULL,
        source TEXT NOT NULL,
        account_id TEXT NOT NULL DEFAULT '',
        remote_id TEXT NOT NULL DEFAULT '',
        cover_url TEXT NOT NULL DEFAULT '',
        updated_at INTEGER NOT NULL DEFAULT 0
      );
      CREATE TABLE IF NOT EXISTS playlist_songs (
        playlist_id TEXT NOT NULL,
        source TEXT NOT NULL,
        song_id TEXT NOT NULL,
        sort_order INTEGER NOT NULL,
        PRIMARY KEY (playlist_id, source, song_id),
        FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE
      );
      CREATE INDEX IF NOT EXISTS idx_playlist_songs_order
      ON playlist_songs(playlist_id, sort_order);
      CREATE TABLE IF NOT EXISTS client_accounts (
        account_type TEXT NOT NULL,
        account_id TEXT NOT NULL,
        access_key TEXT,
        nickname TEXT NOT NULL DEFAULT '',
        avatar_url TEXT NOT NULL DEFAULT '',
        updated_at INTEGER NOT NULL,
        PRIMARY KEY(account_type, account_id)
      );
      CREATE TABLE IF NOT EXISTS settings (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS song_metadata_cache (
        media_key TEXT PRIMARY KEY,
        payload_json TEXT NOT NULL,
        updated_at INTEGER NOT NULL
      );
    ''');
  }

  void _seedDefaults() {
    _database.run(
      '''
      INSERT OR IGNORE INTO playlists(
        id, name, built_in, sort_order, playlist_type, source, account_id,
        remote_id, cover_url, updated_at
      ) VALUES (?, ?, 1, 0, 'local', 'mixed', '', '', '', 0);
    ''',
      <Object?>[recentlyPlayedPlaylistId, '最近播放'],
    );
    _database.execute('''
      INSERT OR IGNORE INTO settings(key, value) VALUES
        ('play_mode', 'sequential_loop'),
        ('volume', '0.8'),
        ('selected_source', 'qq'),
        ('active_account_qq', ''),
        ('active_account_netease', ''),
        ('active_account_kw', ''),
        ('active_account_kg', ''),
        ('active_account_mg', ''),
        ('active_account_qs', ''),
        ('preferred_quality_qq', 'flac'),
        ('preferred_quality_netease', 'flac'),
        ('preferred_quality_kw', 'flac'),
        ('preferred_quality_kg', 'flac'),
        ('preferred_quality_mg', 'flac'),
        ('preferred_quality_qs', 'flac'),
        ('suxin_theme', 'gemini'),
        ('suxin_appearance', 'dark'),
        ('neko_workshop_json', ''),
        ('custom_server_url', ''),
        ('origin_routing_mode', 'failover'),
        ('player_passcode', ''),
        ('lock_screen_lyrics', '1'),
        ('ios_live_activity_lyrics', '0'),
        ('desktop_lyrics_font_size', '21'),
        ('dsp_preset', '极光空间环绕');
    ''');
    // One-time upgrade migration from V1.3.3 (which seeded lock_screen_lyrics='0'):
    // turn lock-screen lyrics ON by default while honoring any future user toggle.
    final migratedRows = _database.select(
      "SELECT 1 FROM settings WHERE key = 'lock_screen_lyrics_default_v2' LIMIT 1;",
    );
    if (migratedRows.isEmpty) {
      _database.execute('''
        INSERT INTO settings(key, value) VALUES ('lock_screen_lyrics', '1')
        ON CONFLICT(key) DO UPDATE SET value = '1';
        INSERT OR IGNORE INTO settings(key, value)
        VALUES ('lock_screen_lyrics_default_v2', '1');
      ''');
    }
    // One-time upgrade migration: switch legacy default '320mp3' quality preference
    // to 'flac' lossless priority while preserving 'master' or future user selections.
    final flacMigrated = _database.select(
      "SELECT 1 FROM settings WHERE key = 'preferred_quality_flac_default_v1' LIMIT 1;",
    );
    if (flacMigrated.isEmpty) {
      _database.execute('''
        UPDATE settings SET value = 'flac'
        WHERE key IN (
          'preferred_quality_qq',
          'preferred_quality_netease',
          'preferred_quality_kw',
          'preferred_quality_kg',
          'preferred_quality_mg',
          'preferred_quality_qs'
        ) AND value = '320mp3';
        INSERT OR IGNORE INTO settings(key, value)
        VALUES ('preferred_quality_flac_default_v1', '1');
      ''');
    }
  }

  void _migrateRetiredServerSettings() {
    for (final key in const <String>[
      'custom_server_url',
      'server_origin',
      'server_base_url',
    ]) {
      final rows = _database.select(
        'SELECT value FROM settings WHERE key = ? LIMIT 1;',
        <Object?>[key],
      );
      if (rows.isEmpty) continue;
      final saved = rows.first['value']?.toString().trim() ?? '';
      if (saved.isEmpty) continue;
      if (OriginPool.isRetiredOrigin(saved)) {
        _database.run(
          'UPDATE settings SET value = ? WHERE key = ?;',
          <Object?>[defaultPrimaryMusicBaseUrl, key],
        );
      } else {
        final normalized = OriginPool.normalizeOrigin(saved);
        if (normalized != saved) {
          _database.run(
            'UPDATE settings SET value = ? WHERE key = ?;',
            <Object?>[normalized, key],
          );
        }
      }
    }
  }

  bool _tableExists(String table) {
    final rows = _database.select(
      "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1;",
      <Object?>[table],
    );
    return rows.isNotEmpty;
  }

  bool _hasExactColumns(String table, Set<String> expected) {
    final actual = _database
        .select('PRAGMA table_info($table);')
        .map((row) => row['name']?.toString() ?? '')
        .toSet();
    return actual.length == expected.length && actual.containsAll(expected);
  }

  /// 持久化歌曲元数据，支持五平台歌单离线显示标题/歌手/封面。
  void cacheSongs(Iterable<Song> songs) {
    _ensureOpen();
    final list = songs.toList(growable: false);
    if (list.isEmpty) return;
    final now = DateTime.now().millisecondsSinceEpoch;
    _database.transaction(() {
      for (final song in list) {
        if (song.name.trim().isEmpty) continue;
        _database.run(
          '''
          INSERT INTO song_metadata_cache(media_key, payload_json, updated_at)
          VALUES (?, ?, ?)
          ON CONFLICT(media_key) DO UPDATE SET
            payload_json = excluded.payload_json,
            updated_at = excluded.updated_at;
          ''',
          <Object?>[song.mediaKey, jsonEncode(song.toCacheJson()), now],
        );
      }
    });
  }

  /// 读取全部本地缓存的歌曲元数据。
  Map<String, Song> loadCachedSongs() {
    _ensureOpen();
    final map = <String, Song>{};
    if (!_tableExists('song_metadata_cache')) return map;
    for (final row in _database.select(
      'SELECT media_key, payload_json FROM song_metadata_cache;',
    )) {
      final raw = row['payload_json']?.toString() ?? '';
      if (raw.isEmpty) continue;
      try {
        final decoded = jsonDecode(raw);
        if (decoded is Map<String, dynamic>) {
          final song = Song.fromJson(decoded);
          map[song.mediaKey] = song;
        }
      } on Object {
        // Skip corrupt entry cleanly.
      }
    }
    return map;
  }

  /// 读取完整的歌单、五平台账号和偏好快照。
  LibrarySnapshot snapshot() {
    _ensureOpen();
    final playlistRows = _database.select('''
      SELECT id, name, built_in, playlist_type, source, account_id, remote_id,
             cover_url, updated_at
      FROM playlists
      ORDER BY sort_order ASC, id ASC;
    ''');
    final songRows = _database.select('''
      SELECT playlist_id, source, song_id
      FROM playlist_songs
      ORDER BY playlist_id ASC, sort_order ASC;
    ''');
    final songsByPlaylist = <String, List<PlaylistSongRef>>{};
    for (final row in songRows) {
      final playlistId = row['playlist_id']?.toString() ?? '';
      final rawId = row['song_id']?.toString().trim() ?? '';
      if (rawId.isEmpty) continue;
      try {
        final src = MusicSourceDetails.fromStorage(row['source']?.toString());
        songsByPlaylist
            .putIfAbsent(playlistId, () => <PlaylistSongRef>[])
            .add(
              PlaylistSongRef(
                source: src,
                songId: int.tryParse(rawId) ?? 0,
                rawSongId: rawId,
              ),
            );
      } on FormatException {
        continue;
      }
    }
    final playlists = <Playlist>[
      for (final row in playlistRows)
        Playlist(
          id: row['id']?.toString() ?? '',
          name: row['name']?.toString() ?? '',
          songs:
              songsByPlaylist[row['id']?.toString()] ??
              const <PlaylistSongRef>[],
          builtIn: _asInt(row['built_in']) == 1,
          source: PlaylistSourceDetails.fromStorage(
            row['playlist_type']?.toString(),
          ),
          musicSource: _playlistMusicSource(row['source']?.toString()),
          accountId: row['account_id']?.toString() ?? '',
          remoteId: row['remote_id']?.toString() ?? '',
          coverUrl: row['cover_url']?.toString() ?? '',
          updatedAt: _asInt(row['updated_at']) <= 0
              ? null
              : DateTime.fromMillisecondsSinceEpoch(_asInt(row['updated_at'])),
        ),
    ];
    final settings = <String, String>{
      for (final row in _database.select('SELECT key, value FROM settings;'))
        row['key']?.toString() ?? '': row['value']?.toString() ?? '',
    };
    final clientAccounts = <ClientAccountSession>[];
    for (final row in _database.select('''
      SELECT account_type, account_id, access_key, nickname, avatar_url, updated_at
      FROM client_accounts
      ORDER BY account_type ASC, updated_at DESC, account_id ASC;
    ''')) {
      try {
        clientAccounts.add(_clientAccountFromRow(row));
      } on FormatException {
        continue;
      }
    }
    MusicSource selectedSource;
    try {
      selectedSource = MusicSourceDetails.fromStorage(
        settings['selected_source'],
      );
    } on FormatException {
      selectedSource = MusicSource.qq;
    }

    final accountsBySource = <MusicSource, ClientAccountSession?>{
      for (final src in MusicSource.values)
        src: _activeAccountFor(
          clientAccounts,
          src,
          settings[_activeAccountSettingKey(src)] ?? '',
        ),
    };
    final qualitiesBySource = <MusicSource, String>{
      for (final src in MusicSource.values)
        src: settings['preferred_quality_${src.storageValue}'] ?? 'flac',
    };

    return LibrarySnapshot(
      playlists: playlists,
      playMode: PlayModeDetails.fromStorage(settings['play_mode']),
      volume: _asDouble(settings['volume'], fallback: 0.8).clamp(0, 1),
      selectedSource: selectedSource,
      preferredQualityQq: qualitiesBySource[MusicSource.qq] ?? 'flac',
      preferredQualityNetease:
          qualitiesBySource[MusicSource.netease] ?? 'flac',
      clientAccounts: clientAccounts,
      qqAccount: accountsBySource[MusicSource.qq],
      neteaseAccount: accountsBySource[MusicSource.netease],
      accountsBySource: accountsBySource,
      preferredQualities: qualitiesBySource,
      customServerUrl: settings['custom_server_url'] ?? '',
      routingMode: OriginRoutingMode.fromId(settings['origin_routing_mode']),
      themeId: settings['suxin_theme'] ?? 'gemini',
      appearanceId: settings['suxin_appearance'] ?? 'dark',
    );
  }

  /// 创建用户歌单并返回新歌单。
  Playlist createPlaylist(String name) {
    _ensureOpen();
    final normalizedName = name.trim();
    if (normalizedName.isEmpty) throw const FormatException('歌单名称不能为空');
    if (normalizedName.length > 60) {
      throw const FormatException('歌单名称不能超过 60 个字符');
    }
    final existing = _database.select(
      "SELECT 1 FROM playlists WHERE playlist_type = 'local' AND built_in = 0 AND lower(name) = lower(?) LIMIT 1;",
      <Object?>[normalizedName],
    );
    if (existing.isNotEmpty) throw const FormatException('已经存在同名歌单');
    final id =
        'playlist_${DateTime.now().microsecondsSinceEpoch}_${Random.secure().nextInt(1 << 31)}';
    final nextOrder = _database
        .select(
          'SELECT COALESCE(MAX(sort_order), 0) + 1 AS value FROM playlists;',
        )
        .first['value'];
    _database.run(
      '''
      INSERT INTO playlists(
        id, name, built_in, sort_order, playlist_type, source, account_id,
        remote_id, cover_url, updated_at
      ) VALUES (?, ?, 0, ?, 'local', 'mixed', '', '', '', ?);
      ''',
      <Object?>[
        id,
        normalizedName,
        _asInt(nextOrder),
        DateTime.now().millisecondsSinceEpoch,
      ],
    );
    return Playlist(
      id: id,
      name: normalizedName,
      songs: const <PlaylistSongRef>[],
      builtIn: false,
    );
  }

  /// 创建不重名的本地歌单并批量写入歌曲（用于公开链接 / 酷狗码 / 远端歌单导入）。
  Playlist createImportedPlaylist(String baseName, List<Song> songs) {
    _ensureOpen();
    var candidate = baseName.trim().isEmpty ? '导入歌单' : baseName.trim();
    if (candidate.length > 52) candidate = candidate.substring(0, 52);
    var suffix = 2;
    while (_database
        .select(
          "SELECT 1 FROM playlists WHERE playlist_type = 'local' AND built_in = 0 AND lower(name) = lower(?) LIMIT 1;",
          <Object?>[candidate],
        )
        .isNotEmpty) {
      candidate = '${baseName.trim()} ($suffix)';
      suffix++;
    }
    final created = createPlaylist(candidate);
    cacheSongs(songs);
    for (final song in songs) {
      addSongTrackToPlaylist(created.id, song.source, song.trackId);
    }
    return snapshot().playlistById(created.id) ?? created;
  }

  void renamePlaylist(String playlistId, String name) {
    _ensureOpen();
    _requireCustomPlaylist(playlistId);
    final normalizedName = name.trim();
    if (normalizedName.isEmpty) throw const FormatException('歌单名称不能为空');
    if (normalizedName.length > 60) {
      throw const FormatException('歌单名称不能超过 60 个字符');
    }
    final duplicate = _database.select(
      "SELECT 1 FROM playlists WHERE playlist_type = 'local' AND built_in = 0 AND id <> ? AND lower(name) = lower(?) LIMIT 1;",
      <Object?>[playlistId, normalizedName],
    );
    if (duplicate.isNotEmpty) throw const FormatException('已经存在同名歌单');
    _database.run('UPDATE playlists SET name = ? WHERE id = ?;', <Object?>[
      normalizedName,
      playlistId,
    ]);
  }

  void deletePlaylist(String playlistId) {
    _ensureOpen();
    _requireCustomPlaylist(playlistId);
    _database.run('DELETE FROM playlists WHERE id = ?;', <Object?>[playlistId]);
  }

  bool addSongToPlaylist(String playlistId, MusicSource source, int songId) {
    if (songId <= 0) throw const FormatException('歌曲 ID 必须为正整数');
    return addSongTrackToPlaylist(playlistId, source, songId.toString());
  }

  /// 按字符串 trackId 添加歌曲（支持 QQ/网易云/酷我/酷狗/咪咕）。
  bool addSongTrackToPlaylist(
    String playlistId,
    MusicSource source,
    String rawSongId,
  ) {
    _ensureOpen();
    _requireCustomPlaylist(playlistId);
    final idStr = rawSongId.trim();
    if (idStr.isEmpty) throw const FormatException('歌曲 ID 不能为空');
    return _database.transaction(() {
      final existing = _database.select(
        'SELECT 1 FROM playlist_songs WHERE playlist_id = ? AND source = ? AND song_id = ? LIMIT 1;',
        <Object?>[playlistId, source.storageValue, idStr],
      );
      if (existing.isNotEmpty) return false;
      final nextOrder = _database
          .select(
            'SELECT COALESCE(MAX(sort_order), -1) + 1 AS value FROM playlist_songs WHERE playlist_id = ?;',
            <Object?>[playlistId],
          )
          .first['value'];
      _database.run(
        'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
        <Object?>[playlistId, source.storageValue, idStr, _asInt(nextOrder)],
      );
      return true;
    });
  }

  bool removeSongFromPlaylist(
    String playlistId,
    MusicSource source,
    int songId, {
    String? rawSongId,
  }) {
    _ensureOpen();
    _requireLocalPlaylist(playlistId);
    final idStr = (rawSongId != null && rawSongId.trim().isNotEmpty)
        ? rawSongId.trim()
        : songId.toString();
    return _database.transaction(() {
      final row = _database.select(
        'SELECT sort_order FROM playlist_songs WHERE playlist_id = ? AND source = ? AND song_id = ? LIMIT 1;',
        <Object?>[playlistId, source.storageValue, idStr],
      );
      if (row.isEmpty) return false;
      final removedOrder = _asInt(row.first['sort_order']);
      _database.run(
        'DELETE FROM playlist_songs WHERE playlist_id = ? AND source = ? AND song_id = ?;',
        <Object?>[playlistId, source.storageValue, idStr],
      );
      _database.run(
        'UPDATE playlist_songs SET sort_order = sort_order - 1 WHERE playlist_id = ? AND sort_order > ?;',
        <Object?>[playlistId, removedOrder],
      );
      return true;
    });
  }

  void reorderSongs(String playlistId, List<PlaylistSongRef> orderedSongs) {
    _ensureOpen();
    _requireCustomPlaylist(playlistId);
    final orderedKeys = orderedSongs.map((song) => song.mediaKey).toList();
    if (orderedKeys.toSet().length != orderedKeys.length) {
      throw const FormatException('歌单顺序中存在重复歌曲');
    }
    _database.transaction(() {
      final currentKeys = _database
          .select(
            'SELECT source, song_id FROM playlist_songs WHERE playlist_id = ? ORDER BY sort_order ASC;',
            <Object?>[playlistId],
          )
          .map(_playlistSongRefFromRow)
          .map((song) => song.mediaKey)
          .toSet();
      if (currentKeys.length != orderedKeys.length ||
          !currentKeys.containsAll(orderedKeys)) {
        throw const FormatException('歌单内容已经变化，请刷新后重试');
      }
      _database.run(
        'DELETE FROM playlist_songs WHERE playlist_id = ?;',
        <Object?>[playlistId],
      );
      for (var index = 0; index < orderedSongs.length; index++) {
        final song = orderedSongs[index];
        _database.run(
          'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
          <Object?>[
            playlistId,
            song.source.storageValue,
            song.effectiveSongId,
            index,
          ],
        );
      }
    });
  }

  void replaceRemotePlaylists(
    MusicSource source,
    String accountId,
    List<RemotePlaylistSnapshot> playlists,
  ) {
    _ensureOpen();
    final normalizedAccountID = accountId.trim();
    if (normalizedAccountID.isEmpty) {
      throw const FormatException('远程歌单账号 ID 不能为空');
    }
    final now = DateTime.now().millisecondsSinceEpoch;
    final seenRemoteIds = <String>{};
    _database.transaction(() {
      _database.run(
        "DELETE FROM playlists WHERE playlist_type = 'remote' AND source = ? AND account_id = ?;",
        <Object?>[source.storageValue, normalizedAccountID],
      );
      for (var index = 0; index < playlists.length; index++) {
        final playlist = playlists[index];
        final remoteId = playlist.id.trim();
        if (remoteId.isEmpty || !seenRemoteIds.add(remoteId)) continue;
        final name = playlist.name.trim().isEmpty
            ? '未命名歌单'
            : playlist.name.trim();
        final playlistId = remotePlaylistStorageId(
          normalizedAccountID,
          remoteId,
          source: source,
        );
        _database.run(
          '''
          INSERT INTO playlists(
            id, name, built_in, sort_order, playlist_type, source, account_id,
            remote_id, cover_url, updated_at
          ) VALUES (?, ?, 0, ?, 'remote', ?, ?, ?, ?, ?);
          ''',
          <Object?>[
            playlistId,
            name,
            index,
            source.storageValue,
            normalizedAccountID,
            remoteId,
            playlist.coverUrl.trim(),
            now,
          ],
        );
        final seenIds = <String>{};
        var songOrder = 0;
        final effectiveTrackIds = playlist.rawTrackIds.isNotEmpty
            ? playlist.rawTrackIds
            : playlist.trackIds
                  .where((id) => id > 0)
                  .map((id) => id.toString())
                  .toList(growable: false);
        for (final sid in effectiveTrackIds) {
          final clean = sid.trim();
          if (clean.isEmpty || !seenIds.add(clean)) continue;
          _database.run(
            'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
            <Object?>[playlistId, source.storageValue, clean, songOrder++],
          );
        }
      }
    });
  }

  /// 更新单个远程歌单的歌曲列表（用于酷我 / 酷狗 / 咪咕按需拉取曲目后写回本地缓存）。
  void replaceRemotePlaylistSongs(
    String playlistId,
    MusicSource source,
    List<Song> songs,
  ) {
    _ensureOpen();
    cacheSongs(songs);
    _database.transaction(() {
      _database.run(
        'DELETE FROM playlist_songs WHERE playlist_id = ?;',
        <Object?>[playlistId],
      );
      final seen = <String>{};
      var order = 0;
      for (final song in songs) {
        if (!seen.add(song.trackId)) continue;
        _database.run(
          'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
          <Object?>[playlistId, source.storageValue, song.trackId, order++],
        );
      }
    });
  }

  int importPlaylistSongs({
    required String sourcePlaylistId,
    required String targetPlaylistId,
  }) {
    _ensureOpen();
    _requireRemotePlaylist(sourcePlaylistId);
    _requireCustomPlaylist(targetPlaylistId);
    return _database.transaction(() {
      final sourceRows = _database.select(
        'SELECT source, song_id FROM playlist_songs WHERE playlist_id = ? ORDER BY sort_order ASC;',
        <Object?>[sourcePlaylistId],
      );
      final existing = _database
          .select(
            'SELECT source, song_id FROM playlist_songs WHERE playlist_id = ?;',
            <Object?>[targetPlaylistId],
          )
          .map(_playlistSongRefFromRow)
          .map((song) => song.mediaKey)
          .toSet();
      var nextOrder = _asInt(
        _database
            .select(
              'SELECT COALESCE(MAX(sort_order), -1) + 1 AS value FROM playlist_songs WHERE playlist_id = ?;',
              <Object?>[targetPlaylistId],
            )
            .first['value'],
      );
      var added = 0;
      for (final row in sourceRows) {
        final song = _playlistSongRefFromRow(row);
        if (song.effectiveSongId.isEmpty || !existing.add(song.mediaKey)) {
          continue;
        }
        _database.run(
          'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
          <Object?>[
            targetPlaylistId,
            song.source.storageValue,
            song.effectiveSongId,
            nextOrder++,
          ],
        );
        added++;
      }
      return added;
    });
  }

  void touchRecentlyPlayed(
    MusicSource source,
    int songId, {
    String? rawSongId,
  }) {
    _ensureOpen();
    final idStr = (rawSongId != null && rawSongId.trim().isNotEmpty)
        ? rawSongId.trim()
        : songId.toString();
    if (idStr.isEmpty || idStr == '0') return;
    _database.transaction(() {
      _database.run(
        'DELETE FROM playlist_songs WHERE playlist_id = ? AND source = ? AND song_id = ?;',
        <Object?>[recentlyPlayedPlaylistId, source.storageValue, idStr],
      );
      final nextOrder = _database
          .select(
            'SELECT COALESCE(MAX(sort_order), -1) + 1 AS value FROM playlist_songs WHERE playlist_id = ?;',
            <Object?>[recentlyPlayedPlaylistId],
          )
          .first['value'];
      _database.run(
        'INSERT INTO playlist_songs(playlist_id, source, song_id, sort_order) VALUES (?, ?, ?, ?);',
        <Object?>[
          recentlyPlayedPlaylistId,
          source.storageValue,
          idStr,
          _asInt(nextOrder),
        ],
      );
    });
  }

  void setPlayMode(PlayMode mode) => _setSetting('play_mode', mode.storageValue);
  void setVolume(double volume) =>
      _setSetting('volume', volume.clamp(0, 1).toStringAsFixed(4));
  void setPreferredQuality(String quality, MusicSource source) {
    final value = quality.trim();
    if (value.isEmpty) throw const FormatException('音质标识不能为空');
    _setSetting('preferred_quality_${source.storageValue}', value);
  }

  void setSelectedSource(MusicSource source) =>
      _setSetting('selected_source', source.storageValue);

  String get nekoWorkshopJson => readSetting('neko_workshop_json').trim();
  void setNekoWorkshopJson(String raw) =>
      _setSetting('neko_workshop_json', raw.trim());

  void setThemePreference({String? themeId, String? appearanceId}) {
    if (themeId != null && themeId.trim().isNotEmpty) {
      _setSetting('suxin_theme', themeId.trim());
    }
    if (appearanceId != null && appearanceId.trim().isNotEmpty) {
      _setSetting('suxin_appearance', appearanceId.trim());
    }
  }

  void setCustomServerUrl(String url) =>
      _setSetting('custom_server_url', url.trim());

  String get remoteRoutingConfigJson =>
      readSetting('remote_routing_config_json').trim();
  void setRemoteRoutingConfigJson(String json) =>
      _setSetting('remote_routing_config_json', json.trim());

  bool get manualRoutingOverride =>
      readSetting('manual_routing_override') == '1';
  void setManualRoutingOverride(bool enabled) =>
      _setSetting('manual_routing_override', enabled ? '1' : '0');

  OriginRoutingMode get routingMode =>
      OriginRoutingMode.fromId(readSetting('origin_routing_mode'));
  void setRoutingMode(OriginRoutingMode mode) =>
      _setSetting('origin_routing_mode', mode.id);

  bool get lockScreenLyricsEnabled => readSetting('lock_screen_lyrics') != '0';
  void setLockScreenLyricsEnabled(bool enabled) =>
      _setSetting('lock_screen_lyrics', enabled ? '1' : '0');

  bool get iosLiveActivityEnabled =>
      readSetting('ios_live_activity_lyrics') == '1';
  void setIosLiveActivityEnabled(bool enabled) =>
      _setSetting('ios_live_activity_lyrics', enabled ? '1' : '0');

  double get desktopLyricsFontSize =>
      _asDouble(readSetting('desktop_lyrics_font_size'), fallback: 21.0)
          .clamp(16.0, 28.0);
  void setDesktopLyricsFontSize(double size) =>
      _setSetting('desktop_lyrics_font_size', size.clamp(16.0, 28.0).toStringAsFixed(0));

  String get dspPreset {
    final v = readSetting('dsp_preset').trim();
    return v.isEmpty ? '极光空间环绕' : v;
  }
  void setDspPreset(String preset) => _setSetting('dsp_preset', preset.trim());

  String get memberToken => readSetting('member_token').trim();
  void setMemberToken(String token) =>
      _setSetting('member_token', token.trim());

  String get memberProfileJson => readSetting('member_profile_json').trim();
  void setMemberProfileJson(String raw) =>
      _setSetting('member_profile_json', raw.trim());

  String get playerPasscode => readSetting('player_passcode').trim();
  void setPlayerPasscode(String code) =>
      _setSetting('player_passcode', code.trim());

  String readSetting(String key) {
    _ensureOpen();
    final rows = _database.select(
      'SELECT value FROM settings WHERE key = ? LIMIT 1;',
      <Object?>[key],
    );
    return rows.isEmpty ? '' : rows.first['value']?.toString() ?? '';
  }

  void saveSetting(String key, String value) {
    _ensureOpen();
    final normalizedKey = key.trim();
    if (normalizedKey.isEmpty) throw const FormatException('设置键不能为空');
    _setSetting(normalizedKey, value);
  }

  void saveClientAccountSession(ClientAccountSession session) {
    _ensureOpen();
    final accountID = session.accountId.trim();
    final accessKey = session.accessKey?.trim() ?? '';
    if (accountID.isEmpty || accessKey.isEmpty) {
      throw const FormatException('客户端授权身份不完整');
    }
    _database.transaction(() {
      _upsertClientAccount(
        session.copyWith(accountId: accountID, accessKey: accessKey),
      );
      _setSetting(_activeAccountSettingKey(session.source), accountID);
      _setSetting('selected_source', session.source.storageValue);
    });
  }

  ClientAccountSession activateClientAccount(
    MusicSource source,
    String accountId,
  ) {
    _ensureOpen();
    final normalized = accountId.trim();
    final rows = _database.select(
      '''
      SELECT account_type, account_id, access_key, nickname, avatar_url, updated_at
      FROM client_accounts
      WHERE account_type = ? AND account_id = ?
      LIMIT 1;
      ''',
      <Object?>[source.storageValue, normalized],
    );
    if (rows.isEmpty) throw StateError('本地账号不存在');
    final account = _clientAccountFromRow(rows.first);
    if (!account.canSwitch) throw StateError('该账号授权已过期，无法切换');
    final now = DateTime.now().millisecondsSinceEpoch;
    _database.transaction(() {
      _database.run(
        'UPDATE client_accounts SET updated_at = ? WHERE account_type = ? AND account_id = ?;',
        <Object?>[now, source.storageValue, normalized],
      );
      _setSetting(_activeAccountSettingKey(source), normalized);
      _setSetting('selected_source', source.storageValue);
    });
    return account.copyWith(
      updatedAt: DateTime.fromMillisecondsSinceEpoch(now),
    );
  }

  void clearClientAccountAccessKey(MusicSource source, String accountId) {
    _ensureOpen();
    final normalized = accountId.trim();
    if (normalized.isEmpty) return;
    _database.transaction(() {
      _database.run(
        'UPDATE client_accounts SET access_key = NULL, updated_at = ? WHERE account_type = ? AND account_id = ?;',
        <Object?>[
          DateTime.now().millisecondsSinceEpoch,
          source.storageValue,
          normalized,
        ],
      );
      if (_activeAccountID(source) == normalized) {
        _selectFallbackActiveAccount(source, excludeAccountID: normalized);
      }
    });
  }

  bool deleteClientAccount(MusicSource source, String accountId) {
    _ensureOpen();
    final normalized = accountId.trim();
    if (normalized.isEmpty) return false;
    return _database.transaction(() {
      final rows = _database.select(
        'SELECT 1 FROM client_accounts WHERE account_type = ? AND account_id = ? LIMIT 1;',
        <Object?>[source.storageValue, normalized],
      );
      if (rows.isEmpty) return false;
      _database.run(
        'DELETE FROM client_accounts WHERE account_type = ? AND account_id = ?;',
        <Object?>[source.storageValue, normalized],
      );
      if (_activeAccountID(source) == normalized) {
        _selectFallbackActiveAccount(source, excludeAccountID: normalized);
      }
      return true;
    });
  }

  void clearClientAccountSession(MusicSource source) {
    _ensureOpen();
    _database.run('DELETE FROM settings WHERE key = ?;', <Object?>[
      _activeAccountSettingKey(source),
    ]);
  }

  void _upsertClientAccount(ClientAccountSession account) {
    final now = DateTime.now().millisecondsSinceEpoch;
    _database.run(
      '''
      INSERT INTO client_accounts(
        account_type, account_id, access_key, nickname, avatar_url, updated_at
      )
      VALUES (?, ?, ?, ?, ?, ?)
      ON CONFLICT(account_type, account_id) DO UPDATE SET
        access_key = CASE
          WHEN excluded.access_key IS NOT NULL AND trim(excluded.access_key) <> ''
            THEN excluded.access_key
          ELSE client_accounts.access_key
        END,
        nickname = CASE
          WHEN excluded.nickname <> '' THEN excluded.nickname
          ELSE client_accounts.nickname
        END,
        avatar_url = CASE
          WHEN excluded.avatar_url <> '' THEN excluded.avatar_url
          ELSE client_accounts.avatar_url
        END,
        updated_at = excluded.updated_at;
      ''',
      <Object?>[
        account.source.storageValue,
        account.accountId.trim(),
        account.accessKey?.trim(),
        account.nickname.trim(),
        account.avatarUrl.trim(),
        now,
      ],
    );
  }

  String _activeAccountID(MusicSource source) {
    final rows = _database.select(
      'SELECT value FROM settings WHERE key = ? LIMIT 1;',
      <Object?>[_activeAccountSettingKey(source)],
    );
    return rows.isEmpty ? '' : rows.first['value']?.toString().trim() ?? '';
  }

  void _selectFallbackActiveAccount(
    MusicSource source, {
    required String excludeAccountID,
  }) {
    final rows = _database.select(
      '''
      SELECT account_id FROM client_accounts
      WHERE account_type = ? AND account_id <> ?
        AND access_key IS NOT NULL AND trim(access_key) <> ''
      ORDER BY updated_at DESC, account_id ASC
      LIMIT 1;
      ''',
      <Object?>[source.storageValue, excludeAccountID],
    );
    if (rows.isEmpty) {
      _database.run('DELETE FROM settings WHERE key = ?;', <Object?>[
        _activeAccountSettingKey(source),
      ]);
      return;
    }
    _setSetting(
      _activeAccountSettingKey(source),
      rows.first['account_id']?.toString() ?? '',
    );
  }

  ClientAccountSession _clientAccountFromRow(Map<String, Object?> row) {
    final rawAccessKey = row['access_key']?.toString().trim() ?? '';
    final updatedAt = _asInt(row['updated_at']);
    return ClientAccountSession(
      accountId: row['account_id']?.toString() ?? '',
      source: MusicSourceDetails.fromStorage(row['account_type']?.toString()),
      accessKey: rawAccessKey.isEmpty ? null : rawAccessKey,
      nickname: row['nickname']?.toString() ?? '',
      avatarUrl: row['avatar_url']?.toString() ?? '',
      updatedAt: updatedAt <= 0
          ? null
          : DateTime.fromMillisecondsSinceEpoch(updatedAt),
    );
  }

  ClientAccountSession? _activeAccountFor(
    List<ClientAccountSession> accounts,
    MusicSource source,
    String activeAccountID,
  ) {
    final normalized = activeAccountID.trim();
    if (normalized.isEmpty) return null;
    for (final account in accounts) {
      if (account.source == source && account.accountId == normalized) {
        return account;
      }
    }
    return null;
  }

  MusicSource? _playlistMusicSource(String? raw) {
    if (raw == null || raw.trim().isEmpty || raw.trim() == 'mixed') return null;
    try {
      return MusicSourceDetails.fromStorage(raw);
    } on FormatException {
      return null;
    }
  }

  PlaylistSongRef _playlistSongRefFromRow(Map<String, Object?> row) {
    final rawId = row['song_id']?.toString().trim() ?? '';
    return PlaylistSongRef(
      source: MusicSourceDetails.fromStorage(row['source']?.toString()),
      songId: int.tryParse(rawId) ?? 0,
      rawSongId: rawId,
    );
  }

  String _activeAccountSettingKey(MusicSource source) =>
      'active_account_${source.storageValue}';

  void _setSetting(String key, String value) {
    _ensureOpen();
    _database.run(
      'INSERT INTO settings(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value;',
      <Object?>[key, value],
    );
  }

  void _requireCustomPlaylist(String playlistId) {
    final rows = _database.select(
      'SELECT built_in, playlist_type FROM playlists WHERE id = ? LIMIT 1;',
      <Object?>[playlistId],
    );
    if (rows.isEmpty) throw StateError('歌单不存在');
    if (_asInt(rows.first['built_in']) == 1) {
      throw StateError('内置歌单不支持该操作');
    }
    if (PlaylistSourceDetails.fromStorage(
          rows.first['playlist_type']?.toString(),
        ) !=
        PlaylistSource.local) {
      throw StateError('远程歌单不支持该操作');
    }
  }

  void _requireLocalPlaylist(String playlistId) {
    final rows = _database.select(
      'SELECT playlist_type FROM playlists WHERE id = ? LIMIT 1;',
      <Object?>[playlistId],
    );
    if (rows.isEmpty) throw StateError('歌单不存在');
    if (PlaylistSourceDetails.fromStorage(
          rows.first['playlist_type']?.toString(),
        ) !=
        PlaylistSource.local) {
      throw StateError('远程歌单只能添加到本地歌单');
    }
  }

  void _requireRemotePlaylist(String playlistId) {
    final rows = _database.select(
      'SELECT playlist_type FROM playlists WHERE id = ? LIMIT 1;',
      <Object?>[playlistId],
    );
    if (rows.isEmpty) throw StateError('歌单不存在');
    if (PlaylistSourceDetails.fromStorage(
          rows.first['playlist_type']?.toString(),
        ) !=
        PlaylistSource.remote) {
      throw StateError('源歌单必须是远程歌单');
    }
  }

  void _ensureOpen() {
    if (_closed) throw StateError('本地音乐库已经关闭');
  }

  void close() {
    if (_closed) return;
    _closed = true;
    _database.dispose();
  }
}

int _asInt(Object? value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  return int.tryParse(value?.toString() ?? '') ?? 0;
}

double _asDouble(Object? value, {required double fallback}) {
  if (value is num) return value.toDouble();
  return double.tryParse(value?.toString() ?? '') ?? fallback;
}
