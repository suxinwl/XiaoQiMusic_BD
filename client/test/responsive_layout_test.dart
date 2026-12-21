import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/platform/app_platform.dart';
import 'package:xiaoqi_music/player/playback_engine.dart';
import 'package:xiaoqi_music/screens/home_page.dart';
import 'package:xiaoqi_music/storage/local_library_store.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/library_sidebar.dart';
import 'package:xiaoqi_music/widgets/lyrics_panel.dart';
import 'package:xiaoqi_music/widgets/player_bar.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const volumeChannel = MethodChannel('xiaoqi_music/system_volume');
  const permissionsChannel = MethodChannel('xiaoqi_music/android_permissions');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  setUp(() {
    messenger.setMockMethodCallHandler(volumeChannel, (call) async {
      return call.method == 'get' ? 0.6 : true;
    });
    messenger.setMockMethodCallHandler(permissionsChannel, (call) async {
      return switch (call.method) {
        'notificationsEnabled' => true,
        'batteryOptimizationIgnored' => true,
        'overlayPermissionGranted' => false,
        _ => true,
      };
    });
  });

  tearDown(() {
    messenger.setMockMethodCallHandler(volumeChannel, null);
    messenger.setMockMethodCallHandler(permissionsChannel, null);
  });

  group('AppPlatform 自适应布局断点矩阵', () {
    test('手机（竖屏、横屏、600×900 窄折叠）始终使用手机 4-Tab 布局', () {
      for (final kind in const <AppPlatformKind>[
        AppPlatformKind.android,
        AppPlatformKind.iOS,
      ]) {
        for (final size in const <Size>[
          Size(360, 720),
          Size(393, 852),
          Size(450, 800),
          Size(600, 900),
          Size(740, 360),
          Size(844, 390),
        ]) {
          expect(
            AppPlatform.useDesktopWorkspace(size, kind: kind),
            isFalse,
            reason: '$kind $size 应保留手机端 UI',
          );
        }
      }
    });

    test('iPad 与 Android Pad 自动切换 PC 多栏工作台（竖屏 2 栏、横屏 3 栏）', () {
      // iPad / Android Pad 竖屏 -> 2 栏工作台（常驻侧栏 + 主面板，歌词抽屉折叠）
      for (final (kind, size) in const <(AppPlatformKind, Size)>[
        (AppPlatformKind.iOS, Size(768, 1024)),
        (AppPlatformKind.android, Size(800, 1280)),
      ]) {
        expect(AppPlatform.useDesktopWorkspace(size, kind: kind), isTrue);
        expect(AppPlatform.showPermanentSidebar(size, kind: kind), isTrue);
        expect(AppPlatform.showInlineLyricsPanel(size, kind: kind), isFalse);
      }

      // MuMu Pad 横屏 (1067×600) & iPad Pro 横屏 (1194×834) -> 3 栏工作台
      for (final (kind, size) in const <(AppPlatformKind, Size)>[
        (AppPlatformKind.android, Size(1067, 600)),
        (AppPlatformKind.iOS, Size(1194, 834)),
      ]) {
        expect(AppPlatform.useDesktopWorkspace(size, kind: kind), isTrue);
        expect(AppPlatform.showPermanentSidebar(size, kind: kind), isTrue);
        expect(AppPlatform.showInlineLyricsPanel(size, kind: kind), isTrue);
      }
    });

    test('Windows / macOS 桌面端按窗口宽度渐进折叠三栏/两栏/抽屉', () {
      expect(
        AppPlatform.useDesktopWorkspace(
          const Size(600, 860),
          kind: AppPlatformKind.windows,
        ),
        isTrue,
      );
      expect(
        AppPlatform.showPermanentSidebar(
          const Size(600, 860),
          kind: AppPlatformKind.windows,
        ),
        isFalse,
      );
      expect(
        AppPlatform.showPermanentSidebar(
          const Size(900, 760),
          kind: AppPlatformKind.macOS,
        ),
        isTrue,
      );
      expect(
        AppPlatform.showInlineLyricsPanel(
          const Size(900, 760),
          kind: AppPlatformKind.macOS,
        ),
        isFalse,
      );
      expect(
        AppPlatform.showInlineLyricsPanel(
          const Size(1280, 800),
          kind: AppPlatformKind.windows,
        ),
        isTrue,
      );
    });
  });

  testWidgets(
    'Android 手机尺寸 (450×800) 渲染 4-Tab 手机界面',
    (tester) async {
      await _setSize(tester, const Size(450, 800));
      final store = LocalLibraryStore.inMemory();
      final api = MusicApi(
        baseUrl: 'http://music.test',
        client: MockClient(_mockResponse),
      );
      addTearDown(store.close);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: HomePage(
            api: api,
            libraryStore: store,
            playbackEngine: _NoopEngine(),
            enableUpdateChecks: false,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const ValueKey<String>('mobile-bottom-navigation')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('mobile-discover-page')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('desktop-workspace-root')),
        findsNothing,
      );
      expect(tester.takeException(), isNull);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.android),
  );

  testWidgets(
    'Android MuMu Pad 横屏 (1067×600) 自动切换三栏 PC 工作台且无溢出',
    (tester) async {
      await _setSize(tester, const Size(1067, 600));
      final store = LocalLibraryStore.inMemory();
      final api = MusicApi(
        baseUrl: 'http://music.test',
        client: MockClient(_mockResponse),
      );
      addTearDown(store.close);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: MediaQuery(
            data: const MediaQueryData(
              size: Size(1067, 600),
              padding: EdgeInsets.only(top: 24),
            ),
            child: HomePage(
              api: api,
              libraryStore: store,
              playbackEngine: _NoopEngine(),
              enableUpdateChecks: false,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // 3-column PC workspace active even with 24dp Android status bar SafeArea
      expect(
        find.byKey(const ValueKey<String>('desktop-workspace-root')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('mobile-bottom-navigation')),
        findsNothing,
      );
      expect(find.byType(LibrarySidebar), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('desktop-discover-page')),
        findsOneWidget,
      );
      expect(find.byType(LyricsPanel), findsOneWidget);
      expect(find.byType(PlayerBar), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('player-volume')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('sidebar-open-local-admin')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('open-local-admin')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('open-settings')),
        findsOneWidget,
      );
      // Inline lyrics visible -> drawer trigger hidden
      expect(find.byKey(const ValueKey<String>('open-lyrics')), findsNothing);

      // Search switches center panel from Discover -> Search results cleanly
      await tester.enterText(
        find.byKey(const ValueKey<String>('search-field')),
        '晴天',
      );
      await tester.tap(find.byKey(const ValueKey<String>('search-button')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey<String>('search-song-qq:101')),
        findsOneWidget,
      );

      // Click back to Discover in sidebar
      await tester.tap(find.byKey(const ValueKey<String>('sidebar-discover')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey<String>('desktop-discover-page')),
        findsOneWidget,
      );

      // Open Settings on Android Pad shows tablet mobile features card
      await tester.tap(find.byKey(const ValueKey<String>('open-settings')));
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey<String>('tablet-mobile-features-card')),
        220,
        scrollable: find.byType(Scrollable).last,
      );
      expect(
        find.byKey(const ValueKey<String>('tablet-mobile-features-card')),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.android),
  );

  testWidgets(
    'iPad 竖屏 (768×1024) 渲染两栏工作台与折叠歌词按钮且无溢出',
    (tester) async {
      await _setSize(tester, const Size(768, 1024));
      final store = LocalLibraryStore.inMemory();
      final api = MusicApi(
        baseUrl: 'http://music.test',
        client: MockClient(_mockResponse),
      );
      addTearDown(store.close);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildAppTheme(),
          home: HomePage(
            api: api,
            libraryStore: store,
            playbackEngine: _NoopEngine(),
            enableUpdateChecks: false,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const ValueKey<String>('desktop-workspace-root')),
        findsOneWidget,
      );
      expect(find.byType(LibrarySidebar), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('desktop-discover-page')),
        findsOneWidget,
      );
      expect(find.byType(LyricsPanel), findsNothing);
      expect(find.byKey(const ValueKey<String>('open-lyrics')), findsOneWidget);
      expect(
        find.byKey(const ValueKey<String>('open-local-admin')),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.iOS),
  );
}

Future<void> _setSize(WidgetTester tester, Size size) async {
  await tester.binding.setSurfaceSize(size);
  tester.view.physicalSize = size * tester.view.devicePixelRatio;
  addTearDown(() => tester.binding.setSurfaceSize(null));
  addTearDown(tester.view.resetPhysicalSize);
}

Future<http.Response> _mockResponse(http.Request request) async {
  final path = request.url.path;
  final Object body = switch (path) {
    '/api/search' || '/api/tracks' => <String, Object?>{
      'items': <Map<String, Object?>>[_sampleSong],
    },
    '/api/v1/search/all' => <String, Object?>{
      'code': 0,
      'data': <String, Object?>{
        'items': <Map<String, Object?>>[_sampleSong],
      },
    },
    '/api/v1/config' => <String, Object?>{
      'code': 0,
      'data': <String, Object?>{
        'siteTitle': '小柒音乐·本地版',
        'playerAuthMode': 'open',
        'accessUnlocked': true,
      },
    },
    '/api/v1/discover/leaderboards' => <String, Object?>{
      'code': 0,
      'data': <Map<String, Object?>>[
        <String, Object?>{
          'source': 'wy',
          'id': '19723756',
          'bangId': '19723756',
          'name': '网易云飙升榜',
          'coverUrl': '',
        },
      ],
    },
    '/api/v1/discover/songlists' => <String, Object?>{
      'code': 0,
      'data': <Map<String, Object?>>[
        <String, Object?>{
          'source': 'wy',
          'id': 'pl-1',
          'name': '华语精选无损歌单',
          'coverUrl': '',
        },
      ],
    },
    '/api/v1/discover/hot' => <String, Object?>{
      'code': 0,
      'data': <String>['晴天', '七里香'],
    },
    '/api/lyrics' => <String, Object?>{
      'source': 'qq',
      'lyric': '[00:00.00]第一句\n[00:10.00]第二句',
      'translation': '',
      'romanization': '',
    },
    _ when path.contains('/api/v1/discover/leaderboards/') => <String, Object?>{
      'code': 0,
      'data': <String, Object?>{
        'items': <Map<String, Object?>>[_sampleSong],
      },
    },
    _ => <String, Object?>{'status': 'ok'},
  };
  return http.Response(
    jsonEncode(body),
    200,
    headers: const <String, String>{
      'content-type': 'application/json; charset=utf-8',
    },
  );
}

const Map<String, Object?> _sampleSong = <String, Object?>{
  'source': 'qq',
  'id': 101,
  'mid': 'song-101',
  'name': '晴天',
  'artists': <String>['周杰伦'],
  'album': '叶惠美',
  'coverUrl': '',
  'durationSeconds': 269,
  'hasMv': true,
  'mvVid': 'mv-101',
  'availableQualities': <String>['320mp3', 'flac'],
};

class _NoopEngine implements PlaybackEngine {
  @override
  Stream<Duration> get onPositionChanged => const Stream.empty();
  @override
  Stream<Duration> get onDurationChanged => const Stream.empty();
  @override
  Stream<PlaybackEngineState> get onStateChanged => const Stream.empty();
  @override
  Stream<void> get onComplete => const Stream.empty();
  @override
  Future<void> dispose() async {}
  @override
  Future<void> setSourceUrl(String url) async {}
  @override
  Future<void> resume() async {}
  @override
  Future<void> pause() async {}
  @override
  Future<void> stop() async {}
  @override
  Future<void> seek(Duration position) async {}
  @override
  Future<void> setVolume(double volume) async {}
}
