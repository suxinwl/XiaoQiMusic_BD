import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'local_admin_api.dart';
import 'xiaoqi_core_ffi.dart';

/// 管理进程内嵌 Go 音乐引擎的全局生命周期、回环地址同步与后台唤醒重绑。
class LocalCoreService extends ChangeNotifier {
  LocalCoreService._({XiaoqiCoreBridge? bridge}) : _bridge = bridge;

  static final LocalCoreService instance = LocalCoreService._();

  /// 测试用构造器（可注入模拟桥接器，不触碰真实动态库）。
  factory LocalCoreService.forTesting({
    required XiaoqiCoreBridge bridge,
    LocalCoreEngineStatus? initialStatus,
  }) {
    final svc = LocalCoreService._(bridge: bridge);
    if (initialStatus != null) {
      svc._status = initialStatus;
    }
    return svc;
  }

  XiaoqiCoreBridge? _bridge;
  LocalCoreEngineStatus _status = const LocalCoreEngineStatus();
  bool _starting = false;
  String? _lastError;
  final List<void Function(LocalCoreEngineStatus status)> _endpointListeners =
      <void Function(LocalCoreEngineStatus status)>[];

  LocalCoreEngineStatus get status => _status;
  bool get isRunning => _status.ok && _status.running && _status.port > 0;
  bool get isStarting => _starting;
  String? get lastError => _lastError;
  String get baseUrl => _status.baseUrl;
  String get adminBaseUrl => _status.adminBaseUrl;
  String get adminToken => _status.adminToken;

  /// 创建绑定当前运行期回环地址与令牌的管理后台 API 客户端。
  LocalAdminApi createAdminApi() {
    return LocalAdminApi(
      adminBaseUrlProvider: () => _status.adminBaseUrl,
      adminTokenProvider: () => _status.adminToken,
      publicBaseUrlProvider: () => _status.baseUrl,
    );
  }

  void addEndpointListener(void Function(LocalCoreEngineStatus status) cb) {
    _endpointListeners.add(cb);
  }

  void removeEndpointListener(void Function(LocalCoreEngineStatus status) cb) {
    _endpointListeners.remove(cb);
  }

  Future<LocalCoreEngineStatus> start({String? overrideDataDir}) async {
    if (isRunning) return _status;
    if (_starting) {
      // Wait briefly if another caller initiated startup.
      for (var i = 0; i < 60 && _starting; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      return _status;
    }

    _starting = true;
    _lastError = null;
    notifyListeners();

    try {
      String dataDir = overrideDataDir?.trim() ?? '';
      if (dataDir.isEmpty) {
        final support = await getApplicationSupportDirectory();
        final dir = Directory('${support.path}${Platform.pathSeparator}xiaoqi_local_core');
        await dir.create(recursive: true);
        dataDir = dir.path;
      }

      _bridge ??= FfiXiaoqiCoreBridge();
      final result = _bridge!.start(
        dataDir: dataDir,
        enableBackground: true,
      );
      _status = result;
      if (!result.ok || !result.running) {
        _lastError = result.error.isNotEmpty ? result.error : '本地音乐核心启动失败';
      } else {
        _notifyEndpointChanged();
      }
      return _status;
    } on Object catch (e) {
      _lastError = e.toString();
      _status = LocalCoreEngineStatus(ok: false, running: false, error: _lastError!);
      return _status;
    } finally {
      _starting = false;
      notifyListeners();
    }
  }

  /// App 从后台切回前台时校验回环监听（主要应对 iOS 挂起回收套接字）。
  Future<LocalCoreEngineStatus> ensureListener() async {
    if (_bridge == null || !isRunning) {
      return start();
    }
    try {
      final prevPort = _status.port;
      final next = _bridge!.ensureListener();
      if (next.ok && next.running && next.port > 0) {
        _status = next;
        _lastError = null;
        if (next.port != prevPort) {
          _notifyEndpointChanged();
        }
        notifyListeners();
      }
      return _status;
    } on Object catch (e) {
      _lastError = e.toString();
      notifyListeners();
      return _status;
    }
  }

  Future<({bool ok, LanShareStatus lanShare, String error})> setLanShare({
    required bool enabled,
    int port = 5321,
  }) async {
    if (_bridge == null || !isRunning) {
      return (
        ok: false,
        lanShare: const LanShareStatus(),
        error: '本地引擎尚未启动',
      );
    }
    final res = _bridge!.setLanShare(enabled: enabled, port: port);
    if (res.ok) {
      _status = _bridge!.status();
      notifyListeners();
    }
    return res;
  }

  void stop() {
    if (_bridge == null) return;
    try {
      _status = _bridge!.stop();
    } on Object {
      // Best-effort shutdown.
    }
    notifyListeners();
  }

  void _notifyEndpointChanged() {
    for (final cb in List<void Function(LocalCoreEngineStatus)>.from(
      _endpointListeners,
    )) {
      try {
        cb(_status);
      } on Object {
        // Ignore subscriber error.
      }
    }
  }
}
