import 'playback_engine.dart';

/// 移动端不包含 Windows 专属 media_kit 原生依赖，此占位类仅保留符号兼容。
class MediaKitPlaybackEngine implements PlaybackEngine {
  @override
  Stream<Duration> get onPositionChanged => const Stream<Duration>.empty();
  @override
  Stream<Duration> get onDurationChanged => const Stream<Duration>.empty();
  @override
  Stream<PlaybackEngineState> get onStateChanged =>
      const Stream<PlaybackEngineState>.empty();
  @override
  Stream<void> get onComplete => const Stream<void>.empty();
  @override
  Future<void> setSourceUrl(String url) async =>
      throw const PlaybackEngineException('当前平台不支持 media_kit 引擎');
  @override
  Future<void> pause() async {}
  @override
  Future<void> resume() async {}
  @override
  Future<void> stop() async {}
  @override
  Future<void> seek(Duration position) async {}
  @override
  Future<void> setVolume(double volume) async {}
  @override
  Future<void> dispose() async {}
}
