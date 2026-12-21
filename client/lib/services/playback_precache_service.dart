import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart' show debugPrint;
import 'package:path_provider/path_provider.dart';

import '../api/music_api.dart';
import '../models/lyric.dart';
import '../models/music_source.dart';
import '../models/playback.dart';
import '../models/song.dart';
import '../platform/app_platform.dart';

class _PreResolvedEntry {
  const _PreResolvedEntry({required this.result, required this.expiresAt});
  final PlaybackResult result;
  final DateTime expiresAt;
}

class _PrecacheTarget {
  const _PrecacheTarget({required this.song, required this.quality});
  final Song song;
  final String quality;
}

/// 跨端「边听边预缓存」本地音频与歌词缓存引擎（Android / iOS / 桌面通用）。
///
/// 核心保障（对齐 V1.3.7 ~ V1.3.9）：
/// 1. 起播 12 秒后才启动后台预缓存，且仅在当前歌曲缓冲充足（领先 ≥45 秒或已全量缓冲）时下载；
/// 2. 在播缓冲变薄时立即中断当前下载连接让出全部带宽，避免锁屏卡顿；
/// 3. 单文件上限 20 MB，Content-Length 或流式累计超限时**立即强制断开 Socket**，
///    绝不在后台白白拉取 70 MB+ 超大无损文件后丢弃；
/// 4. 串行预缓存后续最多 3 首歌曲音频 + 歌词至受限临时目录（总容量上限 120 MB，LRU 淘汰），
///    并支持 18 秒提前预解析下一曲直链（即使超大无损不落盘也可秒级起播）；
/// 5. 失败曲目自动冷却 3 分钟，杜绝后台死循环刷接口。
class PlaybackPrecacheService {
  PlaybackPrecacheService({
    required MusicApi api,
    required bool Function() isActiveBufferHealthy,
    Future<Directory> Function()? cacheDirectoryProvider,
    this.startDelay = const Duration(seconds: 12),
    this.maxSingleFileBytes = 45 * 1024 * 1024,
    this.maxTotalCacheBytes = 180 * 1024 * 1024,
    this.maxAheadSongs = 3,
    this.failureCooldown = const Duration(minutes: 3),
    this.preResolveTtl = const Duration(minutes: 4),
    this.bufferPollInterval = const Duration(seconds: 3),
  }) : _musicApi = api,
       _bufferHealthyCheck = isActiveBufferHealthy,
       _cacheDirectoryProvider =
           cacheDirectoryProvider ?? _defaultCacheDirectory;

  static Future<Directory> _defaultCacheDirectory() async {
    final tmp = await getTemporaryDirectory();
    return Directory('${tmp.path}${Platform.pathSeparator}suxin_precache');
  }

  static const int _minValidAudioBytes = 16 * 1024;
  static const int _flushIntervalBytes = 256 * 1024;
  static const int _maxMemoryLyrics = 64;

  final MusicApi _musicApi;
  final bool Function() _bufferHealthyCheck;
  final Future<Directory> Function() _cacheDirectoryProvider;
  final Duration startDelay;
  final int maxSingleFileBytes;
  final int maxTotalCacheBytes;
  final int maxAheadSongs;
  final Duration failureCooldown;
  final Duration preResolveTtl;
  final Duration bufferPollInterval;

  Directory? _rootDir;
  Directory? _audioDir;
  Directory? _lyricsDir;
  Future<bool>? _initFuture;

  final Map<String, File> _audioIndex = <String, File>{};
  final Map<String, LyricData> _lyricMemory = <String, LyricData>{};
  final Map<String, _PreResolvedEntry> _preResolved =
      <String, _PreResolvedEntry>{};
  final Map<String, DateTime> _cooldownUntil = <String, DateTime>{};
  final Set<String> _inFlightPreResolve = <String>{};

  Timer? _startTimer;
  int _generation = 0;
  Future<void>? _activeQueueFuture;
  bool _disposed = false;
  HttpClient? _activeHttpClient;
  List<_PrecacheTarget> _pendingTargets = const <_PrecacheTarget>[];

  /// 预热磁盘缓存目录索引，使冷启动后可直接命中已缓存音频。
  Future<void> warmIndex() async {
    await _ensureDirs();
  }

  Future<bool> _ensureDirs() => _initFuture ??= _initDirsOnce();

  Future<bool> _initDirsOnce() async {
    try {
      final root = await _cacheDirectoryProvider();
      final audio = Directory('${root.path}${Platform.pathSeparator}audio');
      final lyrics = Directory('${root.path}${Platform.pathSeparator}lyrics');
      await audio.create(recursive: true);
      await lyrics.create(recursive: true);
      _rootDir = root;
      _audioDir = audio;
      _lyricsDir = lyrics;
      // Clean leftover .part files and index existing valid cached audio files.
      await for (final entity in audio.list(followLinks: false)) {
        if (entity is! File) continue;
        final name = entity.uri.pathSegments.isEmpty
            ? ''
            : entity.uri.pathSegments.last;
        if (name.endsWith('.part')) {
          unawaited(entity.delete().catchError((Object _) => entity));
          continue;
        }
        final dot = name.lastIndexOf('.');
        final key = dot > 0 ? name.substring(0, dot) : name;
        final stat = await entity.stat();
        if (stat.size >= _minValidAudioBytes) {
          _audioIndex[key] = entity;
        } else {
          unawaited(entity.delete().catchError((Object _) => entity));
        }
      }
      return true;
    } on Object catch (err) {
      debugPrint('PlaybackPrecacheService init skipped: $err');
      return false;
    }
  }

  static String _safeKey(Song song, [String quality = '']) {
    final raw = quality.isEmpty
        ? song.mediaKey
        : '${song.mediaKey}_${quality.trim().toLowerCase()}';
    return raw.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
  }

  static String _extensionFor(String url, String quality) {
    final path = (Uri.tryParse(url)?.path ?? '').toLowerCase();
    for (final ext in const <String>['.flac', '.m4a', '.mp3', '.ogg', '.aac']) {
      if (path.endsWith(ext)) return ext;
    }
    final q = quality.toLowerCase();
    if (q.contains('flac') || q.contains('master')) return '.flac';
    if (q.contains('aac') || q.contains('m4a')) return '.m4a';
    return '.mp3';
  }

  /// 查询本地是否已缓存指定曲目音频文件（命中后可零网络秒播）。
  File? getCachedAudioFile(Song song, String quality) {
    final exactKey = _safeKey(song, quality);
    final exact = _audioIndex[exactKey];
    if (exact != null &&
        exact.existsSync() &&
        exact.lengthSync() >= _minValidAudioBytes) {
      return exact;
    }
    // Also accept any quality already cached for this track so offline switches work.
    final prefix = '${_safeKey(song)}_';
    for (final entry in _audioIndex.entries) {
      if (entry.key.startsWith(prefix) &&
          entry.value.existsSync() &&
          entry.value.lengthSync() >= _minValidAudioBytes) {
        return entry.value;
      }
    }
    return null;
  }

  /// 同步获取内存缓存的歌词（零延迟；自动忽略空歌词）。
  LyricData? getCachedLyricMemory(Song song) {
    final mem = _lyricMemory[_safeKey(song)];
    return (mem != null && mem.hasContent) ? mem : null;
  }

  /// 同步获取内存或已就绪磁盘目录中的缓存歌词（绝不阻塞在路径初始化或异步 I/O 上；自动忽略空歌词）。
  LyricData? getCachedLyricSync(Song song) {
    final key = _safeKey(song);
    final mem = _lyricMemory[key];
    if (mem != null) {
      if (mem.hasContent) return mem;
      _lyricMemory.remove(key);
    }
    final dir = _lyricsDir;
    if (dir == null) return null;
    final file = File('${dir.path}${Platform.pathSeparator}$key.json');
    try {
      if (!file.existsSync()) return null;
      final raw = file.readAsStringSync();
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        final lyric = LyricData.fromJson(decoded);
        if (!lyric.hasContent) {
          return null;
        }
        _putLyricMemory(key, lyric);
        return lyric;
      }
    } on Object {
      // Ignore corrupt cache entry.
    }
    return null;
  }

  /// 异步获取内存或磁盘缓存的歌词（锁屏离线切歌可立即展示歌词；自动忽略并清理历史空歌词文件）。
  Future<LyricData?> getCachedLyric(Song song) async {
    final key = _safeKey(song);
    final mem = _lyricMemory[key];
    if (mem != null) {
      if (mem.hasContent) return mem;
      _lyricMemory.remove(key);
    }
    if (!await _ensureDirs()) return null;
    final dir = _lyricsDir;
    if (dir == null) return null;
    final file = File('${dir.path}${Platform.pathSeparator}$key.json');
    if (!await file.exists()) return null;
    try {
      final raw = await file.readAsString();
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        final lyric = LyricData.fromJson(decoded);
        if (!lyric.hasContent) {
          try {
            await file.delete();
          } on Object {
            // Ignore cleanup failure.
          }
          return null;
        }
        _putLyricMemory(key, lyric);
        return lyric;
      }
    } on Object {
      // Ignore corrupt cache entry.
    }
    return null;
  }

  /// 保存当前已拉取的有效歌词到缓存，供单曲循环 / 回放复用；空歌词不落盘避免阻断后续重拉。
  Future<void> cacheLyric(Song song, LyricData lyric) async {
    if (!lyric.hasContent) return;
    final key = _safeKey(song);
    _putLyricMemory(key, lyric);
    if (!await _ensureDirs()) return;
    final dir = _lyricsDir;
    if (dir == null) return;
    final file = File('${dir.path}${Platform.pathSeparator}$key.json');
    try {
      await file.writeAsString(
        jsonEncode(<String, dynamic>{
          'source': lyric.source.storageValue,
          'songId': lyric.songId,
          'songMid': lyric.songMid,
          'title': lyric.title,
          'artist': lyric.artist,
          'lyric': lyric.lyric,
          'translation': lyric.translation,
          'romanization': lyric.romanization,
        }),
      );
    } on Object {
      // Non-fatal disk cache write failure.
    }
  }

  void _putLyricMemory(String key, LyricData lyric) {
    if (_lyricMemory.length >= _maxMemoryLyrics &&
        !_lyricMemory.containsKey(key)) {
      _lyricMemory.remove(_lyricMemory.keys.first);
    }
    _lyricMemory[key] = lyric;
  }

  /// 获取未过期的提前预解析播放直链（18 秒预解析命中时免去切歌等待）。
  PlaybackResult? takePreResolvedPlayback(Song song, String quality) {
    final key = _safeKey(song, quality);
    final entry = _preResolved[key];
    if (entry == null) return null;
    if (DateTime.now().isAfter(entry.expiresAt)) {
      _preResolved.remove(key);
      return null;
    }
    return entry.result;
  }

  /// 距离当前曲目结束 ≤18 秒时触发：提前预解析下一曲直链与歌词（不受 20MB 音频落盘限制）。
  Future<void> preResolveUpcoming(Song song, String quality) async {
    if (_disposed) return;
    final key = _safeKey(song, quality);
    if (getCachedAudioFile(song, quality) != null) {
      if (getCachedLyricMemory(song) == null) {
        unawaited(_fetchAndCacheLyric(song));
      }
      return;
    }
    if (takePreResolvedPlayback(song, quality) != null) return;
    if (_isInCooldown(key) || !_inFlightPreResolve.add(key)) return;
    try {
      final result = await _musicApi.playback(song, quality: quality);
      if (_disposed) return;
      if (result.available && result.url.trim().isNotEmpty) {
        _preResolved[key] = _PreResolvedEntry(
          result: result,
          expiresAt: DateTime.now().add(preResolveTtl),
        );
      } else {
        _markCooldown(key);
      }
      if (getCachedLyricMemory(song) == null) {
        unawaited(_fetchAndCacheLyric(song));
      }
    } on Object {
      _markCooldown(key);
    } finally {
      _inFlightPreResolve.remove(key);
    }
  }

  /// 当播放切歌或队列变化时重新调度后续 3 首歌曲的串行预缓存任务。
  void schedule({
    required List<Song> upcomingSongs,
    required String Function(Song) qualityResolver,
  }) {
    if (_disposed) return;
    _cancelActiveWork();
    final gen = ++_generation;
    final targets = <_PrecacheTarget>[
      for (final song in upcomingSongs.take(maxAheadSongs))
        _PrecacheTarget(song: song, quality: qualityResolver(song)),
    ];
    _pendingTargets = targets;
    if (targets.isEmpty) return;
    _startTimer = Timer(startDelay, () {
      if (_disposed || gen != _generation) return;
      unawaited(_runQueue(gen));
    });
  }

  /// 暂停并立刻中断正在进行的后台预缓存下载（例如在播切歌、暂停或停止）。
  void pause() {
    if (_disposed) return;
    _generation++;
    _cancelActiveWork();
  }

  void _cancelActiveWork() {
    _startTimer?.cancel();
    _startTimer = null;
    final client = _activeHttpClient;
    _activeHttpClient = null;
    if (client != null) {
      try {
        client.close(force: true);
      } on Object {
        // Ignore close error.
      }
    }
  }

  bool _isInCooldown(String key) {
    final until = _cooldownUntil[key];
    if (until == null) return false;
    if (DateTime.now().isAfter(until)) {
      _cooldownUntil.remove(key);
      return false;
    }
    return true;
  }

  void _markCooldown(String key) {
    _cooldownUntil[key] = DateTime.now().add(failureCooldown);
  }

  Future<void> _fetchAndCacheLyric(Song song) async {
    final key = _safeKey(song);
    if (_lyricMemory.containsKey(key)) return;
    if (await getCachedLyric(song) != null) return;
    try {
      final lyric = await _musicApi.lyrics(song);
      if (!_disposed) {
        await cacheLyric(song, lyric);
      }
    } on Object {
      // Lyrics pre-cache is best-effort.
    }
  }

  Future<void> _runQueue(int gen) async {
    final previous = _activeQueueFuture;
    if (previous != null) {
      try {
        await previous;
      } on Object {
        // Ignore previous generation cancellation.
      }
    }
    if (_disposed || gen != _generation) return;
    final future = _runQueueBody(gen);
    _activeQueueFuture = future;
    try {
      await future;
    } finally {
      if (identical(_activeQueueFuture, future)) {
        _activeQueueFuture = null;
      }
    }
  }

  Future<void> _runQueueBody(int gen) async {
    final ready = await _ensureDirs();
    if (!ready || _disposed || gen != _generation) return;

    final targets = List<_PrecacheTarget>.of(_pendingTargets);
    for (final target in targets) {
      if (_disposed || gen != _generation) break;
      final key = _safeKey(target.song, target.quality);
      if (_isInCooldown(key)) continue;

      // Always pre-cache tiny lyrics JSON first if missing.
      await _fetchAndCacheLyric(target.song);
      if (_disposed || gen != _generation) break;

      if (getCachedAudioFile(target.song, target.quality) != null) {
        continue;
      }

      // Wait until the active track has comfortable buffer headroom (>=45s
      // ahead or fully buffered) so pre-caching NEVER starves live audio.
      final okToDownload = await _waitForHealthyBuffer(gen);
      if (!okToDownload || _disposed || gen != _generation) break;

      await _precacheSingleTrack(gen, target);
    }
    if (!_disposed) {
      await _evictLruIfNeeded();
    }
  }

  Future<bool> _waitForHealthyBuffer(int gen) async {
    var attempts = 0;
    while (!_disposed && gen == _generation) {
      if (_bufferHealthyCheck()) return true;
      attempts++;
      if (attempts > 40) return false; // Wait at most ~2 minutes per slot.
      await Future<void>.delayed(bufferPollInterval);
    }
    return false;
  }

  Future<void> _precacheSingleTrack(int gen, _PrecacheTarget target) async {
    final key = _safeKey(target.song, target.quality);
    PlaybackResult? playback = takePreResolvedPlayback(
      target.song,
      target.quality,
    );
    if (playback == null) {
      try {
        playback = await _musicApi.playback(target.song, quality: target.quality);
        if (_disposed || gen != _generation) return;
        if (playback.available && playback.url.trim().isNotEmpty) {
          _preResolved[key] = _PreResolvedEntry(
            result: playback,
            expiresAt: DateTime.now().add(preResolveTtl),
          );
        } else {
          _markCooldown(key);
          return;
        }
      } on Object {
        _markCooldown(key);
        return;
      }
    }

    final primaryUrl = playback.url.trim();
    final peerUrl = _musicApi.fallbackMediaUrl(primaryUrl)?.trim() ?? '';
    final directFallback = playback.fallbackUrl.trim();
    final urls = <String>[
      if (primaryUrl.isNotEmpty) primaryUrl,
      if (peerUrl.isNotEmpty && peerUrl != primaryUrl) peerUrl,
      if (directFallback.isNotEmpty &&
          directFallback != primaryUrl &&
          directFallback != peerUrl)
        directFallback,
    ];

    for (final candidateUrl in urls) {
      if (_disposed || gen != _generation) return;
      final resolvedUrl = _musicApi.resolveUrl(candidateUrl);
      final outcome = await _downloadAudioBounded(
        gen: gen,
        key: key,
        url: resolvedUrl,
        source: target.song.source,
        quality: playback.quality.isNotEmpty
            ? playback.quality
            : target.quality,
      );
      if (outcome == _DownloadOutcome.cached) {
        await _evictLruIfNeeded();
        return;
      }
      if (outcome == _DownloadOutcome.tooLarge ||
          outcome == _DownloadOutcome.abortedForPlayback) {
        return;
      }
    }
    _markCooldown(key);
  }

  Future<_DownloadOutcome> _downloadAudioBounded({
    required int gen,
    required String key,
    required String url,
    required MusicSource source,
    required String quality,
  }) async {
    final dir = _audioDir;
    final uri = Uri.tryParse(url);
    if (dir == null ||
        uri == null ||
        !const <String>{'http', 'https'}.contains(uri.scheme)) {
      return _DownloadOutcome.failed;
    }

    final ext = _extensionFor(url, quality);
    final finalFile = File('${dir.path}${Platform.pathSeparator}$key$ext');
    final partFile = File('${finalFile.path}.part');
    final client = HttpClient()
      ..connectionTimeout = const Duration(seconds: 12)
      ..idleTimeout = const Duration(seconds: 10);
    _activeHttpClient = client;

    IOSink? sink;
    try {
      final request = await client
          .getUrl(uri)
          .timeout(const Duration(seconds: 12));
      final isBackendProxy = uri.path.toLowerCase().contains('/media/stream');
      if (!isBackendProxy) {
        request.headers.set('Referer', source.referer);
        request.headers.set('User-Agent', AppPlatform.networkUserAgent);
      }
      final response = await request.close().timeout(
        const Duration(seconds: 15),
      );
      if (_disposed || gen != _generation) {
        client.close(force: true);
        return _DownloadOutcome.abortedForPlayback;
      }
      if (response.statusCode < 200 || response.statusCode >= 300) {
        client.close(force: true);
        return _DownloadOutcome.failed;
      }
      final contentType = (response.headers.contentType?.mimeType ?? '')
          .toLowerCase();
      if (contentType.startsWith('text/') ||
          contentType.contains('json') ||
          contentType.contains('html')) {
        client.close(force: true);
        return _DownloadOutcome.failed;
      }

      // V1.3.9 critical fix: immediately sever TCP socket when oversized
      // lossless file (> 20 MB) is detected instead of draining 70MB+ in bg.
      final contentLength = response.contentLength;
      if (contentLength > maxSingleFileBytes) {
        client.close(force: true);
        return _DownloadOutcome.tooLarge;
      }

      sink = partFile.openWrite();
      var totalBytes = 0;
      var sinceFlush = 0;
      await for (final chunk in response) {
        if (_disposed || gen != _generation) {
          client.close(force: true);
          return _DownloadOutcome.abortedForPlayback;
        }
        totalBytes += chunk.length;
        if (totalBytes > maxSingleFileBytes) {
          client.close(force: true);
          return _DownloadOutcome.tooLarge;
        }
        sink.add(chunk);
        sinceFlush += chunk.length;
        if (sinceFlush >= _flushIntervalBytes) {
          sinceFlush = 0;
          await sink.flush();
          // Yield bandwidth immediately if live track buffer becomes thin!
          if (!_bufferHealthyCheck()) {
            client.close(force: true);
            return _DownloadOutcome.abortedForPlayback;
          }
        }
      }
      await sink.flush();
      await sink.close();
      sink = null;

      if (totalBytes < _minValidAudioBytes) {
        unawaited(partFile.delete().catchError((Object _) => partFile));
        return _DownloadOutcome.failed;
      }
      if (await finalFile.exists()) {
        await finalFile.delete();
      }
      await partFile.rename(finalFile.path);
      _audioIndex[key] = finalFile;
      return _DownloadOutcome.cached;
    } on Object {
      return _disposed || gen != _generation
          ? _DownloadOutcome.abortedForPlayback
          : _DownloadOutcome.failed;
    } finally {
      if (identical(_activeHttpClient, client)) {
        _activeHttpClient = null;
      }
      if (sink != null) {
        try {
          await sink.close();
        } on Object {
          // Ignore close error.
        }
      }
      try {
        client.close(force: true);
      } on Object {
        // Ignore close error.
      }
      if (await partFile.exists()) {
        unawaited(partFile.delete().catchError((Object _) => partFile));
      }
    }
  }

  Future<void> _evictLruIfNeeded() async {
    final dir = _audioDir;
    if (dir == null || !await dir.exists()) return;
    final files = <({File file, int size, DateTime modified})>[];
    var totalSize = 0;
    await for (final entity in dir.list(followLinks: false)) {
      if (entity is! File) continue;
      final stat = await entity.stat();
      totalSize += stat.size;
      files.add((file: entity, size: stat.size, modified: stat.modified));
    }
    if (totalSize <= maxTotalCacheBytes) return;
    files.sort((a, b) => a.modified.compareTo(b.modified));
    for (final entry in files) {
      if (totalSize <= maxTotalCacheBytes) break;
      try {
        await entry.file.delete();
        totalSize -= entry.size;
        _audioIndex.removeWhere((_, f) => f.path == entry.file.path);
      } on Object {
        // Ignore delete error.
      }
    }
  }

  /// 当前已缓存音频总字节数（用于设置页展示或清理）。
  Future<int> totalCachedAudioBytes() async {
    if (!await _ensureDirs()) return 0;
    final dir = _audioDir;
    if (dir == null) return 0;
    var sum = 0;
    await for (final entity in dir.list(followLinks: false)) {
      if (entity is File) {
        sum += (await entity.stat()).size;
      }
    }
    return sum;
  }

  /// 清空全部临时音频与歌词预缓存。
  Future<void> clearAll() async {
    pause();
    _audioIndex.clear();
    _lyricMemory.clear();
    _preResolved.clear();
    _cooldownUntil.clear();
    final root = _rootDir;
    if (root != null && await root.exists()) {
      try {
        await root.delete(recursive: true);
        _initFuture = null;
      } on Object {
        // Ignore cleanup failure.
      }
    }
  }

  void dispose() {
    _disposed = true;
    _generation++;
    _cancelActiveWork();
    _preResolved.clear();
    _lyricMemory.clear();
  }
}

enum _DownloadOutcome { cached, tooLarge, abortedForPlayback, failed }
