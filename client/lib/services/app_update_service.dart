import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:package_info_plus/package_info_plus.dart';
import 'package:path_provider/path_provider.dart';

import '../api/music_api.dart';
import '../models/app_update.dart';
import '../platform/app_platform.dart';

/// 安装器启动结果。
enum UpdateInstallStatus { installerOpened, permissionRequired }

/// 下载并启动安装器后的结果。
class AppUpdateInstallResult {
  const AppUpdateInstallResult({required this.status, required this.filePath});

  final UpdateInstallStatus status;
  final String filePath;
}

/// 客户端更新检查、镜像下载与安装器启动（支持 Android/iOS 标准与自定义双变体）。
class AppUpdateService {
  AppUpdateService({required this.api, http.Client? client})
    : _client = client ?? http.Client(),
      _ownsClient = client == null;

  final MusicApi api;
  final http.Client _client;
  final bool _ownsClient;
  PackageInfo? _packageInfo;

  static const MethodChannel _installerChannel = MethodChannel(
    'xiaoqi_music/update_installer',
  );

  String get platformName => switch (AppPlatform.current) {
    AppPlatformKind.macOS => 'macos',
    AppPlatformKind.windows => 'windows',
    AppPlatformKind.android =>
      MusicApi.isCustomServerBuild ? 'android-custom' : 'android',
    AppPlatformKind.iOS =>
      MusicApi.isCustomServerBuild ? 'ios-custom' : 'ios',
    _ => 'unsupported',
  };

  /// 读取当前安装包版本。
  Future<String> currentVersionLabel() async {
    try {
      final info = await _loadPackageInfo();
      return info.buildNumber.isEmpty
          ? info.version
          : '${info.version}+${info.buildNumber}';
    } on Object {
      return '${MusicApi.appVersionName}+${MusicApi.appVersionCode}';
    }
  }

  /// 向后端检查更新。
  Future<AppUpdateInfo> check() async {
    if (platformName == 'unsupported') {
      throw const AppUpdateException('当前平台不支持自动更新');
    }
    final info = await _loadPackageInfo();
    final build = int.tryParse(info.buildNumber) ?? 1;
    return api.checkAppUpdate(platform: platformName, buildNumber: build);
  }

  /// 按后端返回顺序尝试下载地址，成功后启动对应平台安装器。
  Future<AppUpdateInstallResult> downloadAndInstall(
    AppUpdateInfo update, {
    void Function(double? progress)? onProgress,
  }) async {
    if (!update.available || update.urls.isEmpty) {
      throw const AppUpdateException('没有可下载的安装包地址');
    }
    if (AppPlatform.current == AppPlatformKind.iOS) {
      throw const AppUpdateException(
        'iOS 请在 SideStore / LiveContainer 中刷新软件源：https://ipa.suxinwl.com/Suxin5320/source.json',
      );
    }
    final directory = await _updateDirectory();
    final extension = switch (AppPlatform.current) {
      AppPlatformKind.android => 'apk',
      AppPlatformKind.windows => 'exe',
      AppPlatformKind.macOS => 'dmg',
      _ => throw const AppUpdateException('当前平台不支持自动更新'),
    };
    final destination = File(
      '${directory.path}${Platform.pathSeparator}xiaoqi-music-${update.buildNumber}.$extension',
    );
    if (await destination.exists()) {
      try {
        return await _launchInstaller(destination);
      } on Object {
        try {
          await destination.delete();
        } on Object {
          // ignore
        }
      }
    }
    final errors = <String>[];
    for (final rawURL in update.urls) {
      final uri = Uri.tryParse(rawURL.trim());
      if (uri == null ||
          !uri.hasAuthority ||
          (uri.scheme != 'https' && uri.scheme != 'http')) {
        errors.add('地址无效：$rawURL');
        continue;
      }
      try {
        await _download(uri, destination, onProgress: onProgress);
        return await _launchInstaller(destination);
      } on Object catch (error) {
        errors.add('${uri.host}: ${_message(error)}');
        try {
          if (await destination.exists()) await destination.delete();
        } on Object {
          // ignore
        }
      }
    }
    throw AppUpdateException(
      errors.isEmpty ? '所有下载地址均不可用' : '所有下载地址均失败：${errors.join('；')}',
    );
  }

  Future<PackageInfo> _loadPackageInfo() async =>
      _packageInfo ??= await PackageInfo.fromPlatform();

  Future<Directory> _updateDirectory() async {
    final temporary = await getTemporaryDirectory();
    final directory = Directory(
      '${temporary.path}${Platform.pathSeparator}xiaoqi-music-updates',
    );
    if (!await directory.exists()) {
      await directory.create(recursive: true);
    }
    return directory;
  }

  Future<void> _download(
    Uri uri,
    File destination, {
    void Function(double? progress)? onProgress,
  }) async {
    final request = http.Request('GET', uri);
    request.headers['User-Agent'] = AppPlatform.networkUserAgent;
    final response = await _client
        .send(request)
        .timeout(const Duration(seconds: 40));
    if (response.statusCode < 200 || response.statusCode >= 300) {
      await response.stream.drain<void>();
      throw AppUpdateException('HTTP ${response.statusCode}');
    }
    final contentType = response.headers['content-type']?.toLowerCase() ?? '';
    if (contentType.contains('text/html') ||
        contentType.contains('application/json')) {
      await response.stream.drain<void>();
      throw const AppUpdateException('下载地址返回的是网页而不是安装包');
    }
    final total = response.contentLength;
    final partial = File('${destination.path}.part');
    if (await partial.exists()) await partial.delete();
    final sink = partial.openWrite();
    var received = 0;
    try {
      await for (final chunk in response.stream.timeout(
        const Duration(seconds: 40),
      )) {
        sink.add(chunk);
        received += chunk.length;
        onProgress?.call(total != null && total > 0 ? received / total : null);
      }
      await sink.flush();
    } finally {
      await sink.close();
    }
    if (received == 0) {
      await partial.delete();
      throw const AppUpdateException('下载文件为空');
    }
    if (await destination.exists()) await destination.delete();
    await partial.rename(destination.path);
    onProgress?.call(1);
  }

  Future<AppUpdateInstallResult> _launchInstaller(File file) async {
    switch (AppPlatform.current) {
      case AppPlatformKind.android:
        final result = await _installerChannel
            .invokeMethod<String>('installApk', {'path': file.path})
            .timeout(const Duration(seconds: 20));
        if (result == 'permission_required') {
          return AppUpdateInstallResult(
            status: UpdateInstallStatus.permissionRequired,
            filePath: file.path,
          );
        }
        if (result != 'launched') {
          throw const AppUpdateException('无法启动 Android 安装器');
        }
        return AppUpdateInstallResult(
          status: UpdateInstallStatus.installerOpened,
          filePath: file.path,
        );
      case AppPlatformKind.windows:
        await Process.start(file.path, const <String>[
          '/SILENT',
          '/CLOSEAPPLICATIONS',
        ], mode: ProcessStartMode.detached);
        return AppUpdateInstallResult(
          status: UpdateInstallStatus.installerOpened,
          filePath: file.path,
        );
      case AppPlatformKind.macOS:
        await Process.start('open', <String>[
          file.path,
        ], mode: ProcessStartMode.detached);
        return AppUpdateInstallResult(
          status: UpdateInstallStatus.installerOpened,
          filePath: file.path,
        );
      default:
        throw const AppUpdateException('当前平台不支持自动更新');
    }
  }

  String _message(Object error) {
    if (error is AppUpdateException) return error.message;
    if (error is TimeoutException) return '下载超时';
    if (error is PlatformException) return error.message ?? '安装器启动失败';
    return error.toString();
  }

  void close() {
    if (_ownsClient) _client.close();
  }
}

class AppUpdateException implements Exception {
  const AppUpdateException(this.message);
  final String message;
  @override
  String toString() => message;
}
