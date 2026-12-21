import 'dart:async';
import 'dart:ui' show Color;

import 'package:audio_service/audio_service.dart' as service;
import 'package:audio_session/audio_session.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:just_audio/just_audio.dart';

import '../models/music_source.dart';
import '../platform/android_playback_locks.dart';
import '../platform/app_platform.dart';
import 'playback_engine.dart';

AndroidPlaybackEngine? _androidEngine;
bool _mobileAudioSessionConfigured = false;

/// Mobile (Android + iOS) background audio service & AVAudioSession initialization.
Future<void> initializeMobilePlaybackService() async {
  final engine = await service.AudioService.init<AndroidPlaybackEngine>(
    builder: () => _androidEngine ??= AndroidPlaybackEngine(),
    config: const service.AudioServiceConfig(
      androidNotificationChannelId: 'com.suxinwl.music.playback',
      androidNotificationChannelName: '小柒音乐后台播放',
      androidNotificationChannelDescription: '常驻后台音乐播放、锁屏与桌面歌词控制',
      notificationColor: Color(0xFF00E5B0),
      androidNotificationIcon: 'drawable/ic_stat_music',
      androidNotificationClickStartsActivity: true,
      // Keep transport controls available when the app is backgrounded.
      // Android 12+ may reject restarting a foreground service from a lockscreen
      // pause. Keep it foreground during pause; an explicit stop still ends it.
      androidStopForegroundOnPause: false,
    ),
  );
  _androidEngine = engine;
  final session = await AudioSession.instance;
  await session.configure(const AudioSessionConfiguration.music());
  _mobileAudioSessionConfigured = true;
}

/// Backward-compatible alias for existing entry points.
Future<void> initializeAndroidPlaybackService() =>
    initializeMobilePlaybackService();

/// The activity and notification use exactly one engine and one application queue.
AndroidPlaybackEngine androidPlaybackEngine() {
  final existing = _androidEngine;
  if (existing != null && !existing.isDisposed) {
    return existing;
  }
  return _androidEngine = AndroidPlaybackEngine();
}

/// ExoPlayer / AVPlayer-backed mobile audio engine with:
/// - Persistent single AudioPlayer reuse across track transitions (never drops
///   AudioFocus / MediaSession between songs under smart battery saver);
/// - Deep 60~150s buffering (up to 48 MB, time-prioritized, 6s rebuffer floor)
///   for stall-free Hi-Res / FLAC background playback;
/// - On-demand Android WifiLock + 20s track-transition PARTIAL_WAKE_LOCK;
/// - Zero 200ms background IPC spam (publishes PlaybackState only on meaningful
///   state/seek/lyric changes, syncing live position before iOS mediaItem updates
///   so the lock-screen progress bar never resets to zero);
/// - Local `file://` support for instant zero-network pre-cached playback.
class AndroidPlaybackEngine extends service.BaseAudioHandler
    implements
        PlaybackEngine,
        SourceAwarePlaybackEngine,
        SystemMediaPlaybackEngine {
  AndroidPlaybackEngine({
    AudioPlayer Function()? playerFactory,
    this.loadTimeout = const Duration(seconds: 20),
    this.commandTimeout = const Duration(seconds: 5),
  }) : _playerFactory = playerFactory ?? _createPlayer;

  static AudioPlayer _createPlayer() => AudioPlayer(
    // Disable just_audio's local 127.0.0.1 cleartext proxy server on all platforms.
    // On physical iOS devices, AVPlayer/mediaserverd connections to 127.0.0.1 frequently
    // fail under ATS/sandbox/Local Network policies and break background streaming.
    useProxyForRequestHeaders: false,
    audioLoadConfiguration: const AudioLoadConfiguration(
      androidLoadControl: AndroidLoadControl(
        minBufferDuration: Duration(seconds: 60),
        maxBufferDuration: Duration(seconds: 150),
        bufferForPlaybackDuration: Duration(milliseconds: 2500),
        bufferForPlaybackAfterRebufferDuration: Duration(seconds: 6),
        targetBufferBytes: 48 * 1024 * 1024,
        prioritizeTimeOverSizeThresholds: true,
        backBufferDuration: Duration(seconds: 15),
      ),
      darwinLoadControl: DarwinLoadControl(
        automaticallyWaitsToMinimizeStalling: true,
        preferredForwardBufferDuration: Duration(seconds: 90),
      ),
    ),
  );

  static bool _isBackendStreamProxyUri(Uri uri) {
    final path = uri.path.toLowerCase();
    return path.contains('/media/stream') &&
        (uri.queryParameters['tk']?.trim().isNotEmpty ?? false);
  }

  final AudioPlayer Function() _playerFactory;
  final Duration loadTimeout;
  final Duration commandTimeout;
  final _positions = StreamController<Duration>.broadcast(sync: true);
  final _bufferedPositions = StreamController<Duration>.broadcast(sync: true);
  final _durations = StreamController<Duration>.broadcast(sync: true);
  final _states = StreamController<PlaybackEngineState>.broadcast(sync: true);
  final _completed = StreamController<void>.broadcast(sync: true);
  final List<StreamSubscription<dynamic>> _subscriptions = [];
  Future<void> _commands = Future<void>.value();
  Future<void>? _disposal;
  AudioPlayer? _player;
  Completer<void>? _cancelLoad;
  int _generation = 0;
  bool _loaded = false;
  bool _loading = false;
  bool _inFlightNativeLoad = false;
  bool _transitioning = false;
  bool _playingLocalFile = false;
  bool _disposed = false;
  bool get isDisposed => _disposed;
  bool _completionSent = false;
  bool _pendingPostSeekResync = false;
  Timer? _postSeekResyncTimer;
  bool _canSkip = false;
  double _volume = 0.8;
  Duration _lastPosition = Duration.zero;
  Duration _lastBufferedPosition = Duration.zero;
  Duration _lastDuration = Duration.zero;

  /// 当前播放器的实际播放位置（seek 后优先反映底层播放器真实落点）。
  Duration get currentPosition => _player?.position ?? _lastPosition;
  Future<void> Function()? _previous;
  Future<void> Function()? _next;
  Future<void> Function()? _retry;
  Future<void> Function()? _closeDesktopLyrics;
  bool _desktopLyricsVisible = false;
  PlaybackMetadata? _baseMetadata;
  String? _lockScreenLyric;

  @override
  Stream<Duration> get onPositionChanged => _positions.stream;

  /// 已缓冲进度流（供预缓存引擎判断当前歌曲缓冲领先时长）。
  Stream<Duration> get onBufferedPositionChanged => _bufferedPositions.stream;

  @override
  Stream<Duration> get onDurationChanged => _durations.stream;
  @override
  Stream<PlaybackEngineState> get onStateChanged => _states.stream;
  @override
  Stream<void> get onComplete => _completed.stream;

  /// 当前已缓冲到的位置（本地缓存文件视为已全量缓冲）。
  Duration get bufferedPosition {
    if (_playingLocalFile && _lastDuration > Duration.zero) {
      return _lastDuration;
    }
    return _player?.bufferedPosition ?? _lastBufferedPosition;
  }

  /// 当前歌曲缓冲是否充足（领先 >= 45 秒、已接近缓冲完毕或正在播放本地预缓存文件）。
  bool isBufferAheadHealthy({Duration minLead = const Duration(seconds: 45)}) {
    if (!_loaded || _loading) return false;
    if (_playingLocalFile) return true;
    final pos = _player?.position ?? _lastPosition;
    final buf = _player?.bufferedPosition ?? _lastBufferedPosition;
    final dur = _lastDuration;
    if (dur > Duration.zero && buf >= dur - const Duration(seconds: 3)) {
      return true;
    }
    return buf - pos >= minLead;
  }

  @override
  void bindSystemControls({
    required Future<void> Function() previous,
    required Future<void> Function() next,
    required Future<void> Function() retry,
    required Future<void> Function() closeDesktopLyrics,
  }) {
    _previous = previous;
    _next = next;
    _retry = retry;
    _closeDesktopLyrics = closeDesktopLyrics;
  }

  @override
  void updateSystemMedia(PlaybackMetadata metadata, {required bool canSkip}) {
    if (_disposed) return;
    _canSkip = canSkip;
    _baseMetadata = metadata;
    _lastDuration = metadata.duration;
    _lockScreenLyric = null;
    mediaItem.add(
      service.MediaItem(
        id: metadata.id,
        title: metadata.title,
        artist: metadata.artist,
        album: metadata.album,
        duration: metadata.duration,
        artUri: metadata.artUri,
      ),
    );
    _publish();
  }

  /// 锁屏 / 灵动岛 / 车载蓝牙实时纯净歌词同步：
  /// 1. 仅展示纯净当前句（移除冗余歌手拼接）；
  /// 2. 写入 mediaItem 前先同步实时播放进度到 PlaybackState，彻底避免 iOS
  ///    MPNowPlayingInfoCenter 用陈旧 position 刷新导致锁屏白色进度条归零。
  void updateLockScreenLyric(String? lyricLine) {
    if (_disposed) return;
    final trimmed = lyricLine?.trim();
    final next = (trimmed == null || trimmed.isEmpty) ? null : trimmed;
    if (next == _lockScreenLyric) return;
    _lockScreenLyric = next;
    final base = _baseMetadata;
    final current = mediaItem.value;
    if (base == null || current == null) return;
    if (_loaded && _player != null) {
      _publish();
    }
    mediaItem.add(
      current.copyWith(artist: next ?? base.artist),
    );
  }

  @override
  void setDesktopLyricsVisible(bool visible) {
    if (_disposed || _desktopLyricsVisible == visible) return;
    _desktopLyricsVisible = visible;
    _publish();
  }

  @override
  Future<void> prepareForSourceSwitch() async {
    if (_disposed) return;
    _transitioning = true;
    unawaited(AndroidPlaybackLocks.acquireTransitionWakeLock());
    unawaited(AndroidPlaybackLocks.setWifiLock(true));
    // Reuse the existing healthy AudioPlayer across track switches so ExoPlayer
    // keeps AudioFocus & MediaSession intact; only discard if an in-flight load
    // is still blocked in setUrl/setFilePath.
    _invalidate(disposePlayer: _inFlightNativeLoad);
    _loading = true;
    _states.add(PlaybackEngineState.stopped);
    _publish(
      processingState: service.AudioProcessingState.loading,
      keepPlayingDuringTransition: true,
    );
  }

  bool _current(int generation, AudioPlayer player) =>
      !_disposed && generation == _generation && identical(_player, player);

  Future<void> _enqueue(Future<void> Function() action) {
    final result = _commands.then((_) async {
      if (!_disposed) await action();
    });
    _commands = result.then<void>((_) {}, onError: (Object _, StackTrace _) {});
    return result;
  }

  int _invalidate({required bool disposePlayer}) {
    final cancelled = _cancelLoad;
    if (cancelled != null && !cancelled.isCompleted) cancelled.complete();
    _cancelLoad = null;
    _loaded = false;
    _inFlightNativeLoad = false;
    _completionSent = false;
    _pendingPostSeekResync = false;
    _postSeekResyncTimer?.cancel();
    _postSeekResyncTimer = null;
    _playingLocalFile = false;
    _lastBufferedPosition = Duration.zero;
    final player = _player;
    if (player != null) {
      if (disposePlayer) {
        _discard(player);
      } else if (player.playing) {
        unawaited(player.pause().catchError((Object _) {}));
      }
    }
    return ++_generation;
  }

  AudioPlayer _ensureReusablePlayer() {
    final existing = _player;
    if (existing != null) {
      return existing;
    }
    final player = _playerFactory();
    _player = player;
    _subscriptions.addAll([
      player.positionStream.listen((position) {
        if (!_disposed && identical(_player, player) && _loaded) {
          _lastPosition = position;
          _positions.add(position);
          // Deliberately do NOT call _publish() on every 200ms position tick:
          // Android MediaSession & iOS MPNowPlayingInfoCenter interpolate position
          // natively from updatePosition + playbackRate, eliminating 200ms IPC
          // spam that triggers smart battery saver throttling.
        }
      }),
      player.durationStream.listen((duration) {
        if (!_disposed &&
            identical(_player, player) &&
            _loaded &&
            duration != null) {
          _lastDuration = duration;
          _durations.add(duration);
          final item = mediaItem.value;
          if (item != null && item.duration != duration) {
            _publish();
            mediaItem.add(item.copyWith(duration: duration));
          }
        }
      }),
      player.playerStateStream.listen((state) {
        if (!_disposed && identical(_player, player) && _loaded) {
          if (state.processingState == ProcessingState.completed) {
            if (!_completionSent) {
              _completionSent = true;
              _transitioning = true;
              // Hold WifiLock & 20s WakeLock across the natural end-of-track
              // boundary so the queue can seamlessly load the next track even
              // with screen off.
              unawaited(AndroidPlaybackLocks.acquireTransitionWakeLock());
              unawaited(AndroidPlaybackLocks.setWifiLock(true));
              _states.add(PlaybackEngineState.completed);
              _completed.add(null);
            }
            _publish(
              processingState: service.AudioProcessingState.buffering,
              keepPlayingDuringTransition: true,
            );
            return;
          }
          final isNowPlaying = state.playing;
          if (isNowPlaying) {
            _transitioning = false;
            unawaited(AndroidPlaybackLocks.setWifiLock(true));
            if (_pendingPostSeekResync &&
                state.processingState == ProcessingState.ready) {
              _schedulePostSeekResync(player, _generation);
            }
          } else if (!_transitioning && !_loading) {
            unawaited(AndroidPlaybackLocks.setWifiLock(false));
          }
          _states.add(
            isNowPlaying
                ? PlaybackEngineState.playing
                : PlaybackEngineState.paused,
          );
          _publish();
        }
      }),
      player.errorStream.listen((_) {
        if (!_disposed && identical(_player, player) && _loaded) {
          _fail(player, '音频播放失败，请重试或切换歌曲');
        }
      }),
    ]);
    try {
      _subscriptions.add(
        player.bufferedPositionStream.listen((buffered) {
          if (!_disposed && identical(_player, player) && _loaded) {
            _lastBufferedPosition = buffered;
            _bufferedPositions.add(buffered);
          }
        }),
      );
    } on Object {
      // Test fakes may not stub bufferedPositionStream.
    }
    return player;
  }

  void _publish({
    service.AudioProcessingState? processingState,
    bool keepPlayingDuringTransition = false,
  }) {
    if (_disposed) return;
    final player = _player;
    final state =
        processingState ??
        (!_loaded || player == null
            ? _loading
                  ? service.AudioProcessingState.loading
                  : service.AudioProcessingState.idle
            : switch (player.processingState) {
                ProcessingState.idle => service.AudioProcessingState.idle,
                ProcessingState.loading => service.AudioProcessingState.loading,
                ProcessingState.buffering =>
                  service.AudioProcessingState.buffering,
                ProcessingState.ready => service.AudioProcessingState.ready,
                ProcessingState.completed =>
                  service.AudioProcessingState.completed,
              });
    final playing =
        keepPlayingDuringTransition ||
        (_loaded &&
            player?.playing == true &&
            state != service.AudioProcessingState.completed);
    final currentPos = _loaded && player != null
        ? player.position
        : Duration.zero;
    final currentBuf = _loaded && player != null
        ? (_playingLocalFile && _lastDuration > Duration.zero
              ? _lastDuration
              : player.bufferedPosition)
        : Duration.zero;
    playbackState.add(
      service.PlaybackState(
        controls: [
          if (_canSkip) service.MediaControl.skipToPrevious,
          playing ? service.MediaControl.pause : service.MediaControl.play,
          if (_canSkip) service.MediaControl.skipToNext,
          service.MediaControl.stop,
          if (_desktopLyricsVisible)
            service.MediaControl.custom(
              androidIcon: 'drawable/ic_lyrics_close_notification',
              label: '关闭桌面歌词',
              name: CustomMediaAction.closeDesktopLyrics,
            ),
        ],
        systemActions: const {service.MediaAction.seek},
        androidCompactActionIndices: _canSkip ? const [0, 1, 2] : const [0],
        processingState: state,
        playing: playing,
        updatePosition: currentPos,
        bufferedPosition: currentBuf,
      ),
    );
  }

  @override
  Future<void> setSourceUrl(String url) =>
      setSource(url, source: MusicSource.qq);

  @override
  Future<void> setSource(
    String url, {
    required MusicSource source,
    Duration? initialPosition,
  }) {
    final uri = Uri.tryParse(url);
    final isFileUri = uri != null && uri.scheme == 'file';
    final isHttpUri =
        uri != null &&
        uri.hasAuthority &&
        const <String>{'http', 'https'}.contains(uri.scheme);
    if (!isFileUri && !isHttpUri) {
      return Future<void>.error(const PlaybackEngineException('音源地址无效'));
    }
    if (_disposed) return Future<void>.value();
    // If a previous load is still blocked in setUrl/setFilePath, dispose it
    // immediately so the stalled native decoder cannot delay or pollute the new
    // track; otherwise keep the healthy AudioPlayer alive to preserve AudioFocus.
    final generation = _invalidate(disposePlayer: _inFlightNativeLoad);
    _loading = true;
    final cancelled = Completer<void>();
    _cancelLoad = cancelled;
    _publish(
      processingState: service.AudioProcessingState.loading,
      keepPlayingDuringTransition: _transitioning,
    );
    return _enqueue(() async {
      if (generation != _generation) return;
      AudioPlayer? player;
      try {
        player = _ensureReusablePlayer();
        final requestedPosition = initialPosition ?? Duration.zero;
        final Future<Duration?> loadFuture;
        _inFlightNativeLoad = true;
        if (isFileUri) {
          final filePath = uri.toFilePath();
          final isIosLocalFlac =
              AppPlatform.current == AppPlatformKind.iOS &&
              filePath.toLowerCase().endsWith('.flac');
          if (isIosLocalFlac) {
            // Local cached raw FLAC on iOS: enable Apple precise timing so CoreAudio
            // honors exact frame positions instead of bitrate-estimating seeks (~10-12s drift).
            loadFuture = player.setAudioSource(
              ProgressiveAudioSource(
                uri,
                options: const ProgressiveAudioSourceOptions(
                  darwinAssetOptions: DarwinAssetOptions(
                    preferPreciseDurationAndTiming: true,
                  ),
                ),
              ),
              initialPosition: requestedPosition > Duration.zero
                  ? requestedPosition
                  : null,
            );
          } else {
            loadFuture = player.setFilePath(
              filePath,
              initialPosition: requestedPosition > Duration.zero
                  ? requestedPosition
                  : null,
            );
          }
        } else {
          final isBackendProxy = _isBackendStreamProxyUri(uri);
          final requestHeaders = isBackendProxy
              ? null
              : <String, String>{
                  'Referer': source.referer,
                  'User-Agent': AppPlatform.networkUserAgent,
                };
          loadFuture = player.setUrl(
            url,
            headers: requestHeaders,
            initialPosition: requestedPosition > Duration.zero
                ? requestedPosition
                : null,
          );
        }
        final duration = await Future.any<Duration?>([
          loadFuture,
          cancelled.future.then<Duration?>((_) => null),
        ]).timeout(loadTimeout);
        _inFlightNativeLoad = false;
        if (!_current(generation, player)) return;
        await player.setVolume(_volume).timeout(commandTimeout);
        if (!_current(generation, player)) return;
        _loaded = true;
        _loading = false;
        _transitioning = false;
        _playingLocalFile = isFileUri;
        _cancelLoad = null;
        _lastPosition = requestedPosition;
        if (duration != null) {
          _lastDuration = duration;
          _durations.add(duration);
          if (isFileUri) {
            _lastBufferedPosition = duration;
            _bufferedPositions.add(duration);
          }
        }
        _positions.add(requestedPosition);
        _states.add(PlaybackEngineState.paused);
        _publish();
      } on Object catch (error) {
        if (_disposed || generation != _generation) return;
        debugPrint(
          'PlaybackEngine setSource failed (${error.runtimeType}): $error',
        );
        if (player != null) _discard(player);
        _loaded = false;
        _loading = false;
        _inFlightNativeLoad = false;
        _transitioning = false;
        _playingLocalFile = false;
        _cancelLoad = null;
        unawaited(AndroidPlaybackLocks.setWifiLock(false));
        _publish();
        final message = switch (error) {
          TimeoutException _ => '音源加载超时，请重试或切换歌曲',
          PlayerException e => '音频加载失败（${e.code}），请重试或切换歌曲',
          _ => '音频加载失败，请重试或检查网络连接',
        };
        throw PlaybackEngineException(message);
      }
    });
  }

  void _fail(AudioPlayer player, String message) {
    _loaded = false;
    _loading = false;
    _transitioning = false;
    _playingLocalFile = false;
    unawaited(AndroidPlaybackLocks.setWifiLock(false));
    _states.addError(PlaybackEngineException(message));
    _states.add(PlaybackEngineState.stopped);
    _discard(player);
    _publish();
  }

  Future<void> _control(Future<void> Function(AudioPlayer) action) {
    final generation = _generation;
    return _enqueue(() async {
      final player = _player;
      if (player == null || !_loaded || generation != _generation) return;
      try {
        await action(player).timeout(commandTimeout);
        if (_current(generation, player)) _publish();
      } on Object {
        if (_current(generation, player)) {
          _fail(player, '播放操作失败，请重试或切换歌曲');
          throw const PlaybackEngineException('播放操作失败，请重试或切换歌曲');
        }
      }
    });
  }

  @override
  Future<void> play() async {
    if (_loading || _disposed) return;
    if (!_loaded && _retry != null) {
      await _retry!();
    } else {
      if (_player?.processingState == ProcessingState.completed) {
        await seek(Duration.zero);
      }
      await resume();
    }
  }

  @override
  Future<void> resume() => _control((player) async {
    final generation = _generation;
    unawaited(AndroidPlaybackLocks.setWifiLock(true));
    if (_mobileAudioSessionConfigured &&
        AppPlatform.current == AppPlatformKind.iOS) {
      try {
        final session = await AudioSession.instance;
        await session.setActive(true);
      } on Object {
        // Continue playback even if session is already active.
      }
    }
    // just_audio play() completes when playback finishes/pauses, not when it
    // begins; awaiting it would block every subsequent command in the queue.
    unawaited(
      player.play().catchError((Object _) {
        if (_current(generation, player)) _fail(player, '音频播放失败，请重试');
      }),
    );
  });

  @override
  Future<void> pause() => _control((player) async {
    _transitioning = false;
    unawaited(AndroidPlaybackLocks.setWifiLock(false));
    await player.pause();
  });

  void _schedulePostSeekResync(AudioPlayer player, int generation) {
    _pendingPostSeekResync = false;
    _postSeekResyncTimer?.cancel();
    _postSeekResyncTimer = Timer(const Duration(milliseconds: 350), () {
      if (!_current(generation, player) || !_loaded) return;
      final actual = player.position;
      _lastPosition = actual;
      _positions.add(actual);
      _publish();
    });
  }

  @override
  Future<void> seek(Duration position) => _control((player) async {
    _completionSent = false;
    _pendingPostSeekResync = AppPlatform.current == AppPlatformKind.iOS;
    _postSeekResyncTimer?.cancel();
    _postSeekResyncTimer = null;
    _lastPosition = position;
    await player.seek(position);
    final actual = player.position;
    _lastPosition = actual;
    _positions.add(actual);
    if (_pendingPostSeekResync &&
        player.playing &&
        player.processingState == ProcessingState.ready) {
      _schedulePostSeekResync(player, _generation);
    }
  });

  @override
  Future<void> setVolume(double volume) {
    _volume = volume.clamp(0, 1);
    return _control((player) => player.setVolume(_volume));
  }

  @override
  Future<void> stop() async {
    if (_disposed) return;
    _transitioning = false;
    _invalidate(disposePlayer: true);
    _loading = false;
    unawaited(AndroidPlaybackLocks.releaseAll());
    _states.add(PlaybackEngineState.stopped);
    _publish();
    await super.stop();
  }

  @override
  Future<void> skipToPrevious() async {
    if (_canSkip) await _previous?.call();
  }

  @override
  Future<void> skipToNext() async {
    if (_canSkip) await _next?.call();
  }

  @override
  Future<dynamic> customAction(
    String name, [
    Map<String, dynamic>? extras,
  ]) async {
    if (name == CustomMediaAction.closeDesktopLyrics) {
      _desktopLyricsVisible = false;
      _publish();
      await _closeDesktopLyrics?.call();
      return null;
    }
    return super.customAction(name, extras);
  }

  @override
  Future<void> onTaskRemoved() async {
    // Keep the media service and MediaSession alive while a queue is loaded.
    if (!_loaded && !_loading) await stop();
  }

  void _discard(AudioPlayer player) {
    if (!identical(_player, player)) return;
    _player = null;
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    unawaited(
      player.dispose().timeout(commandTimeout).catchError((Object _) {}),
    );
  }

  @override
  Future<void> dispose() => _disposal ??= _disposeOnce();
  Future<void> _disposeOnce() async {
    await stop();
    _disposed = true;
    _previous = null;
    _next = null;
    _retry = null;
    _closeDesktopLyrics = null;
    await Future.wait([
      _positions.close(),
      _bufferedPositions.close(),
      _durations.close(),
      _states.close(),
      _completed.close(),
    ]);
  }
}

/// Custom media actions shared with the Android notification and Dart handler.
abstract final class CustomMediaAction {
  /// Close the Android floating desktop lyrics without stopping playback.
  static const String closeDesktopLyrics = 'closeDesktopLyrics';
}
