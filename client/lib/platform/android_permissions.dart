import 'package:flutter/services.dart';

const MethodChannel _channel = MethodChannel('xiaoqi_music/android_permissions');

/// Requests notification permission on Android 13 and newer.
///
/// Older Android versions and unsupported hosts return without changing app
/// startup. Foreground playback notifications still require the user to keep
/// notifications enabled in system settings.
Future<bool> requestAndroidNotificationPermission() async {
  try {
    return await _channel.invokeMethod<bool>('requestNotificationPermission') ??
        false;
  } on MissingPluginException {
    // Desktop and test hosts do not register the Android channel.
    return true;
  } on PlatformException {
    // Permission denial must not block audio service initialization.
    return false;
  }
}

/// 返回系统是否允许当前应用展示通知。
Future<bool> androidNotificationsEnabled() async {
  try {
    return await _channel.invokeMethod<bool>('notificationsEnabled') ?? true;
  } on MissingPluginException {
    return true;
  } on PlatformException {
    return false;
  }
}

/// 打开当前应用的通知设置；ColorOS 等系统可在此开启通知和媒体控制。
Future<void> openAndroidNotificationSettings() async {
  try {
    await _channel.invokeMethod<void>('openNotificationSettings');
  } on MissingPluginException {
    return;
  } on PlatformException {
    return;
  }
}

/// 返回应用是否已经获得 Android 悬浮窗权限。
Future<bool> androidOverlayPermissionGranted() async {
  try {
    return await _channel.invokeMethod<bool>('overlayPermissionGranted') ??
        false;
  } on MissingPluginException {
    return false;
  } on PlatformException {
    return false;
  }
}

/// 打开当前应用的 Android 悬浮窗权限设置页。
Future<void> openAndroidOverlaySettings() async {
  try {
    await _channel.invokeMethod<void>('openOverlaySettings');
  } on MissingPluginException {
    return;
  } on PlatformException {
    return;
  }
}

/// 返回应用是否已加入 Android 忽略电池优化白名单（防止息屏后台播放被系统误杀）。
Future<bool> androidBatteryOptimizationIgnored() async {
  try {
    return await _channel.invokeMethod<bool>('batteryOptimizationIgnored') ??
        true;
  } on MissingPluginException {
    return true;
  } on PlatformException {
    return false;
  }
}

/// 请求将应用加入 Android 忽略电池优化白名单。
Future<void> requestAndroidIgnoreBatteryOptimization() async {
  try {
    await _channel.invokeMethod<void>('requestIgnoreBatteryOptimization');
  } on MissingPluginException {
    return;
  } on PlatformException {
    return;
  }
}

/// 打开当前应用的 Android 系统详情页（便于国产 ROM 开启允许自启动与后台加锁）。
Future<void> openAndroidAppDetailsSettings() async {
  try {
    await _channel.invokeMethod<void>('openAppDetailsSettings');
  } on MissingPluginException {
    return;
  } on PlatformException {
    return;
  }
}
