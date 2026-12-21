import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/client_account.dart';
import 'package:xiaoqi_music/models/music_source.dart';
import 'package:xiaoqi_music/player/playback_engine.dart';
import 'package:xiaoqi_music/screens/home_page.dart';
import 'package:xiaoqi_music/storage/local_library_store.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/account_dialog.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const volumeChannel = MethodChannel('xiaoqi_music/system_volume');
  const permissionsChannel = MethodChannel('xiaoqi_music/android_permissions');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  setUp(() {
    messenger.setMockMethodCallHandler(volumeChannel, (call) async {
      return call.method == 'get' ? 0.5 : true;
    });
    messenger.setMockMethodCallHandler(permissionsChannel, (call) async {
      return switch (call.method) {
        'requestNotificationPermission' => true,
        'notificationsEnabled' => true,
        'overlayPermissionGranted' => false,
        _ => null,
      };
    });
  });

  tearDown(() {
    messenger.setMockMethodCallHandler(volumeChannel, null);
    messenger.setMockMethodCallHandler(permissionsChannel, null);
  });

  testWidgets('五平台账号面板即使从咪咕打开也可自由切换 QQ / 网易云 / 酷我 / 酷狗 / 咪咕', (
    tester,
  ) async {
    await _setTestSize(tester, const Size(480, 760));
    final store = LocalLibraryStore.inMemory();
    addTearDown(store.close);
    store.saveClientAccountSession(
      const ClientAccountSession(
        source: MusicSource.qq,
        accountId: '888001',
        accessKey: 'qq-key',
        nickname: 'QQ 老用户',
      ),
    );
    final api = MusicApi(baseUrl: 'http://music.test');
    addTearDown(api.close);

    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: Scaffold(
          body: AccountDialog(
            api: api,
            store: store,
            activeAccount: null,
            source: MusicSource.migu,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('六平台音乐账号'), findsOneWidget);
    for (final src in MusicSource.values) {
      expect(
        find.byKey(ValueKey<String>('account-platform-${src.storageValue}')),
        findsOneWidget,
      );
    }
    expect(find.text('短信 / 密码 / Cookie 登录咪咕账号'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey<String>('account-platform-qq')));
    await tester.pumpAndSettle();
    expect(find.text('QQ 老用户'), findsOneWidget);
    expect(store.snapshot().selectedSource, MusicSource.qq);

    await tester.tap(
      find.byKey(const ValueKey<String>('account-platform-netease')),
    );
    await tester.pumpAndSettle();
    expect(find.text('扫码 / 短信 / Cookie 登录网易云账号'), findsOneWidget);
  });

  testWidgets('手机端搜索页右上角账号入口与我的五平台歌单导入均展示全五平台切换', (
    tester,
  ) async {
    await _setTestSize(tester, const Size(390, 820));
    final store = LocalLibraryStore.inMemory();
    store.setSelectedSource(MusicSource.migu);
    final api = MusicApi(
      baseUrl: 'http://music.test',
      client: MockClient(_response),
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
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 1. 搜索页右上角「柒」不再锁定单一咪咕登录
    await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-search')));
    await tester.pumpAndSettle();
    await tester.tap(
      find.byKey(const ValueKey<String>('mobile-account-button')),
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('六平台音乐账号'), findsOneWidget);
    expect(find.text('当前平台：QQ 音乐 · 已连 0/6'), findsOneWidget);
    for (final src in MusicSource.values) {
      expect(
        find.byKey(ValueKey<String>('account-platform-${src.storageValue}')),
        findsOneWidget,
      );
    }
    await tester.tap(
      find.byKey(const ValueKey<String>('close-account-dialog')),
    );
    await tester.pumpAndSettle();

    // 2. 「我的」页六平台歌单导入卡片可直接按平台打开
    await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-account')));
    await tester.pumpAndSettle();
    for (final src in MusicSource.values) {
      expect(
        find.byKey(
          ValueKey<String>('mobile-import-platform-${src.storageValue}'),
        ),
        findsOneWidget,
      );
    }
    await tester.tap(
      find.byKey(const ValueKey<String>('mobile-import-platform-netease')),
    );
    await tester.pump(const Duration(milliseconds: 350));
    expect(find.text('当前平台：网易云音乐 · 已连 0/6'), findsOneWidget);
    await tester.tap(
      find.byKey(const ValueKey<String>('close-account-dialog')),
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));

  testWidgets('无自建本地歌单时曲库有醒目新建按钮且添加到歌单可直接新建并加入', (
    tester,
  ) async {
    await _setTestSize(tester, const Size(390, 820));
    final store = LocalLibraryStore.inMemory();
    final api = MusicApi(
      baseUrl: 'http://music.test',
      client: MockClient(_response),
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
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 曲库页可见醒目新建歌单入口与五平台远程切换
    await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-library')));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey<String>('mobile-create-playlist')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey<String>('mobile-local-create-playlist')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey<String>('mobile-empty-create-playlist')),
      findsOneWidget,
    );
    expect(find.text('还没有自建歌单'), findsOneWidget);
    for (final src in MusicSource.values) {
      expect(
        find.byKey(
          ValueKey<String>('mobile-library-platform-${src.storageValue}'),
        ),
        findsOneWidget,
      );
    }

    // 搜索歌曲 -> 点击添加到歌单 -> 无自建歌单时直接弹出「新建本地歌单并加入」并自动加入歌曲
    await tester.tap(find.byKey(const ValueKey<String>('mobile-tab-search')));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const ValueKey<String>('mobile-search-field')),
      '测试歌曲',
    );
    await tester.tap(find.byKey(const ValueKey<String>('mobile-search-button')));
    await tester.pumpAndSettle();

    await tester.tap(
      find.byKey(const ValueKey<String>('mobile-song-more-qq:101')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('添加到歌单'));
    await tester.pumpAndSettle();

    expect(find.text('请先新建一个本地歌单'), findsNothing);
    expect(find.text('新建本地歌单并加入'), findsOneWidget);

    await tester.enterText(
      find.byKey(const ValueKey<String>('playlist-name-field')),
      '我的最爱',
    );
    await tester.tap(find.byKey(const ValueKey<String>('save-playlist-name')));
    await tester.pumpAndSettle();

    final created = store.snapshot().customPlaylists;
    expect(created, hasLength(1));
    expect(created.first.name, '我的最爱');
    expect(created.first.songs, hasLength(1));
    expect(created.first.songs.first.songId, 101);

    // 已有本地歌单后再次点击「添加到歌单」，列表中仍保留「新建本地歌单并加入」选项
    await tester.tap(
      find.byKey(const ValueKey<String>('mobile-song-more-qq:101')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('添加到歌单'));
    await tester.pumpAndSettle();
    expect(
      find.byKey(const ValueKey<String>('create-playlist-and-add-song')),
      findsOneWidget,
    );
    expect(find.text('我的最爱'), findsOneWidget);
    expect(tester.takeException(), isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));
}

Future<void> _setTestSize(WidgetTester tester, Size size) async {
  await tester.binding.setSurfaceSize(size);
  tester.view.physicalSize = size * tester.view.devicePixelRatio;
  addTearDown(() => tester.binding.setSurfaceSize(null));
  addTearDown(tester.view.resetPhysicalSize);
}

Future<http.Response> _response(http.Request request) async {
  final body = switch (request.url.path) {
    '/api/search' || '/api/tracks' => {
      'items': [_song],
    },
    _ => {},
  };
  return http.Response(
    jsonEncode(body),
    200,
    headers: {'content-type': 'application/json; charset=utf-8'},
  );
}

const _song = {
  'source': 'qq',
  'id': 101,
  'mid': 'song-101',
  'name': '晴天测试曲',
  'artists': ['测试歌手'],
  'album': '测试专辑',
  'coverUrl': '',
  'durationSeconds': 180,
  'hasMv': false,
  'mvVid': '',
  'availableQualities': ['320mp3', 'flac'],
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
