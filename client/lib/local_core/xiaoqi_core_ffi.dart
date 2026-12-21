import 'dart:convert';
import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';

/// 桌面端可选局域网共享服务状态（仅暴露 /music/*，绝不暴露 /admin/*）。
class LanShareStatus {
  const LanShareStatus({
    this.enabled = false,
    this.port = 5321,
    this.addresses = const <String>[],
    this.playerUrls = const <String>[],
    this.subsonicUrls = const <String>[],
  });

  final bool enabled;
  final int port;
  final List<String> addresses;
  final List<String> playerUrls;
  final List<String> subsonicUrls;

  factory LanShareStatus.fromJson(Map<String, dynamic>? json) {
    if (json == null) return const LanShareStatus();
    List<String> strList(Object? raw) {
      if (raw is! List) return const <String>[];
      return raw.map((e) => e.toString()).where((e) => e.isNotEmpty).toList();
    }

    return LanShareStatus(
      enabled: json['enabled'] == true,
      port: int.tryParse(json['port']?.toString() ?? '') ?? 5321,
      addresses: strList(json['addresses']),
      playerUrls: strList(json['playerUrls']),
      subsonicUrls: strList(json['subsonicUrls']),
    );
  }
}

/// 进程内嵌 Go 核心引擎的运行态快照。
class LocalCoreEngineStatus {
  const LocalCoreEngineStatus({
    this.ok = false,
    this.running = false,
    this.port = 0,
    this.baseUrl = '',
    this.adminBaseUrl = '',
    this.adminToken = '',
    this.dataDir = '',
    this.dbPath = '',
    this.platform = '',
    this.startedAt = 0,
    this.lanShare = const LanShareStatus(),
    this.error = '',
  });

  final bool ok;
  final bool running;
  final int port;
  final String baseUrl;
  final String adminBaseUrl;
  final String adminToken;
  final String dataDir;
  final String dbPath;
  final String platform;
  final int startedAt;
  final LanShareStatus lanShare;
  final String error;

  factory LocalCoreEngineStatus.fromJson(Map<String, dynamic> json) {
    final lanRaw = json['lanShare'];
    return LocalCoreEngineStatus(
      ok: json['ok'] == true,
      running: json['running'] == true,
      port: int.tryParse(json['port']?.toString() ?? '') ?? 0,
      baseUrl: json['baseUrl']?.toString() ?? '',
      adminBaseUrl: json['adminBaseUrl']?.toString() ?? '',
      adminToken: json['adminToken']?.toString() ?? '',
      dataDir: json['dataDir']?.toString() ?? '',
      dbPath: json['dbPath']?.toString() ?? '',
      platform: json['platform']?.toString() ?? '',
      startedAt: int.tryParse(json['startedAt']?.toString() ?? '') ?? 0,
      lanShare: LanShareStatus.fromJson(
        lanRaw is Map ? Map<String, dynamic>.from(lanRaw) : null,
      ),
      error: json['error']?.toString() ?? '',
    );
  }
}

/// 本地引擎原生桥接抽象（便于单元测试注入模拟实现）。
abstract class XiaoqiCoreBridge {
  LocalCoreEngineStatus start({
    required String dataDir,
    String publicDir = '',
    int preferredPort = 0,
    bool enableBackground = true,
  });

  LocalCoreEngineStatus ensureListener();

  LocalCoreEngineStatus status();

  ({bool ok, LanShareStatus lanShare, String error}) setLanShare({
    required bool enabled,
    int port = 5321,
  });

  LocalCoreEngineStatus stop();
}

typedef _StartNative = Pointer<Utf8> Function(Pointer<Utf8>);
typedef _StartDart = Pointer<Utf8> Function(Pointer<Utf8>);
typedef _NoArgNative = Pointer<Utf8> Function();
typedef _NoArgDart = Pointer<Utf8> Function();
typedef _FreeNative = Void Function(Pointer<Utf8>);
typedef _FreeDart = void Function(Pointer<Utf8>);

/// 四端统一的 `dart:ffi` Go 核心桥接实现：
/// - Windows: `xiaoqi_core.dll`
/// - macOS: `libxiaoqi_core.dylib`
/// - Android: `libxiaoqi_core.so`
/// - iOS: 静态链接入 Runner 的 `XiaoqiCore.xcframework`（通过 `DynamicLibrary.process()`）
class FfiXiaoqiCoreBridge implements XiaoqiCoreBridge {
  FfiXiaoqiCoreBridge({DynamicLibrary? library})
    : _lib = library ?? _openLibrary() {
    _startFn = _lib.lookupFunction<_StartNative, _StartDart>('XiaoqiCoreStart');
    _ensureListenerFn = _lib.lookupFunction<_NoArgNative, _NoArgDart>(
      'XiaoqiCoreEnsureListener',
    );
    _statusFn = _lib.lookupFunction<_NoArgNative, _NoArgDart>(
      'XiaoqiCoreStatus',
    );
    _setLanShareFn = _lib.lookupFunction<_StartNative, _StartDart>(
      'XiaoqiCoreSetLanShare',
    );
    _stopFn = _lib.lookupFunction<_NoArgNative, _NoArgDart>('XiaoqiCoreStop');
    _freeFn = _lib.lookupFunction<_FreeNative, _FreeDart>(
      'XiaoqiCoreFreeString',
    );
  }

  final DynamicLibrary _lib;
  late final _StartDart _startFn;
  late final _NoArgDart _ensureListenerFn;
  late final _NoArgDart _statusFn;
  late final _StartDart _setLanShareFn;
  late final _NoArgDart _stopFn;
  late final _FreeDart _freeFn;

  static DynamicLibrary _openLibrary() {
    if (Platform.isIOS) {
      return DynamicLibrary.process();
    }
    if (Platform.isAndroid) {
      return DynamicLibrary.open('libxiaoqi_core.so');
    }
    if (Platform.isWindows) {
      final exeDir = File(Platform.resolvedExecutable).parent.path;
      final candidates = <String>[
        '$exeDir\\xiaoqi_core.dll',
        'xiaoqi_core.dll',
      ];
      Object? lastErr;
      for (final cand in candidates) {
        try {
          return DynamicLibrary.open(cand);
        } on Object catch (e) {
          lastErr = e;
        }
      }
      throw StateError('无法加载本地音乐核心引擎 xiaoqi_core.dll: $lastErr');
    }
    if (Platform.isMacOS) {
      final exeDir = File(Platform.resolvedExecutable).parent.path;
      final candidates = <String>[
        '$exeDir/../Frameworks/libxiaoqi_core.dylib',
        'libxiaoqi_core.dylib',
      ];
      Object? lastErr;
      for (final cand in candidates) {
        try {
          return DynamicLibrary.open(cand);
        } on Object catch (e) {
          lastErr = e;
        }
      }
      try {
        return DynamicLibrary.process();
      } on Object catch (e) {
        throw StateError('无法加载本地音乐核心引擎 libxiaoqi_core.dylib: $lastErr / $e');
      }
    }
    return DynamicLibrary.open('libxiaoqi_core.so');
  }

  Map<String, dynamic> _decodeAndFree(Pointer<Utf8> ptr) {
    if (ptr == nullptr) {
      return <String, dynamic>{'ok': false, 'error': 'native returned null'};
    }
    try {
      final raw = ptr.toDartString();
      final decoded = jsonDecode(raw);
      if (decoded is Map) {
        return Map<String, dynamic>.from(decoded);
      }
      return <String, dynamic>{'ok': false, 'error': 'invalid json payload'};
    } on Object catch (e) {
      return <String, dynamic>{'ok': false, 'error': e.toString()};
    } finally {
      _freeFn(ptr);
    }
  }

  @override
  LocalCoreEngineStatus start({
    required String dataDir,
    String publicDir = '',
    int preferredPort = 0,
    bool enableBackground = true,
  }) {
    final payload = jsonEncode(<String, dynamic>{
      'dataDir': dataDir,
      if (publicDir.isNotEmpty) 'publicDir': publicDir,
      if (preferredPort > 0) 'preferredPort': preferredPort,
      'enableBackground': enableBackground,
    });
    final cPayload = payload.toNativeUtf8();
    try {
      final map = _decodeAndFree(_startFn(cPayload));
      return LocalCoreEngineStatus.fromJson(map);
    } finally {
      calloc.free(cPayload);
    }
  }

  @override
  LocalCoreEngineStatus ensureListener() {
    return LocalCoreEngineStatus.fromJson(_decodeAndFree(_ensureListenerFn()));
  }

  @override
  LocalCoreEngineStatus status() {
    return LocalCoreEngineStatus.fromJson(_decodeAndFree(_statusFn()));
  }

  @override
  ({bool ok, LanShareStatus lanShare, String error}) setLanShare({
    required bool enabled,
    int port = 5321,
  }) {
    final payload = jsonEncode(<String, dynamic>{
      'enabled': enabled,
      'port': port,
    });
    final cPayload = payload.toNativeUtf8();
    try {
      final map = _decodeAndFree(_setLanShareFn(cPayload));
      final lanRaw = map['lanShare'];
      return (
        ok: map['ok'] == true,
        lanShare: LanShareStatus.fromJson(
          lanRaw is Map ? Map<String, dynamic>.from(lanRaw) : null,
        ),
        error: map['error']?.toString() ?? '',
      );
    } finally {
      calloc.free(cPayload);
    }
  }

  @override
  LocalCoreEngineStatus stop() {
    return LocalCoreEngineStatus.fromJson(_decodeAndFree(_stopFn()));
  }
}
