import 'app_platform.dart';
import 'mv_playback_driver.dart';
import 'video_player_mv_playback_driver.dart';

/// 创建当前平台的 MV 播放驱动（Android / iOS / macOS 统一使用 video_player）。
MvPlaybackDriver createMvPlaybackDriver() {
  return switch (AppPlatform.current) {
    AppPlatformKind.macOS ||
    AppPlatformKind.android ||
    AppPlatformKind.iOS => VideoPlayerMvPlaybackDriver(),
    _ => UnsupportedMvPlaybackDriver(),
  };
}
