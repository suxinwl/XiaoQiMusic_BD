import 'mv_playback_driver.dart';

/// 移动端不包含 Windows 专属 media_kit 视频依赖，回退到 UnsupportedMvPlaybackDriver。
class MediaKitMvPlaybackDriver extends UnsupportedMvPlaybackDriver {}
