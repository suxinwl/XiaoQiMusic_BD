import 'package:flutter/services.dart';

import 'app_platform.dart';

/// iOS 16.1+ 原生 ActivityKit / WidgetKit 灵动岛双语实时歌词桥接。
///
/// 按 V1.3.5 策略在设置页默认关闭（恢复系统单一锁屏播控卡与原生动态呼吸波纹），
/// 用户开启开关后即启动灵动岛紧凑态实时滚动歌词与展开双语进度卡片。
class IosLiveActivityLyrics {
  IosLiveActivityLyrics._();

  static const MethodChannel _channel = MethodChannel(
    'xiaoqi_music/live_activity_lyrics',
  );

  static bool get isSupported => AppPlatform.current == AppPlatformKind.iOS;

  static Future<void> update({
    required String songTitle,
    required String artist,
    required String lyric,
    required String translation,
    required bool isPlaying,
    required double progress,
    required int accentColor,
  }) async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<bool>('update', <String, Object?>{
        'songTitle': songTitle,
        'artist': artist,
        'lyric': lyric,
        'translation': translation,
        'isPlaying': isPlaying,
        'progress': progress.clamp(0.0, 1.0),
        'accentColor': accentColor,
      });
    } on Object {
      // Gracefully ignore on iOS < 16.1 or unit test environments.
    }
  }

  static Future<void> end() async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<bool>('end');
    } on Object {
      // Ignore missing channel or already-ended Live Activity.
    }
  }
}
