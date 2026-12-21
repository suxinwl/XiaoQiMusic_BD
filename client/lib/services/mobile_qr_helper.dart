import 'package:flutter/services.dart';

import '../platform/app_platform.dart';

/// 移动端原生能力桥接：保存登录二维码到系统相册 + 唤起对应音乐 App。
///
/// 桌面端或单测环境没有注册原生通道时会安全降级返回 false，不抛出未捕获异常。
class MobileQrHelper {
  MobileQrHelper._();

  static const MethodChannel _channel = MethodChannel('xiaoqi_music/app_launcher');

  /// 将二维码 PNG 字节写入系统相册（Android MediaStore / iOS Photos）。
  static Future<bool> saveQrImageToGallery(
    Uint8List pngBytes, {
    String filename = 'xiaoqi_music_qr.png',
  }) async {
    if (!AppPlatform.isMobile || pngBytes.isEmpty) return false;
    try {
      final ok = await _channel.invokeMethod<bool>(
        'saveImageToGallery',
        <String, Object?>{
          'bytes': pngBytes,
          'filename': filename,
        },
      );
      return ok == true;
    } on Object {
      return false;
    }
  }

  /// 尝试通过 URL Scheme 或 Android 包名唤起对应官方 App（手机 QQ / 网易云 / 酷狗 / 抖音）。
  static Future<bool> launchExternalApp({
    required List<String> uris,
    List<String> androidPackages = const <String>[],
  }) async {
    if (!AppPlatform.isMobile) return false;
    try {
      final ok = await _channel.invokeMethod<bool>(
        'launchApp',
        <String, Object?>{
          'uris': uris,
          'packages': androidPackages,
        },
      );
      return ok == true;
    } on Object {
      return false;
    }
  }
}
