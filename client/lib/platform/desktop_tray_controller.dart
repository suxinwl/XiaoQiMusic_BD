import 'dart:async';

/// 移动端无系统托盘时的空实现，保留统一调用接口避免桌面依赖。
class DesktopTrayController {
  DesktopTrayController({
    required this.onTogglePlayback,
    required this.onPrevious,
    required this.onNext,
    required this.onToggleDesktopLyrics,
    required this.onOpenSettings,
  });

  final Future<void> Function() onTogglePlayback;
  final Future<void> Function() onPrevious;
  final Future<void> Function() onNext;
  final Future<void> Function() onToggleDesktopLyrics;
  final Future<void> Function() onOpenSettings;

  Future<void> initialize() async {}
  void updatePlaybackState({required bool playing}) {}
  void updateDesktopLyricsVisible({required bool visible}) {}
  Future<void> showWindow() async {}
  Future<void> hideWindow() async {}
  Future<void> toggleWindow() async {}
  Future<void> dispose() async {}
}
