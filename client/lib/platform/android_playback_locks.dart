import 'package:flutter/services.dart';

import 'app_platform.dart';

/// Android 后台播放按需 WifiLock 与切歌过渡 WakeLock 桥接。
///
/// 非 Android 平台或单测环境无原生通道时静默降级，绝不抛出未捕获异常。
class AndroidPlaybackLocks {
  AndroidPlaybackLocks._();

  static const MethodChannel _channel = MethodChannel(
    'xiaoqi_music/playback_locks',
  );

  static bool _wifiHeld = false;

  /// 播放态开启低延迟 WifiLock，暂停或停止时释放以节省电量。
  static Future<void> setWifiLock(bool active) async {
    if (AppPlatform.current != AppPlatformKind.android) return;
    if (_wifiHeld == active) return;
    _wifiHeld = active;
    try {
      await _channel.invokeMethod<bool>('setWifiLock', <String, Object?>{
        'active': active,
      });
    } on Object {
      // Ignore missing platform channel in unit tests or unsupported ROMs.
    }
  }

  /// 切歌或自然播完过渡期间获取短时 PARTIAL_WAKE_LOCK（默认 20 秒），
  /// 避免息屏智能省电冻结下一曲解析与起播。
  static Future<void> acquireTransitionWakeLock({
    Duration duration = const Duration(seconds: 20),
  }) async {
    if (AppPlatform.current != AppPlatformKind.android) return;
    try {
      await _channel.invokeMethod<bool>(
        'acquireTransitionWakeLock',
        <String, Object?>{'durationMs': duration.inMilliseconds},
      );
    } on Object {
      // Ignore missing platform channel.
    }
  }

  /// 显式停止或销毁播放引擎时释放所有系统锁。
  static Future<void> releaseAll() async {
    _wifiHeld = false;
    if (AppPlatform.current != AppPlatformKind.android) return;
    try {
      await _channel.invokeMethod<bool>('releaseAll');
    } on Object {
      // Ignore missing platform channel.
    }
  }
}
