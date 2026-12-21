import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:xiaoqi_music/admin/admin_console_page.dart';
import 'package:xiaoqi_music/local_core/local_admin_api.dart';
import 'package:xiaoqi_music/local_core/local_core_service.dart';
import 'package:xiaoqi_music/local_core/xiaoqi_core_ffi.dart';

class _FakeBridge implements XiaoqiCoreBridge {
  int port = 54321;
  bool running = false;
  bool lanEnabled = false;
  int lanPort = 5321;

  @override
  LocalCoreEngineStatus start({
    required String dataDir,
    String publicDir = '',
    int preferredPort = 0,
    bool enableBackground = true,
  }) {
    running = true;
    return status();
  }

  @override
  LocalCoreEngineStatus ensureListener() {
    port = 54322;
    return status();
  }

  @override
  LocalCoreEngineStatus status() {
    return LocalCoreEngineStatus(
      ok: true,
      running: running,
      port: port,
      baseUrl: 'http://127.0.0.1:$port/music',
      adminBaseUrl: 'http://127.0.0.1:$port/admin/xiaoqimusic',
      adminToken: 'test-local-token-xyz',
      dataDir: '/tmp/xiaoqi_local_test',
      dbPath: '/tmp/xiaoqi_local_test/xiaoqi_core.sqlite3',
      platform: 'test/amd64',
      startedAt: 1700000000,
      lanShare: LanShareStatus(
        enabled: lanEnabled,
        port: lanPort,
        addresses: lanEnabled ? <String>['http://192.168.1.10:$lanPort/music'] : const <String>[],
      ),
    );
  }

  @override
  ({bool ok, LanShareStatus lanShare, String error}) setLanShare({
    required bool enabled,
    int port = 5321,
  }) {
    lanEnabled = enabled;
    lanPort = port;
    return (ok: true, lanShare: status().lanShare, error: '');
  }

  @override
  LocalCoreEngineStatus stop() {
    running = false;
    return status();
  }
}

void main() {
  test('LocalCoreService lifecycle & listener recovery notifies endpoint listeners', () async {
    final bridge = _FakeBridge();
    final svc = LocalCoreService.forTesting(bridge: bridge);
    final seenPorts = <int>[];
    svc.addEndpointListener((st) => seenPorts.add(st.port));

    final started = await svc.start(overrideDataDir: '/tmp/test');
    expect(started.running, isTrue);
    expect(started.port, 54321);
    expect(seenPorts, <int>[54321]);

    final recovered = await svc.ensureListener();
    expect(recovered.port, 54322);
    expect(seenPorts, <int>[54321, 54322]);

    final lan = await svc.setLanShare(enabled: true, port: 5399);
    expect(lan.ok, isTrue);
    expect(lan.lanShare.enabled, isTrue);
    expect(lan.lanShare.port, 5399);

    svc.stop();
    expect(svc.isRunning, isFalse);
  });

  test('LocalAdminApi sends X-Local-Admin-Token and decodes overview/backup/lan', () async {
    final seenTokens = <String>[];
    final client = MockClient((req) async {
      seenTokens.add(req.headers['X-Local-Admin-Token'] ?? '');
      if (req.url.path.endsWith('/overview')) {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{
              'dbDialect': 'sqlite',
              'uptimeSec': 120,
              'accounts': <String, dynamic>{'total': 3, 'valid': 3, 'vip': 2, 'poolEnabled': 3, 'poolValid': 3},
              'sources': <String, dynamic>{'total': 1, 'enabled': 1, 'healthy': 1},
              'lxScripts': <String, dynamic>{'sandboxEnabled': false, 'total': 0, 'enabled': 0},
              'cache': <String, dynamic>{'totalBytes': 1048576, 'audioFiles': 2, 'coverFiles': 5},
              'resolve': <String, dynamic>{'successRate': 98.5, 'total24h': 40, 'avgLatencyMs': 180, 'hourlyBuckets': <dynamic>[]},
            },
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      if (req.url.path.endsWith('/backup/export')) {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{
              'filename': 'test.xqbackup',
              'content': '{"magic":"XIAOQI_LOCAL_BACKUP_V1"}',
              'size': 34,
            },
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      return http.Response('{"code":0,"message":"ok","data":{}}', 200);
    });

    final api = LocalAdminApi(
      adminBaseUrlProvider: () => 'http://127.0.0.1:54321/admin/xiaoqimusic',
      adminTokenProvider: () => 'secret-local-token',
      publicBaseUrlProvider: () => 'http://127.0.0.1:54321/music',
      client: client,
    );

    final ov = await api.getOverview();
    expect(ov['dbDialect'], 'sqlite');
    final exp = await api.exportBackup('StrongPass123');
    expect(exp['filename'], 'test.xqbackup');
    expect(seenTokens, <String>['secret-local-token', 'secret-local-token']);
    api.dispose();
  });

  testWidgets('LocalAdminConsolePage renders overview and switches tabs', (tester) async {
    final bridge = _FakeBridge();
    final svc = LocalCoreService.forTesting(bridge: bridge);
    await svc.start(overrideDataDir: '/tmp/test');

    final client = MockClient((req) async {
      if (req.url.path.endsWith('/overview')) {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{
              'uptimeSec': 300,
              'accounts': <String, dynamic>{'total': 2, 'valid': 2, 'vip': 1, 'poolEnabled': 2, 'poolValid': 2},
              'sources': <String, dynamic>{'total': 1, 'enabled': 1, 'healthy': 1},
              'lxScripts': <String, dynamic>{'sandboxEnabled': false, 'total': 0, 'enabled': 0},
              'cache': <String, dynamic>{'totalBytes': 2048, 'audioFiles': 1, 'coverFiles': 2},
              'resolve': <String, dynamic>{'successRate': 100.0, 'total24h': 10, 'avgLatencyMs': 120, 'hourlyBuckets': <dynamic>[]},
            },
          }),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path.endsWith('/accounts')) {
        return http.Response(
          jsonEncode(<String, dynamic>{'code': 0, 'message': 'ok', 'data': <dynamic>[]}),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path.endsWith('/local/lan-share')) {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{'enabled': false, 'port': 5321},
          }),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      return http.Response(
        '{"code":0,"message":"ok","data":{}}',
        200,
        headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
      );
    });

    final api = LocalAdminApi(
      adminBaseUrlProvider: () => svc.adminBaseUrl,
      adminTokenProvider: () => svc.adminToken,
      publicBaseUrlProvider: () => svc.baseUrl,
      client: client,
    );

    tester.view.physicalSize = const Size(1200, 820);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        home: LocalAdminConsolePage(coreService: svc, adminApi: api),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.textContaining('本地内置 Go 音乐引擎'), findsOneWidget);
    expect(find.textContaining('127.0.0.1:54321'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey<String>('admin-nav-accounts')));
    await tester.pumpAndSettle();
    expect(find.text('六平台账号登录与号池接入'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey<String>('admin-nav-backup')));
    await tester.pumpAndSettle();
    expect(find.textContaining('跨设备加密配置备份'), findsOneWidget);
  });

  testWidgets('AdminSourcesTab supports custom remote Zero-JS sync URL and pull', (tester) async {
    final bridge = _FakeBridge();
    final svc = LocalCoreService.forTesting(bridge: bridge);
    await svc.start(overrideDataDir: '/tmp/test');

    String savedUrl =
        'https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/config/zero_js_sources.json';
    String? pulledUrl;
    String? pulledMode;

    final client = MockClient((req) async {
      if (req.url.path.endsWith('/sources/remote-sync/config') &&
          req.method == 'GET') {
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{
              'url': savedUrl,
              'defaultUrl': savedUrl,
              'presets': <Map<String, String>>[
                <String, String>{'label': 'GitHub Raw（默认）', 'url': savedUrl},
                <String, String>{
                  'label': 'jsDelivr 加速镜像',
                  'url':
                      'https://cdn.jsdelivr.net/gh/suxinwl/XiaoQiMusic_BD@main/config/zero_js_sources.json',
                },
              ],
              'autoSyncOnStart': false,
              'lastSyncedAt': 0,
              'lastStatus': '',
            },
          }),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path.endsWith('/sources/remote-sync/pull') &&
          req.method == 'POST') {
        final body = jsonDecode(req.body) as Map<String, dynamic>;
        pulledUrl = body['url']?.toString();
        pulledMode = body['mode']?.toString();
        savedUrl = pulledUrl ?? savedUrl;
        return http.Response(
          jsonEncode(<String, dynamic>{
            'code': 0,
            'message': 'ok',
            'data': <String, dynamic>{
              'origin': 'remote',
              'inserted': 12,
              'updated': 0,
              'removed': 0,
              'statusText': '同步成功（远端拉取）：新增 12，更新 0，删除 0',
            },
          }),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path.endsWith('/sources')) {
        return http.Response(
          jsonEncode(<String, dynamic>{'code': 0, 'message': 'ok', 'data': <dynamic>[]}),
          200,
          headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
        );
      }
      return http.Response(
        '{"code":0,"message":"ok","data":{}}',
        200,
        headers: <String, String>{'content-type': 'application/json; charset=utf-8'},
      );
    });

    final api = LocalAdminApi(
      adminBaseUrlProvider: () => svc.adminBaseUrl,
      adminTokenProvider: () => svc.adminToken,
      publicBaseUrlProvider: () => svc.baseUrl,
      client: client,
    );

    tester.view.physicalSize = const Size(1200, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        home: LocalAdminConsolePage(
          coreService: svc,
          adminApi: api,
          initialTabIndex: 3,
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey<String>('zerojs-remote-sync-card')), findsOneWidget);
    await tester.enterText(
      find.byKey(const ValueKey<String>('zerojs-sync-url-field')),
      'https://example.com/custom/zero_js.json',
    );
    await tester.tap(find.byKey(const ValueKey<String>('zerojs-sync-mode-replace')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey<String>('zerojs-sync-pull-btn')));
    await tester.pumpAndSettle();

    expect(pulledUrl, 'https://example.com/custom/zero_js.json');
    expect(pulledMode, 'replace');
    expect(tester.takeException(), isNull);
  });
}
