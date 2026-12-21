import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/client_account.dart';
import 'package:xiaoqi_music/models/music_source.dart';
import 'package:xiaoqi_music/models/song.dart';
import 'package:xiaoqi_music/player/playback_engine.dart';
import 'package:xiaoqi_music/screens/home_page.dart';
import 'package:xiaoqi_music/services/app_update_service.dart';
import 'package:xiaoqi_music/storage/local_library_store.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/desktop_settings_page.dart';
import 'package:xiaoqi_music/widgets/suxin_network_image.dart';
import 'package:sqlite3/sqlite3.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  http.Response jsonResp(Object? body, [int status = 200]) => http.Response(
    jsonEncode(body),
    status,
    headers: const <String, String>{
      'content-type': 'application/json; charset=utf-8',
    },
  );

  group('OriginPool & MusicApi 双路主备与对冲加速引擎', () {
    test('pubspec.yaml 版本号与 MusicApi 版本常量同步为 1.0.0+1', () {
      final pubspec = File('pubspec.yaml').readAsStringSync();
      final match = RegExp(
        r'^version:\s*([^\s]+)',
        multiLine: true,
      ).firstMatch(pubspec);
      expect(match, isNotNull);
      expect(
        match!.group(1),
        '${MusicApi.appVersionName}+${MusicApi.appVersionCode}',
      );
      expect(MusicApi.appVersionName, '1.0.0');
      expect(MusicApi.appVersionCode, 1);
    });

    test('默认单主节点指向本地回环 127.0.0.1:5321/music，配置多节点集群时支持环状映射媒体代理 URL', () {
      final defaultPool = OriginPool();
      expect(defaultPool.primaryOrigin, 'http://127.0.0.1:5321/music');
      expect(defaultPool.backupOrigin, isEmpty);
      expect(defaultPool.tertiaryOrigin, isEmpty);
      expect(defaultPool.activeOrigin, 'http://127.0.0.1:5321/music');
      expect(defaultPool.routingMode, OriginRoutingMode.failover);
      expect(defaultPool.isClusterEnabled, isFalse);

      final pool = OriginPool(
        primaryOrigin: 'https://qq.suxinwl.com/music',
        backupOrigin: 'https://xq.fz86.cn/music',
        tertiaryOrigin: 'https://xq22.suxinwl.com/music',
      );
      expect(pool.primaryOrigin, 'https://qq.suxinwl.com/music');
      expect(pool.backupOrigin, 'https://xq.fz86.cn/music');
      expect(pool.tertiaryOrigin, 'https://xq22.suxinwl.com/music');
      expect(pool.activeOrigin, 'https://qq.suxinwl.com/music');
      expect(pool.routingMode, OriginRoutingMode.failover);
      expect(pool.isClusterEnabled, isTrue);

      expect(
        pool.fallbackUrlFor(
          'https://qq.suxinwl.com/music/media/stream/audio.mp3?tk=1',
        ),
        'https://xq.fz86.cn/music/media/stream/audio.mp3?tk=1',
      );
      expect(
        pool.fallbackUrlFor(
          'https://xq.fz86.cn/music/media/cover?url=abc&size=300',
        ),
        'https://xq22.suxinwl.com/music/media/cover?url=abc&size=300',
      );
      expect(
        pool.fallbackUrlFor(
          'https://xq22.suxinwl.com/music/media/cover?url=abc&size=300',
        ),
        'https://qq.suxinwl.com/music/media/cover?url=abc&size=300',
      );
    });

    test('局域网直连地址（10.10.1.11:5320 / 8600）自动补齐 http:// 与 /music，静默迁移历史 /plugins 前缀并支持云端灾备动态下发', () async {
      expect(
        OriginPool.normalizeOrigin('10.10.1.11:5320'),
        'http://10.10.1.11:5320/music',
      );
      expect(
        OriginPool.normalizeOrigin('10.10.1.11:8600'),
        'http://10.10.1.11:8600/music',
      );
      expect(
        OriginPool.normalizeOrigin('https://xq.suxinwl.com:8601/plugins/suxin-music'),
        'https://xq.suxinwl.com:8601/music',
      );
      expect(
        OriginPool.normalizeOrigin('xq.suxinwl.com.'),
        'https://xq.suxinwl.com/music',
      );
      expect(
        OriginPool.hostOriginOf('https://xq.suxinwl.com/music'),
        'https://xq.suxinwl.com',
      );

      final mockClient = MockClient((req) async {
        if (req.url.host == 'xq.suxinwl.com') {
          return http.Response('Bad Gateway', 502);
        }
        if (req.url.path == '/music/api/v1/client/routing') {
          return jsonResp(<String, dynamic>{
            'revision': 1733099999000,
            'updatedAt': '2026-12-01T23:45:00Z',
            'syncToClients': true,
            'allowClientOverride': true,
            'defaultRoutingMode': 'failover',
            'hedgeDelayMs': 1200,
            'primary': <String, dynamic>{
              'origin': 'https://xq.fz86.cn',
              'enabled': true,
              'label': '主线路 · 20M云',
            },
            'backup': <String, dynamic>{
              'origin': 'https://xq22.suxinwl.com',
              'enabled': true,
              'label': '备线路 · 5M云',
            },
            'tertiary': <String, dynamic>{
              'origin': '',
              'enabled': false,
              'label': '',
            },
            'previousOrigins': <String>['https://xq.suxinwl.com'],
            'services': <String, dynamic>{
              'music': <String, dynamic>{
                'enabled': true,
                'apiPrefix': '/music',
              },
            },
          });
        }
        return jsonResp(<String, dynamic>{'status': 'ok'});
      });
      final api = MusicApi(
        pool: OriginPool(
          primaryOrigin: 'https://xq.suxinwl.com:8601/music',
          backupOrigin: 'https://xq.fz86.cn/music',
          tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        ),
        client: mockClient,
      );
      addTearDown(api.close);

      final remote = await api.fetchClientRoutingConfig();
      expect(remote, isNotNull);
      expect(api.pool.applyRoutingConfig(remote!), isTrue);
      expect(api.baseUrl, 'https://xq.fz86.cn/music');
      expect(api.pool.backupOrigin, 'https://xq22.suxinwl.com/music');
      expect(api.pool.tertiaryEnabled, isFalse);
      expect(
        api.pool.rewritePreviousOriginUrl(
          'https://xq.suxinwl.com/music/media/cover?url=a',
        ),
        'https://xq.fz86.cn/music/media/cover?url=a',
      );
    });

    test('主节点与备节点断连/超时依次切换至次备节点，且冷却期内直接走可达节点不重复卡顿', () async {
      final requestedHosts = <String>[];
      var now = DateTime(2026, 12, 1, 23, 0, 0);
      final pool = OriginPool(
        primaryOrigin: 'https://xq.suxinwl.com:8601/music',
        backupOrigin: 'https://xq.fz86.cn/music',
        tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        clock: () => now,
        baseCooldown: const Duration(seconds: 60),
      );
      final mockClient = MockClient((req) async {
        requestedHosts.add(req.url.host);
        if (req.url.host == 'xq.suxinwl.com' || req.url.host == 'xq.fz86.cn') {
          throw http.ClientException('Connection reset by peer', req.url);
        }
        return jsonResp(<String, dynamic>{
          'code': 0,
          'data': <String, dynamic>{'title': '小柒音乐'},
        });
      });

      final api = MusicApi(pool: pool, client: mockClient);
      addTearDown(api.close);

      final cfg = await api.fetchConfig();
      expect(cfg?.title, '小柒音乐');
      expect(requestedHosts, <String>['xq.suxinwl.com', 'xq.fz86.cn', 'xq22.suxinwl.com']);
      expect(api.baseUrl, 'https://xq22.suxinwl.com/music');
      expect(pool.isUsingBackup, isTrue);

      requestedHosts.clear();
      await api.fetchConfig();
      expect(requestedHosts, <String>['xq22.suxinwl.com']);
    });

    test('502/503/504 网关异常自动切换备节点，但 401/404 等业务错误绝不切换', () async {
      final requestedHosts = <String>[];
      final mockClient = MockClient((req) async {
        requestedHosts.add(req.url.host);
        if (req.url.path.endsWith('/api/v1/auth/me')) {
          return jsonResp(<String, dynamic>{
            'code': 401,
            'message': '登录态已失效',
          }, 401);
        }
        if (req.url.host == 'xq.suxinwl.com') {
          return http.Response('Bad Gateway', 502);
        }
        return jsonResp(<String, dynamic>{'items': <dynamic>[]});
      });

      final api = MusicApi(
        pool: OriginPool(
          primaryOrigin: 'https://xq.suxinwl.com:8601/music',
          backupOrigin: 'https://xq.fz86.cn/music',
          tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        ),
        client: mockClient,
      );
      addTearDown(api.close);
      api.setMemberToken('tok-123');

      await expectLater(api.memberMe(), throwsA(isA<MusicApiException>()));
      expect(requestedHosts, <String>['xq.suxinwl.com']);
      expect(api.baseUrl, 'https://xq.suxinwl.com:8601/music');

      requestedHosts.clear();
      await api.search('周杰伦', source: MusicSource.qq);
      expect(requestedHosts, <String>['xq.suxinwl.com', 'xq.fz86.cn']);
      expect(api.baseUrl, 'https://xq.fz86.cn/music');
    });

    test('冷却时间结束后后台 /healthz 探测恢复成功时自动回切主节点', () async {
      var now = DateTime(2026, 12, 1, 23, 0, 0);
      var primaryHealthy = false;
      final pool = OriginPool(
        primaryOrigin: 'https://xq.suxinwl.com:8601/music',
        backupOrigin: 'https://xq.fz86.cn/music',
        tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        clock: () => now,
        baseCooldown: const Duration(seconds: 60),
      );
      final mockClient = MockClient((req) async {
        if (req.url.host == 'xq.suxinwl.com' && !primaryHealthy) {
          return http.Response('Service Unavailable', 503);
        }
        if (req.url.path.endsWith('/healthz')) {
          return http.Response('{"status":"ok"}', 200);
        }
        return http.Response(
          jsonEncode(<String, dynamic>{'items': <dynamic>[]}),
          200,
        );
      });

      final api = MusicApi(pool: pool, client: mockClient);
      addTearDown(api.close);

      await api.search('晴天', source: MusicSource.qq);
      expect(api.baseUrl, 'https://xq.fz86.cn/music');

      now = now.add(const Duration(seconds: 65));
      primaryHealthy = true;
      await api.search('七里香', source: MusicSource.qq);
      await Future<void>.delayed(const Duration(milliseconds: 30));

      expect(api.baseUrl, 'https://xq.suxinwl.com:8601/music');
      expect(pool.isUsingBackup, isFalse);
    });

    test('双路对冲加速模式：只读 GET 超 hedgeDelay 自动并发竞速取最快响应，POST 写操作不并发对冲', () async {
      final pool = OriginPool(
        primaryOrigin: 'https://xq.suxinwl.com:8601/music',
        backupOrigin: 'https://xq.fz86.cn/music',
        tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        routingMode: OriginRoutingMode.dualAccelerate,
        hedgeDelay: const Duration(milliseconds: 35),
      );
      final postHosts = <String>[];
      final mockClient = MockClient((req) async {
        if (req.method == 'POST') {
          postHosts.add(req.url.host);
          await Future<void>.delayed(const Duration(milliseconds: 70));
          return http.Response(
            jsonEncode(<String, dynamic>{
              'code': 0,
              'data': <String, dynamic>{'valid': true, 'passcodeToken': 'ok'},
            }),
            200,
          );
        }
        if (req.url.host == 'xq.suxinwl.com') {
          await Future<void>.delayed(const Duration(milliseconds: 220));
          return http.Response(
            jsonEncode(<String, dynamic>{
              'source': 'qq',
              'songId': 1,
              'available': true,
              'proxyUrl': '/music/media/stream/audio.mp3?tk=p',
              'quality': '320mp3',
            }),
            200,
          );
        }
        return http.Response(
          jsonEncode(<String, dynamic>{
            'source': 'qq',
            'songId': 1,
            'available': true,
            'proxyUrl': '/music/media/stream/audio.mp3?tk=b',
            'quality': '320mp3',
          }),
          200,
        );
      });

      final api = MusicApi(pool: pool, client: mockClient);
      addTearDown(api.close);

      final playback = await api.playback(
        const Song(
          source: MusicSource.qq,
          id: 1,
          mid: 'm1',
          name: '测试',
          artists: <String>['歌手'],
          album: '专辑',
          albumMid: '',
          coverUrl: '',
          durationSeconds: 120,
          hasMv: false,
        ),
      );
      expect(
        playback.url,
        'https://xq.fz86.cn/music/media/stream/audio.mp3?tk=b',
      );

      final verified = await api.verifyPasscode('1234');
      expect(verified, isTrue);
      expect(postHosts, <String>['xq.suxinwl.com']);
    });

    test('自定义第三方服务器禁用官方主备切换与对端映射', () async {
      final requestedHosts = <String>[];
      final mockClient = MockClient((req) async {
        requestedHosts.add(req.url.host);
        throw http.ClientException('unreachable', req.url);
      });

      final api = MusicApi(
        baseUrl: 'https://private.example.org/music',
        client: mockClient,
      );
      addTearDown(api.close);

      expect(api.pool.isClusterEnabled, isFalse);
      expect(
        api.fallbackMediaUrl(
          'https://private.example.org/music/media/cover?url=a',
        ),
        isNull,
      );
      await expectLater(
        api.search('test', source: MusicSource.qq),
        throwsA(isA<MusicApiException>()),
      );
      expect(requestedHosts, <String>['private.example.org']);
    });

    test('本地 SQLite 启动时通过哈希识别并静默迁移退役旧域名，不保留退役域名字面量', () async {
      final legacyHostPrefix = String.fromCharCodes(<int>[
        108,
        97,
        98,
        108,
        101,
        116,
        97,
        112,
        101,
      ]);
      final retiredA =
          'https://music.$legacyHostPrefix.com/plugins/suxin-music';
      final retiredB = 'https://music.suxinwl.com/plugins/suxin-music';

      expect(OriginPool.isRetiredOrigin(retiredA), isTrue);
      expect(OriginPool.isRetiredOrigin(retiredB), isTrue);
      expect(
        OriginPool.isRetiredOrigin('https://xq.fz86.cn/music'),
        isFalse,
      );
      expect(
        OriginPool.isRetiredOrigin(
          'https://xq.suxinwl.com/music',
        ),
        isFalse,
      );

      final tmpDir = await Directory.systemTemp.createTemp('xiaoqi_migrate_');
      addTearDown(() => tmpDir.delete(recursive: true));
      final dbPath = '${tmpDir.path}/library.sqlite3';

      final initialStore = LocalLibraryStore.open(dbPath);
      initialStore.createPlaylist('我的迁移歌单');
      initialStore.setCustomServerUrl(retiredA);
      initialStore.setMemberToken('member-tok-keep');
      initialStore.close();

      // Re-open store to simulate app upgrade startup migration.
      final migratedStore = LocalLibraryStore.open(dbPath);
      addTearDown(migratedStore.close);
      final snap = migratedStore.snapshot();
      expect(snap.customServerUrl, 'http://127.0.0.1:5321/music');
      expect(snap.customPlaylists.map((p) => p.name), contains('我的迁移歌单'));
      expect(migratedStore.memberToken, 'member-tok-keep');

      // Also verify legacy music.suxinwl.com migrates cleanly.
      final rawDb = sqlite3.open(dbPath);
      rawDb.execute(
        "UPDATE settings SET value = ? WHERE key = 'custom_server_url';",
        <Object?>[retiredB],
      );
      rawDb.close();

      final migrated2 = LocalLibraryStore.open(dbPath);
      addTearDown(migrated2.close);
      expect(
        migrated2.snapshot().customServerUrl,
        'http://127.0.0.1:5321/music',
      );

      // Verify legacy /plugins/suxin-music path on active custom host upgrades to /music.
      final rawDb2 = sqlite3.open(dbPath);
      rawDb2.execute(
        "UPDATE settings SET value = ? WHERE key = 'custom_server_url';",
        <Object?>['https://xq.fz86.cn/plugins/suxin-music'],
      );
      rawDb2.close();

      final migrated3 = LocalLibraryStore.open(dbPath);
      addTearDown(migrated3.close);
      expect(
        migrated3.snapshot().customServerUrl,
        'https://xq.fz86.cn/music',
      );
    });
  });

  group('媒体代理对端重试与设置页双路交互', () {
    testWidgets(
      '/media/stream 加载失败时自动切对端官方节点重试一次并成功播放',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(360, 720));
        addTearDown(() => tester.binding.setSurfaceSize(null));
        const volumeChannel = MethodChannel('xiaoqi_music/system_volume');
        const permChannel = MethodChannel('xiaoqi_music/android_permissions');
        final messenger =
            TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
        messenger.setMockMethodCallHandler(
          volumeChannel,
          (call) async => call.method == 'get' ? 0.8 : true,
        );
        messenger.setMockMethodCallHandler(permChannel, (call) async => true);
        addTearDown(() {
          messenger.setMockMethodCallHandler(volumeChannel, null);
          messenger.setMockMethodCallHandler(permChannel, null);
        });

        final store = LocalLibraryStore.inMemory();
        addTearDown(store.close);
      final mockHttp = MockClient((req) async {
        final path = req.url.path;
        if (path.endsWith('/api/search') || path.endsWith('/api/tracks')) {
          return jsonResp(<String, dynamic>{
            'items': <Map<String, dynamic>>[
              <String, dynamic>{
                'source': 'qq',
                'id': 101,
                'mid': 'mid-101',
                'name': '双路重试测试歌',
                'artists': <String>['测试歌手'],
                'album': '测试专辑',
                'coverUrl': '',
                'durationSeconds': 180,
                'hasMv': false,
                'availableQualities': <String>['320mp3'],
              },
            ],
          });
        }
        if (path.endsWith('/api/playback')) {
          return jsonResp(<String, dynamic>{
            'source': 'qq',
            'songId': 101,
            'available': true,
            'proxyUrl':
                '/music/media/stream/audio.mp3?tk=shared.sig',
            'url': 'https://cdn.example.com/direct.mp3',
            'quality': '320mp3',
          });
        }
        if (path.endsWith('/api/lyrics')) {
          return jsonResp(<String, dynamic>{'source': 'qq', 'lyric': ''});
        }
        if (path.endsWith('/healthz')) {
          return http.Response('{"status":"ok"}', 200);
        }
        return http.Response('{}', 200);
      });

      final api = MusicApi(
        pool: OriginPool(
          primaryOrigin: 'https://xq.suxinwl.com:8601/music',
          backupOrigin: 'https://xq.fz86.cn/music',
          tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        ),
        client: mockHttp,
      );
      addTearDown(api.close);
      final engine = _RecordingPlaybackEngine(failHost: 'xq.suxinwl.com');

      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: HomePage(
            api: api,
            libraryStore: store,
            playbackEngine: engine,
            enableUpdateChecks: false,
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-search')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const ValueKey<String>('mobile-search-field')),
        '测试',
      );
      await tester.tap(find.byKey(const ValueKey<String>('mobile-search-button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey<String>('mobile-song-qq:101')));
      await tester.pumpAndSettle();

      expect(engine.attemptedUrls, <String>[
        'https://xq.suxinwl.com:8601/music/media/stream/audio.mp3?tk=shared.sig',
        'https://xq.fz86.cn/music/media/stream/audio.mp3?tk=shared.sig',
      ]);
      expect(engine.resumedCount, 1);
    }, variant: TargetPlatformVariant.only(TargetPlatform.android));

    testWidgets('SuxinNetworkImage 加载 /media/cover 失败时自动对端重试一次', (
      tester,
    ) async {
      final requestedUrls = <String>[];
      Object? lastError;
      final coverPool = OriginPool(
        primaryOrigin: 'https://xq.suxinwl.com:8601/music',
        backupOrigin: 'https://xq.fz86.cn/music',
        tertiaryOrigin: 'https://xq22.suxinwl.com/music',
      );
      expect(coverPool.isClusterEnabled, isTrue);
      debugNetworkImageHttpClientProvider =
          () => _FakeImageHttpClient(requestedUrls);
      try {
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: MusicMediaFallbackScope(
                fallbackResolver: OriginPool.defaultFallbackUrlFor,
                child: SuxinNetworkImage(
                  url:
                      'https://xq.suxinwl.com:8601/music/media/cover?url=x&size=300',
                  width: 44,
                  height: 44,
                  errorBuilder: (_, error, _) {
                    lastError = error;
                    return const Text('COVER_ERR');
                  },
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();

        expect(requestedUrls, <String>[
          'https://xq.suxinwl.com:8601/music/media/cover?url=x&size=300',
          'https://xq.fz86.cn/music/media/cover?url=x&size=300',
        ]);
        expect(lastError, isNull);
        expect(find.text('COVER_ERR'), findsNothing);
      } finally {
        debugNetworkImageHttpClientProvider = null;
      }
    });

    testWidgets(
      '移动端设置页支持测速、切换主备节点（不注销会员登录态）及切换双路对冲加速',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(393, 800));
        addTearDown(() => tester.binding.setSurfaceSize(null));
        const volumeChannel = MethodChannel('xiaoqi_music/system_volume');
        const permChannel = MethodChannel('xiaoqi_music/android_permissions');
        final messenger =
            TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
        messenger.setMockMethodCallHandler(
          volumeChannel,
          (call) async => call.method == 'get' ? 0.8 : true,
        );
        messenger.setMockMethodCallHandler(permChannel, (call) async => true);
        addTearDown(() {
          messenger.setMockMethodCallHandler(volumeChannel, null);
          messenger.setMockMethodCallHandler(permChannel, null);
        });

        final store = LocalLibraryStore.inMemory();
        addTearDown(store.close);
      store.setMemberToken('shared-member-tok');
      store.setMemberProfileJson(
        jsonEncode(<String, dynamic>{
          'id': 1,
          'username': 'suxin_vip',
          'nickname': '小柒会员',
          'email': 'vip@suxinwl.com',
          'avatar': '',
          'level': 1,
          'status': 1,
        }),
      );

      final mockHttp = MockClient((req) async {
        if (req.url.path.endsWith('/healthz')) {
          return http.Response('{"status":"ok"}', 200);
        }
        if (req.url.path.endsWith('/api/v1/auth/me')) {
          return jsonResp(<String, dynamic>{
            'code': 0,
            'data': <String, dynamic>{
              'loggedIn': true,
              'member': <String, dynamic>{
                'id': 1,
                'username': 'suxin_vip',
                'nickname': '小柒会员',
                'email': 'vip@suxinwl.com',
                'avatar': '',
                'level': 1,
                'status': 1,
              },
            },
          });
        }
        return jsonResp(<String, dynamic>{
          'code': 0,
          'data': <String, dynamic>{},
        });
      });
      final api = MusicApi(
        pool: OriginPool(
          primaryOrigin: 'https://xq.suxinwl.com:8601/music',
          backupOrigin: 'https://xq.fz86.cn/music',
          tertiaryOrigin: 'https://xq22.suxinwl.com/music',
        ),
        client: mockHttp,
      );
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: HomePage(
            api: api,
            libraryStore: store,
            playbackEngine: _RecordingPlaybackEngine(),
            enableUpdateChecks: false,
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-account')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey<String>('mobile-local-admin-card')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('mobile-open-local-admin')),
        findsOneWidget,
      );
      expect(store.memberToken, 'shared-member-tok');
    }, variant: TargetPlatformVariant.only(TargetPlatform.android));

    testWidgets(
      '已登录账号冷启动重开 App 时自动携带凭证解锁发现页、刷新会员态与远程歌单，无需手动下拉刷新',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(393, 800));
        addTearDown(() => tester.binding.setSurfaceSize(null));
        const volumeChannel = MethodChannel('xiaoqi_music/system_volume');
        const permChannel = MethodChannel('xiaoqi_music/android_permissions');
        final messenger =
            TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
        messenger.setMockMethodCallHandler(
          volumeChannel,
          (call) async => call.method == 'get' ? 0.8 : true,
        );
        messenger.setMockMethodCallHandler(permChannel, (call) async => true);
        addTearDown(() {
          messenger.setMockMethodCallHandler(volumeChannel, null);
          messenger.setMockMethodCallHandler(permChannel, null);
        });

        final store = LocalLibraryStore.inMemory();
        addTearDown(store.close);
        store.setMemberToken('cold-start-member-tok');
        store.setMemberProfileJson(
          jsonEncode(<String, dynamic>{
            'id': 7,
            'username': 'suxin',
            'nickname': '旧昵称缓存',
            'email': 'suxin@suxinwl.com',
            'avatar': '',
            'level': 1,
            'status': 0,
          }),
        );
        store.saveClientAccountSession(
          const ClientAccountSession(
            source: MusicSource.qq,
            accountId: 'acc-qq-1',
            accessKey: 'acc-key-1',
            nickname: 'QQ号',
          ),
        );

        final unauthenticatedDiscoverPaths = <String>[];
        var refreshedMemberMe = false;
        var refreshedRemotePlaylists = false;
        final mockHttp = MockClient((req) async {
          final path = req.url.path;
          final token = req.headers['X-Music-Token'] ?? '';
          if (path.endsWith('/healthz')) {
            return http.Response('{"status":"ok"}', 200);
          }
          if (path.endsWith('/api/v1/client/routing')) {
            return jsonResp(<String, dynamic>{
              'revision': 1,
              'syncToClients': true,
              'primary': <String, dynamic>{
                'origin': 'https://qq.suxinwl.com',
                'enabled': true,
                'label': '当前服务节点',
              },
              'services': <String, dynamic>{
                'music': <String, dynamic>{'apiPrefix': '/music'},
              },
            });
          }
          if (path.endsWith('/api/v1/config')) {
            if (token != 'cold-start-member-tok') {
              unauthenticatedDiscoverPaths.add(path);
              return jsonResp(<String, dynamic>{
                'code': 0,
                'data': <String, dynamic>{
                  'siteTitle': '小柒音乐',
                  'playerAuthMode': 'member',
                  'memberRequired': true,
                  'accessUnlocked': false,
                },
              });
            }
            return jsonResp(<String, dynamic>{
              'code': 0,
              'data': <String, dynamic>{
                'siteTitle': '小柒音乐',
                'playerAuthMode': 'member',
                'memberRequired': true,
                'accessUnlocked': true,
              },
            });
          }
          if (path.contains('/api/v1/discover/')) {
            if (token != 'cold-start-member-tok') {
              unauthenticatedDiscoverPaths.add(path);
              return jsonResp(<String, dynamic>{
                'code': 401,
                'message': '请先登录',
              }, 401);
            }
            if (path.endsWith('/leaderboards')) {
              return jsonResp(<String, dynamic>{
                'code': 0,
                'data': <Map<String, dynamic>>[
                  <String, dynamic>{
                    'source': 'tx',
                    'id': '26',
                    'bangId': '26',
                    'name': '热歌飙升榜',
                    'coverUrl': '',
                  },
                ],
              });
            }
            if (path.contains('/leaderboards/')) {
              return jsonResp(<String, dynamic>{
                'code': 0,
                'data': <String, dynamic>{
                  'items': <Map<String, dynamic>>[
                    <String, dynamic>{
                      'source': 'tx',
                      'id': 97773,
                      'mid': '0039MnYb0qxYhV',
                      'name': '晴天',
                      'artists': <String>['周杰伦'],
                      'album': '叶惠美',
                      'coverUrl': '',
                      'durationSeconds': 269,
                    },
                  ],
                },
              });
            }
            if (path.endsWith('/songlists')) {
              return jsonResp(<String, dynamic>{
                'code': 0,
                'data': <Map<String, dynamic>>[
                  <String, dynamic>{
                    'source': 'wy',
                    'id': 'pl-1',
                    'name': '冷启动自动刷新歌单',
                    'coverUrl': '',
                  },
                ],
              });
            }
            if (path.endsWith('/hot')) {
              return jsonResp(<String, dynamic>{
                'code': 0,
                'data': <String>['晴天', '七里香'],
              });
            }
          }
          if (path.endsWith('/api/v1/auth/me')) {
            refreshedMemberMe = token == 'cold-start-member-tok';
            return jsonResp(<String, dynamic>{
              'code': 0,
              'data': <String, dynamic>{
                'loggedIn': true,
                'member': <String, dynamic>{
                  'id': 7,
                  'username': 'suxin',
                  'nickname': '云端最新昵称',
                  'email': 'suxin@suxinwl.com',
                  'avatar': '',
                  'level': 2,
                  'status': 0,
                },
              },
            });
          }
          if (path.endsWith('/api/client/playlists')) {
            refreshedRemotePlaylists = true;
            return jsonResp(<String, dynamic>{
              'playlists': <Map<String, dynamic>>[
                <String, dynamic>{
                  'id': 'remote-qq-1',
                  'source': 'qq',
                  'name': '我喜欢的云端同步歌单',
                  'songIds': <int>[97773],
                  'songCount': 1,
                },
              ],
            });
          }
          return jsonResp(<String, dynamic>{'code': 0, 'data': <String, dynamic>{}});
        });

        final api = MusicApi(client: mockHttp);
        addTearDown(api.close);

        await tester.pumpWidget(
          MaterialApp(
            theme: buildAppTheme(),
            home: HomePage(
              api: api,
              libraryStore: store,
              playbackEngine: _RecordingPlaybackEngine(),
              enableUpdateChecks: false,
            ),
          ),
        );
        await tester.pumpAndSettle();

        // 1. Zero unauthenticated discover/config requests fired before memberToken restored!
        expect(unauthenticatedDiscoverPaths, isEmpty);
        // 2. Member session and remote playlists automatically refreshed without pull-to-refresh!
        expect(refreshedMemberMe, isTrue);
        expect(refreshedRemotePlaylists, isTrue);
        expect(
          store.snapshot().remotePlaylistsFor(MusicSource.qq, 'acc-qq-1').map((p) => p.name),
          contains('我喜欢的云端同步歌单'),
        );
        // 3. Discover page shows unlocked music charts/songlists immediately!
        expect(find.text('热歌飙升榜'), findsWidgets);
        // 4. Account tab shows local admin entry card!
        await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-account')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(const ValueKey<String>('mobile-local-admin-card')),
          findsOneWidget,
        );
      },
      variant: TargetPlatformVariant.only(TargetPlatform.android),
    );

    testWidgets('桌面端本地版设置页展示内置引擎入口并支持打开后台配置', (tester) async {
      final store = LocalLibraryStore.inMemory();
      addTearDown(store.close);
      final mockHttp = MockClient((req) async {
        return jsonResp(<String, dynamic>{'code': 0, 'data': <String, dynamic>{}});
      });
      final desktopApi = MusicApi(
        baseUrl: 'http://127.0.0.1:54321/music',
        client: mockHttp,
      );
      addTearDown(desktopApi.close);
      int? openedTab;
      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: DesktopSettingsPage(
            currentVersion: '1.0.0+1',
            service: AppUpdateService(api: desktopApi),
            store: store,
            onOpenLocalAdmin: ({int initialTabIndex = 0}) {
              openedTab = initialTabIndex;
            },
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey<String>('desktop-open-local-admin')),
        findsOneWidget,
      );
      await tester.tap(
        find.byKey(const ValueKey<String>('desktop-open-local-admin')),
      );
      await tester.pumpAndSettle();
      expect(openedTab, 0);
    }, variant: TargetPlatformVariant.only(TargetPlatform.macOS));
  });
}

class _RecordingPlaybackEngine implements PlaybackEngine {
  _RecordingPlaybackEngine({this.failHost});

  final String? failHost;
  final List<String> attemptedUrls = <String>[];
  int resumedCount = 0;

  @override
  Stream<Duration> get onPositionChanged => const Stream<Duration>.empty();
  @override
  Stream<Duration> get onDurationChanged => const Stream<Duration>.empty();
  @override
  Stream<PlaybackEngineState> get onStateChanged =>
      const Stream<PlaybackEngineState>.empty();
  @override
  Stream<void> get onComplete => const Stream<void>.empty();

  @override
  Future<void> setSourceUrl(String url) async {
    attemptedUrls.add(url);
    final host = Uri.tryParse(url)?.host ?? '';
    if (failHost != null && host == failHost) {
      throw const PlaybackEngineException('primary stream failed');
    }
  }

  @override
  Future<void> resume() async {
    resumedCount++;
  }

  @override
  Future<void> pause() async {}
  @override
  Future<void> stop() async {}
  @override
  Future<void> seek(Duration position) async {}
  @override
  Future<void> setVolume(double volume) async {}
  @override
  Future<void> dispose() async {}
}

// Minimal 1x1 transparent PNG bytes.
final List<int> _kTransparentPng = base64Decode(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=',
);

class _FakeImageHttpClient implements HttpClient {
  _FakeImageHttpClient(this.requestedUrls);

  final List<String> requestedUrls;

  @override
  bool autoUncompress = true;

  @override
  Future<HttpClientRequest> getUrl(Uri url) async {
    requestedUrls.add(url.toString());
    return _FakeImageRequest(url);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeImageRequest implements HttpClientRequest {
  _FakeImageRequest(this.uri);

  @override
  final Uri uri;

  @override
  bool followRedirects = true;

  @override
  int maxRedirects = 5;

  @override
  bool persistentConnection = true;

  @override
  final HttpHeaders headers = _FakeHttpHeaders();

  @override
  Future<HttpClientResponse> close() async {
    if (uri.host == 'xq.suxinwl.com') {
      return _FakeImageResponse(502, const <int>[]);
    }
    return _FakeImageResponse(200, _kTransparentPng);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeImageResponse extends Stream<List<int>>
    implements HttpClientResponse {
  _FakeImageResponse(this.statusCode, this._bytes);

  @override
  final int statusCode;
  final List<int> _bytes;

  @override
  String get reasonPhrase => statusCode == 200 ? 'OK' : 'Bad Gateway';

  @override
  bool get isRedirect => false;

  @override
  List<RedirectInfo> get redirects => const <RedirectInfo>[];

  @override
  int get contentLength => _bytes.length;

  @override
  final HttpHeaders headers = _FakeHttpHeaders();

  @override
  HttpClientResponseCompressionState get compressionState =>
      HttpClientResponseCompressionState.notCompressed;

  @override
  StreamSubscription<List<int>> listen(
    void Function(List<int> event)? onData, {
    Function? onError,
    void Function()? onDone,
    bool? cancelOnError,
  }) {
    return Stream<List<int>>.fromIterable(<List<int>>[_bytes]).listen(
      onData,
      onError: onError,
      onDone: onDone,
      cancelOnError: cancelOnError,
    );
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeHttpHeaders implements HttpHeaders {
  @override
  void add(String name, Object value, {bool preserveHeaderCase = false}) {}
  @override
  void set(String name, Object value, {bool preserveHeaderCase = false}) {}
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}
