import 'playback_engine.dart';
import 'android_playback_engine.dart';
import 'audioplayers_playback_engine.dart';
import '../platform/app_platform.dart';

/// 创建当前平台默认的音频播放引擎（Android / iOS 统一使用 just_audio + AudioService + AudioSession 后台常驻保活）。
PlaybackEngine createPlaybackEngine() => switch (AppPlatform.current) {
  AppPlatformKind.android || AppPlatformKind.iOS => androidPlaybackEngine(),
  _ => AudioplayersPlaybackEngine(),
};
