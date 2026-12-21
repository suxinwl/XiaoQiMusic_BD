import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/lyric.dart';
import 'package:xiaoqi_music/models/music_source.dart';
import 'package:xiaoqi_music/models/playback.dart';
import 'package:xiaoqi_music/models/playlist.dart';
import 'package:xiaoqi_music/models/song.dart';
import 'package:xiaoqi_music/player/play_queue.dart';
import 'package:xiaoqi_music/services/playback_precache_service.dart';

Song _song(int id, {String name = ''}) => Song(
  id: id,
  source: MusicSource.qq,
  mid: 'mid_$id',
  name: name.isEmpty ? '测试歌曲$id' : name,
  artists: const <String>['测试歌手'],
  album: '测试专辑',
  albumMid: 'alb_$id',
  durationSeconds: 180,
  hasMv: false,
  availableQualities: const <String>['320mp3', 'flac'],
  coverUrl: '',
);

class _StubMusicApi extends MusicApi {
  _StubMusicApi({
    required this.playbackResolver,
    required this.lyricResolver,
  }) : super(baseUrl: 'http://127.0.0.1:1');

  final Future<PlaybackResult> Function(Song song, String quality)
  playbackResolver;
  final Future<LyricData> Function(Song song) lyricResolver;
  int playbackCalls = 0;
  int lyricCalls = 0;

  @override
  Future<PlaybackResult> playback(
    Song song, {
    String quality = '320mp3',
    bool allowFallback = true,
  }) {
    playbackCalls++;
    return playbackResolver(song, quality);
  }

  @override
  Future<LyricData> lyrics(Song song) {
    lyricCalls++;
    return lyricResolver(song);
  }
}

void main() {
  late HttpServer server;
  late Directory tempDir;

  setUp(() async {
    tempDir = await Directory.systemTemp.createTemp('suxin_precache_test_');
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  });

  tearDown(() async {
    await server.close(force: true);
    for (var i = 0; i < 5; i++) {
      if (!await tempDir.exists()) break;
      try {
        await tempDir.delete(recursive: true);
        break;
      } on FileSystemException {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
    }
  });

  test('正常队列串行预缓存音频与歌词，且二次查询零网络命中磁盘', () async {
    final payload = List<int>.filled(64 * 1024, 0x41);
    server.listen((request) async {
      request.response.headers.contentType = ContentType('audio', 'mpeg');
      request.response.headers.contentLength = payload.length;
      request.response.add(payload);
      await request.response.close();
    });

    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: true,
        url: 'http://127.0.0.1:${server.port}/audio/${song.id}.mp3',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: '[00:01.00]歌词 ${song.id}',
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
      startDelay: const Duration(milliseconds: 10),
    );
    addTearDown(service.dispose);

    final s1 = _song(1);
    final s2 = _song(2);
    service.schedule(
      upcomingSongs: <Song>[s1, s2],
      qualityResolver: (_) => '320mp3',
    );

    // Wait for both tracks to finish caching.
    final deadline = DateTime.now().add(const Duration(seconds: 5));
    while (DateTime.now().isBefore(deadline)) {
      if (service.getCachedAudioFile(s1, '320mp3') != null &&
          service.getCachedAudioFile(s2, '320mp3') != null) {
        break;
      }
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }

    final f1 = service.getCachedAudioFile(s1, '320mp3');
    final f2 = service.getCachedAudioFile(s2, '320mp3');
    expect(f1, isNotNull);
    expect(f2, isNotNull);
    expect(await f1!.length(), payload.length);
    expect(await f2!.length(), payload.length);

    final cachedLyric = await service.getCachedLyric(s1);
    expect(cachedLyric?.lyric, contains('歌词 1'));
    expect(await service.totalCachedAudioBytes(), payload.length * 2);

    // Cold-restart new service pointing to same directory should restore index.
    final coldService = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
    );
    addTearDown(coldService.dispose);
    await coldService.warmIndex();
    expect(coldService.getCachedAudioFile(s1, '320mp3'), isNotNull);
    final diskLyric = await coldService.getCachedLyric(s2);
    expect(diskLyric?.lyric, contains('歌词 2'));
  });

  test('Content-Length 超过单文件上限（20MB 策略）立即断开连接绝不落盘', () async {
    var serverBytesWritten = 0;
    server.listen((request) async {
      request.response.headers.contentType = ContentType('audio', 'flac');
      // Declare 2 MB when service cap is 256 KB.
      request.response.headers.contentLength = 2 * 1024 * 1024;
      try {
        final chunk = List<int>.filled(64 * 1024, 0x42);
        for (var i = 0; i < 32; i++) {
          request.response.add(chunk);
          serverBytesWritten += chunk.length;
          await request.response.flush();
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
        await request.response.close();
      } on Object {
        // Expected: client force-closed TCP socket immediately!
      }
    });

    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: true,
        url: 'http://127.0.0.1:${server.port}/huge.flac',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: '[00:00.00]无损测试',
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
      startDelay: const Duration(milliseconds: 10),
      maxSingleFileBytes: 256 * 1024,
    );
    addTearDown(service.dispose);

    final bigSong = _song(99);
    service.schedule(
      upcomingSongs: <Song>[bigSong],
      qualityResolver: (_) => 'flac',
    );
    await Future<void>.delayed(const Duration(milliseconds: 350));

    expect(service.getCachedAudioFile(bigSong, 'flac'), isNull);
    // Socket aborted before full 2MB body could be sent.
    expect(serverBytesWritten, lessThan(2 * 1024 * 1024));
    // Lyrics are still pre-cached even when oversized lossless audio is skipped.
    expect((await service.getCachedLyric(bigSong))?.lyric, contains('无损测试'));
  });

  test('流式未知长度音频超限或在播缓冲变薄时立即强制中断下载让出带宽', () async {
    var bufferHealthy = true;
    server.listen((request) async {
      request.response.headers.contentType = ContentType('audio', 'mpeg');
      // Chunked transfer (contentLength = -1).
      try {
        final chunk = List<int>.filled(64 * 1024, 0x43);
        for (var i = 0; i < 12; i++) {
          if (i == 5) {
            bufferHealthy = false; // Live audio buffer thinned mid-download!
          }
          request.response.add(chunk);
          await request.response.flush();
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
        await request.response.close();
      } on Object {
        // Expected socket abort.
      }
    });

    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: true,
        url: 'http://127.0.0.1:${server.port}/stream.mp3',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: '',
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => bufferHealthy,
      cacheDirectoryProvider: () async => tempDir,
      startDelay: const Duration(milliseconds: 10),
    );
    addTearDown(service.dispose);

    final s = _song(55);
    service.schedule(upcomingSongs: <Song>[s], qualityResolver: (_) => '320mp3');
    await Future<void>.delayed(const Duration(milliseconds: 350));

    expect(service.getCachedAudioFile(s, '320mp3'), isNull);
    expect(await service.totalCachedAudioBytes(), 0);
  });

  test('18 秒提前预解析直链可被切歌命中并避免重复请求', () async {
    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: true,
        url: 'https://example.test/preresolved/${song.id}.flac',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: '[00:00.00]预解析歌词',
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
    );
    addTearDown(service.dispose);

    final s = _song(77);
    await service.preResolveUpcoming(s, 'flac');
    await service.preResolveUpcoming(s, 'flac');
    expect(api.playbackCalls, 1);

    final hit = service.takePreResolvedPlayback(s, 'flac');
    expect(hit?.url, 'https://example.test/preresolved/77.flac');
  });

  test('LRU 淘汰策略严格控制临时缓存总大小在上限以内', () async {
    final payload = List<int>.filled(40 * 1024, 0x44);
    server.listen((request) async {
      request.response.headers.contentType = ContentType('audio', 'mpeg');
      request.response.headers.contentLength = payload.length;
      request.response.add(payload);
      await request.response.close();
    });

    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: true,
        url: 'http://127.0.0.1:${server.port}/${song.id}.mp3',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: utf8.decode(utf8.encode('[00:00.00]${song.id}')),
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    // Cap total cache to 90 KB so 3 x 40 KB triggers LRU eviction down to <= 90 KB.
    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
      startDelay: const Duration(milliseconds: 10),
      maxTotalCacheBytes: 90 * 1024,
    );
    addTearDown(service.dispose);

    final songs = <Song>[_song(10), _song(11), _song(12)];
    service.schedule(upcomingSongs: songs, qualityResolver: (_) => '320mp3');

    final deadline = DateTime.now().add(const Duration(seconds: 5));
    while (DateTime.now().isBefore(deadline)) {
      if (service.getCachedAudioFile(songs.last, '320mp3') != null) break;
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    await Future<void>.delayed(const Duration(milliseconds: 80));

    expect(await service.totalCachedAudioBytes(), lessThanOrEqualTo(90 * 1024));
  });

  test('PlayQueue.peekUpcoming 在随机/顺序/单曲循环模式下均与实际切歌完全一致', () {
    final songs = List<Song>.generate(6, (i) => _song(i + 1));

    // 1. Sequential loop
    final seq = PlayQueue(songs: songs, currentIndex: 4);
    final seqUpcoming = seq.peekUpcoming(PlayMode.sequentialLoop, count: 3);
    expect(seqUpcoming.map((s) => s.id), <int>[6, 1, 2]);

    // 2. Repeat one -> caches current song itself
    final rep = PlayQueue(songs: songs, currentIndex: 2);
    expect(rep.peekUpcoming(PlayMode.repeatOne, count: 3).map((s) => s.id), <int>[
      3,
    ]);

    // 3. Shuffle -> peeked upcoming order matches exact subsequent transitions!
    final rng = Random(42);
    final shuf = PlayQueue(songs: songs, currentIndex: 0);
    final peeked = shuf.peekUpcoming(PlayMode.shuffle, count: 3, random: rng);
    expect(peeked, hasLength(3));
    for (final expectedSong in peeked) {
      final nextIdx = shuf.indexAfterCompletion(PlayMode.shuffle, random: rng);
      expect(nextIdx, isNotNull);
      shuf.moveTo(nextIdx!);
      expect(shuf.current?.id, expectedSong.id);
    }
  });

  test('空歌词绝不写入内存或磁盘缓存，且自动忽略并清理历史遗留空歌词文件', () async {
    final api = _StubMusicApi(
      playbackResolver: (song, quality) async => PlaybackResult(
        songId: song.id,
        source: song.source,
        available: false,
        url: '',
        quality: quality,
        reason: '',
        attempts: const <PlaybackAttempt>[],
      ),
      lyricResolver: (song) async => LyricData(
        songId: song.id,
        source: song.source,
        songMid: song.mid,
        title: song.name,
        artist: song.artistText,
        lyric: '',
        translation: '',
        romanization: '',
      ),
    );
    addTearDown(api.close);

    final service = PlaybackPrecacheService(
      api: api,
      isActiveBufferHealthy: () => true,
      cacheDirectoryProvider: () async => tempDir,
    );
    addTearDown(service.dispose);

    final s = _song(88, name: '酷狗测试');
    final emptyLyric = LyricData(
      songId: s.id,
      source: s.source,
      songMid: s.mid,
      title: s.name,
      artist: s.artistText,
      lyric: '   ',
      translation: '',
      romanization: '',
    );
    await service.cacheLyric(s, emptyLyric);
    expect(service.getCachedLyricMemory(s), isNull);
    expect(service.getCachedLyricSync(s), isNull);
    expect(await service.getCachedLyric(s), isNull);

    // Simulate legacy stale empty lyric json file already on disk.
    final lyricsDir = Directory('${tempDir.path}${Platform.pathSeparator}lyrics');
    await lyricsDir.create(recursive: true);
    final safeKey = s.mediaKey.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
    final staleFile = File(
      '${lyricsDir.path}${Platform.pathSeparator}$safeKey.json',
    );
    await staleFile.writeAsString(
      jsonEncode(<String, dynamic>{
        'source': s.source.storageValue,
        'songId': s.id,
        'songMid': s.mid,
        'title': s.name,
        'artist': s.artistText,
        'lyric': '',
        'translation': '',
        'romanization': '',
      }),
    );

    await service.warmIndex();
    expect(service.getCachedLyricSync(s), isNull);
    expect(await service.getCachedLyric(s), isNull);
    expect(await staleFile.exists(), isFalse);
  });
}
