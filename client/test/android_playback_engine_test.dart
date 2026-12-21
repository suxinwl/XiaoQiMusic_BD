import 'dart:async';

import 'package:audio_service/audio_service.dart' as service;
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:just_audio/just_audio.dart';
import 'package:xiaoqi_music/models/music_source.dart';
import 'package:xiaoqi_music/player/android_playback_engine.dart';
import 'package:xiaoqi_music/player/playback_engine.dart';

void main() {
  setUp(() => debugDefaultTargetPlatformOverride = TargetPlatform.android);
  tearDown(() => debugDefaultTargetPlatformOverride = null);

  test('Android 加载保持 CDN 头，不自动播放，系统和界面状态一致', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    engine.updateSystemMedia(_metadata, canSkip: true);
    await engine.setVolume(0.35);
    await engine.setSourceUrl('https://example.test/song.mp3');
    expect(player.headers?['Referer'], 'https://y.qq.com/');
    expect(player.headers?['User-Agent'], contains('Android'));
    expect(player.playCalls, 0);
    expect(player.volume, 0.35);
    await engine.resume().timeout(const Duration(milliseconds: 100));
    expect(player.playCalls, 1);
    // play() remains pending until pause. The engine must not await it or
    // subsequent volume/seek commands would stall behind the song's duration.
    await engine.seek(const Duration(seconds: 10));
    await engine.pause();
    expect(player.position, const Duration(seconds: 10));
    expect(engine.playbackState.value.playing, isFalse);
    expect(engine.mediaItem.value?.title, _metadata.title);
    expect(engine.mediaItem.value?.id, '101');
    expect(engine.mediaItem.value?.id, isNot(contains('https')));
    expect(
      engine.playbackState.value.controls,
      contains(service.MediaControl.skipToNext),
    );
  });

  test('Android 音质切换在加载完成前定位到原进度', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    final positions = <Duration>[];
    final subscription = engine.onPositionChanged.listen(positions.add);
    addTearDown(subscription.cancel);

    await engine.setSource(
      'https://example.test/hq.flac',
      source: MusicSource.qq,
      initialPosition: const Duration(minutes: 1, seconds: 23),
    );
    expect(
      player.requestedInitialPosition,
      const Duration(minutes: 1, seconds: 23),
    );
    expect(positions.last, const Duration(minutes: 1, seconds: 23));
    expect(engine.playbackState.value.playing, isFalse);
  });

  test('Android 网易云音源使用网易云来源请求头', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    await engine.setSource(
      'https://example.test/netease.m4a',
      source: MusicSource.netease,
    );
    expect(player.headers?['Referer'], 'https://music.163.com/');
    expect(player.headers?['User-Agent'], contains('Android'));
  });

  test('iOS 播放后端 /media/stream 代理地址时不附加额外请求头（走原生 AVPlayer 直连）', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    await engine.setSource(
      'https://xq.fz86.cn/music/media/stream/audio.mp3?tk=abc.def',
      source: MusicSource.netease,
    );
    expect(player.headers, isNull);
    await engine.setSource(
      'https://xq.suxinwl.com/music/media/stream/audio.mp3?tk=abc.def',
      source: MusicSource.netease,
    );
    expect(player.headers, isNull);
  });

  test('iOS 直连第三方 CDN 音源时附带来源请求头', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    await engine.setSource(
      'https://m801.music.126.net/test.mp3',
      source: MusicSource.netease,
    );
    expect(player.headers?['Referer'], 'https://music.163.com/');
    expect(player.headers?['User-Agent'], contains('iPhone'));
  });

  test('快速连续 Android 加载仅处理最后请求', () async {
    final players = <_FakePlayer>[];
    final engine = AndroidPlaybackEngine(
      playerFactory: () {
        final player = _FakePlayer();
        players.add(player);
        return player;
      },
    );
    addTearDown(engine.dispose);
    await Future.wait(
      List.generate(
        60,
        (i) => engine.setSourceUrl('https://example.test/$i.mp3'),
      ),
    );
    expect(players, hasLength(1));
    expect(players.single.url, endsWith('/59.mp3'));
  });

  test('取消旧加载立即释放旧实例，迟到的结果不污染新歌', () async {
    final old = _FakePlayer(blockLoad: true);
    final latest = _FakePlayer();
    var index = 0;
    final engine = AndroidPlaybackEngine(
      playerFactory: () => index++ == 0 ? old : latest,
    );
    addTearDown(engine.dispose);
    final pending = engine.setSourceUrl('https://example.test/old.mp3');
    await Future<void>.delayed(Duration.zero);
    final next = engine.setSourceUrl('https://example.test/new.mp3');
    await Future.wait([pending, next]);
    old.loadGate.complete(const Duration(seconds: 999));
    await engine.resume();
    expect(old.disposeCalls, 1);
    expect(latest.playCalls, 1);
    expect(engine.playbackState.value.playing, isTrue);
  });

  test('加载超时隔离播放器，下一首仍可播放；错误不泄露 URL', () async {
    final old = _FakePlayer(blockLoad: true);
    final latest = _FakePlayer();
    var index = 0;
    final engine = AndroidPlaybackEngine(
      playerFactory: () => index++ == 0 ? old : latest,
      loadTimeout: const Duration(milliseconds: 10),
    );
    addTearDown(engine.dispose);
    await expectLater(
      engine.setSourceUrl('https://example.test/stall?token=secret'),
      throwsA(
        isA<PlaybackEngineException>().having(
          (e) => e.message,
          'safe timeout',
          allOf(contains('超时'), isNot(contains('secret'))),
        ),
      ),
    );
    expect(old.disposeCalls, 1);
    expect(
      engine.playbackState.value.processingState,
      service.AudioProcessingState.idle,
    );
    await engine.setSourceUrl('https://example.test/recovered.mp3');
    await engine.resume();
    expect(latest.playCalls, 1);
  });

  test('锁屏切歌保持 loading 且复用健康播放器实例，标准 stop 才变 idle 并释放', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    await engine.setSourceUrl('https://example.test/song.mp3');
    await engine.resume();
    await engine.prepareForSourceSwitch();
    engine.updateSystemMedia(_metadata, canSkip: true);
    expect(
      engine.playbackState.value.processingState,
      service.AudioProcessingState.loading,
    );
    // Persistent reuse: healthy player is paused (not disposed) across track switches.
    expect(player.disposeCalls, 0);
    await engine.setSourceUrl('https://example.test/song2.mp3');
    expect(player.disposeCalls, 0);
    expect(player.url, 'https://example.test/song2.mp3');
    await engine.stop();
    expect(
      engine.playbackState.value.processingState,
      service.AudioProcessingState.idle,
    );
    expect(player.disposeCalls, 1);
  });

  test('本地预缓存 file:// 音源直接走 setFilePath 零网络播放', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    const sourceUri = 'file:///tmp/suxin_precache/audio/qq_101_320mp3.mp3';
    await engine.setSource(
      sourceUri,
      source: MusicSource.qq,
      initialPosition: const Duration(seconds: 5),
    );
    expect(player.filePath, Uri.parse(sourceUri).toFilePath());
    expect(player.url, isNull);
    expect(player.requestedInitialPosition, const Duration(seconds: 5));
  });

  test('isBufferAheadHealthy 根据缓冲领先时长与全量缓冲准确判断', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    await engine.setSourceUrl('https://example.test/song.mp3');
    player.durations.add(const Duration(minutes: 3));
    player.position = const Duration(seconds: 10);
    player.positions.add(player.position);
    player.buffered = const Duration(seconds: 30);
    player.bufferedPositions.add(player.buffered);
    expect(engine.isBufferAheadHealthy(), isFalse);

    // >= 45s ahead -> healthy
    player.buffered = const Duration(seconds: 60);
    player.bufferedPositions.add(player.buffered);
    expect(engine.isBufferAheadHealthy(), isTrue);

    // Near end of song (within 2s of duration) -> healthy even with < 45s remaining
    player.position = const Duration(minutes: 2, seconds: 50);
    player.positions.add(player.position);
    player.buffered = const Duration(minutes: 2, seconds: 59);
    player.bufferedPositions.add(player.buffered);
    expect(engine.isBufferAheadHealthy(), isTrue);
  });

  test('锁屏歌词纯净显示单行且同步实时进度防止 iOS 进度条归零', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    engine.updateSystemMedia(_metadata, canSkip: true);
    await engine.setSourceUrl('https://example.test/song.mp3');
    await engine.resume();
    player.position = const Duration(seconds: 42);
    player.positions.add(player.position);

    engine.updateLockScreenLyric('风吹过夏夜的星海');
    expect(engine.mediaItem.value?.artist, '风吹过夏夜的星海');
    expect(engine.mediaItem.value?.artist, isNot(contains('·')));
    expect(engine.playbackState.value.updatePosition, const Duration(seconds: 42));

    engine.updateLockScreenLyric(null);
    expect(engine.mediaItem.value?.artist, _metadata.artist);
  });

  test('划掉任务不会主动停止已加载的媒体服务', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);
    engine.updateSystemMedia(_metadata, canSkip: true);
    await engine.setSourceUrl('https://example.test/song.mp3');

    await engine.onTaskRemoved();

    expect(
      engine.playbackState.value.processingState,
      isNot(service.AudioProcessingState.idle),
    );
    expect(player.disposeCalls, 0);
  });

  test('系统前后曲和停止后播放调用同一业务回调', () async {
    var previous = 0, next = 0, retry = 0;
    final engine = AndroidPlaybackEngine();
    addTearDown(engine.dispose);
    engine.bindSystemControls(
      previous: () async => previous++,
      next: () async => next++,
      retry: () async => retry++,
      closeDesktopLyrics: () async {},
    );
    engine.updateSystemMedia(_metadata, canSkip: false);
    await engine.skipToNext();
    expect(next, 0);
    engine.updateSystemMedia(_metadata, canSkip: true);
    await engine.skipToPrevious();
    await engine.skipToNext();
    await engine.play();
    expect([previous, next, retry], [1, 1, 1]);
  });

  test('桌面歌词可见时通知栏提供关闭动作并回调应用层', () async {
    var closeCalls = 0;
    final engine = AndroidPlaybackEngine();
    addTearDown(engine.dispose);
    engine.bindSystemControls(
      previous: () async {},
      next: () async {},
      retry: () async {},
      closeDesktopLyrics: () async => closeCalls++,
    );
    engine.updateSystemMedia(_metadata, canSkip: false);
    engine.setDesktopLyricsVisible(true);

    final controls = engine.playbackState.value.controls;
    expect(
      controls.any(
        (control) =>
            control.customAction?.name == CustomMediaAction.closeDesktopLyrics,
      ),
      isTrue,
    );

    await engine.customAction(CustomMediaAction.closeDesktopLyrics);
    expect(closeCalls, 1);
    expect(
      engine.playbackState.value.controls.any(
        (control) => control.action == service.MediaAction.custom,
      ),
      isFalse,
    );
  });

  test('单曲完成去重，重复 dispose 不产生旧事件', () async {
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    var completions = 0;
    final subscription = engine.onComplete.listen((_) => completions++);
    await engine.setSourceUrl('https://example.test/song.mp3');
    player.finish();
    player.finish();
    expect(completions, 1);
    await subscription.cancel();
    await engine.dispose();
    await engine.dispose();
    expect(player.disposeCalls, 1);
  });

  test('单例播放引擎被意外释放后 androidPlaybackEngine 会自动重建可用实例', () async {
    final first = androidPlaybackEngine();
    expect(first.isDisposed, isFalse);
    await first.dispose();
    expect(first.isDisposed, isTrue);
    final next = androidPlaybackEngine();
    expect(identical(first, next), isFalse);
    expect(next.isDisposed, isFalse);
  });

  test('iOS 本地预缓存 FLAC 自动启用 preferPreciseDurationAndTiming', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
    final player = _FakePlayer();
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);

    const flacUri = 'file:///tmp/suxin_precache/audio/kg_101_flac.flac';
    await engine.setSource(
      flacUri,
      source: MusicSource.kugou,
      initialPosition: const Duration(seconds: 30),
    );
    expect(player.lastAudioSource, isA<ProgressiveAudioSource>());
    final src = player.lastAudioSource! as ProgressiveAudioSource;
    expect(
      src.options?.darwinAssetOptions?.preferPreciseDurationAndTiming,
      isTrue,
    );
    expect(player.requestedInitialPosition, const Duration(seconds: 30));

    // Local .m4a (FLAC-in-MP4 faststart) keeps lightweight setFilePath.
    const m4aUri = 'file:///tmp/suxin_precache/audio/kg_101_flac.m4a';
    await engine.setSource(m4aUri, source: MusicSource.kugou);
    expect(player.filePath, Uri.parse(m4aUri).toFilePath());
  });

  test('seek 完成后以播放器真实位置同步 currentPosition 与位置流', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
    final player = _FakePlayer(seekLandingOffset: const Duration(seconds: -2));
    final engine = AndroidPlaybackEngine(playerFactory: () => player);
    addTearDown(engine.dispose);

    final emitted = <Duration>[];
    final sub = engine.onPositionChanged.listen(emitted.add);
    addTearDown(sub.cancel);

    await engine.setSourceUrl('https://qq.suxinwl.com/music/media/stream/audio.m4a?tk=ok');
    await engine.resume();
    await engine.seek(const Duration(seconds: 90));

    expect(engine.currentPosition, const Duration(seconds: 88));
    expect(emitted.last, const Duration(seconds: 88));
  });
}

const _metadata = PlaybackMetadata(
  id: '101',
  title: '测试歌曲',
  artist: '测试歌手',
  album: '测试专辑',
  duration: Duration(minutes: 3),
);

class _FakePlayer implements AudioPlayer {
  _FakePlayer({this.blockLoad = false, this.seekLandingOffset = Duration.zero});
  final bool blockLoad;
  final Duration seekLandingOffset;
  final loadGate = Completer<Duration?>();
  final states = StreamController<PlayerState>.broadcast(sync: true);
  final positions = StreamController<Duration>.broadcast(sync: true);
  final bufferedPositions = StreamController<Duration>.broadcast(sync: true);
  final durations = StreamController<Duration?>.broadcast(sync: true);
  final errors = StreamController<PlayerException>.broadcast(sync: true);
  Completer<void>? _playGate;
  @override
  bool playing = false;
  @override
  ProcessingState processingState = ProcessingState.idle;
  @override
  Duration position = Duration.zero;
  Duration buffered = Duration.zero;
  @override
  Duration get bufferedPosition => buffered;
  @override
  double volume = 1;
  String? url;
  String? filePath;
  AudioSource? lastAudioSource;
  Map<String, String>? headers;
  Duration? requestedInitialPosition;
  int playCalls = 0, disposeCalls = 0;
  @override
  Stream<PlayerState> get playerStateStream => states.stream;
  @override
  Stream<Duration> get positionStream => positions.stream;
  @override
  Stream<Duration> get bufferedPositionStream => bufferedPositions.stream;
  @override
  Stream<Duration?> get durationStream => durations.stream;
  @override
  Stream<PlayerException> get errorStream => errors.stream;

  @override
  Future<Duration?> setUrl(
    String url, {
    Map<String, String>? headers,
    Duration? initialPosition,
    bool preload = true,
    dynamic tag,
  }) async {
    this.url = url;
    filePath = null;
    this.headers = headers;
    requestedInitialPosition = initialPosition;
    processingState = ProcessingState.loading;
    if (blockLoad) return loadGate.future;
    processingState = ProcessingState.ready;
    return const Duration(minutes: 3);
  }

  @override
  Future<Duration?> setFilePath(
    String filePath, {
    Duration? initialPosition,
    bool preload = true,
    dynamic tag,
  }) async {
    this.filePath = filePath;
    url = null;
    headers = null;
    requestedInitialPosition = initialPosition;
    processingState = ProcessingState.loading;
    if (blockLoad) return loadGate.future;
    processingState = ProcessingState.ready;
    return const Duration(minutes: 3);
  }

  @override
  Future<Duration?> setAudioSource(
    AudioSource audioSource, {
    bool preload = true,
    int? initialIndex,
    Duration? initialPosition,
  }) async {
    lastAudioSource = audioSource;
    url = null;
    filePath = null;
    headers = null;
    requestedInitialPosition = initialPosition;
    processingState = ProcessingState.loading;
    if (blockLoad) return loadGate.future;
    processingState = ProcessingState.ready;
    return const Duration(minutes: 3);
  }

  @override
  Future<void> setVolume(double value) async {
    volume = value;
  }

  @override
  Future<void> play() {
    playCalls++;
    playing = true;
    states.add(PlayerState(true, processingState));
    return (_playGate = Completer<void>()).future;
  }

  @override
  Future<void> pause() async {
    playing = false;
    states.add(PlayerState(false, processingState));
    _playGate?.complete();
    _playGate = null;
  }

  @override
  Future<void> seek(Duration? value, {int? index}) async {
    final target = (value ?? Duration.zero) + seekLandingOffset;
    position = target < Duration.zero ? Duration.zero : target;
    processingState = ProcessingState.ready;
    positions.add(position);
  }

  void finish() {
    processingState = ProcessingState.completed;
    states.add(PlayerState(playing, processingState));
  }

  @override
  Future<void> dispose() async {
    disposeCalls++;
    _playGate?.complete();
    _playGate = null;
    await Future.wait([
      states.close(),
      positions.close(),
      bufferedPositions.close(),
      durations.close(),
      errors.close(),
    ]);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}
