import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/music_source.dart';
import 'package:xiaoqi_music/models/playlist.dart';
import 'package:xiaoqi_music/models/song.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/music_login_dialog.dart';
import 'package:xiaoqi_music/widgets/xiaoqi_discover_page.dart';

void main() {
  test('MusicSource.soda 汽水音乐元信息、登录方式与别名解析', () {
    expect(MusicSource.values.length, 6);
    expect(MusicSource.soda.storageValue, 'qs');
    expect(MusicSource.soda.discoverCode, 'qs');
    expect(MusicSource.soda.label, '汽水音乐');
    expect(MusicSource.soda.shortLabel, '汽水');
    expect(MusicSource.soda.qrAppName, '汽水音乐 App');
    expect(MusicSource.soda.appLaunchSchemes.first, 'luna://');
    expect(MusicSource.soda.androidLaunchPackages.first, 'com.luna.music');
    expect(MusicSource.soda.supportsQrLogin, isTrue);
    expect(MusicSource.soda.supportsSmsLogin, isFalse);
    expect(MusicSource.kugou.supportsSmsLogin, isTrue);
    expect(MusicSource.netease.supportsSmsLogin, isTrue);

    expect(MusicSourceDetails.fromStorage('qs'), MusicSource.soda);
    expect(MusicSourceDetails.fromStorage('qishui'), MusicSource.soda);
    expect(MusicSourceDetails.fromStorage('soda'), MusicSource.soda);
    expect(MusicSourceDetails.fromStorage('douyin'), MusicSource.soda);
  });

  test('MusicApi.coverProxyUrl 正确代理外部封面且不重复嵌套', () {
    final api = MusicApi(baseUrl: 'https://music.example.com/music');
    addTearDown(api.close);

    final proxied = api.coverProxyUrl('http://img1.kwcdn.kuwo.cn/star/test.jpg');
    expect(
      proxied,
      'https://music.example.com/music/media/cover?url=http%3A%2F%2Fimg1.kwcdn.kuwo.cn%2Fstar%2Ftest.jpg&size=300',
    );
    expect(api.coverProxyUrl(proxied), proxied);
    expect(api.coverProxyUrl(''), '');
  });

  testWidgets('发现页：个人导入歌单位于精选歌单广场之前、广场移除导入按钮且支持六平台切换', (
    tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(412, 1600));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    String? selectedBoardSource;
    String? selectedSquareSource;
    var accountSyncTapped = 0;
    var linkImportTapped = 0;

    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: Scaffold(
          body: XiaoQiDiscoverPage(
            selectedSource: MusicSource.qq,
            aggregateMode: true,
            serverOnline: true,
            serverLatencyMs: 28,
            desktopLyricsVisible: false,
            loadingDiscover: false,
            hotSongs: const <Song>[],
            songLists: const <DiscoverSongList>[
              DiscoverSongList(
                source: 'wy',
                id: '101',
                name: '华语情歌精选',
                author: '网易云',
                coverUrl: '',
                playCount: '120万',
              ),
            ],
            leaderboards: const <DiscoverLeaderboard>[
              DiscoverLeaderboard(
                source: 'qs',
                id: 'qs-hot',
                bangId: 'qs-hot',
                name: '汽水热歌榜',
                coverUrl: '',
                updateFrequency: '每日更新',
              ),
            ],
            selectedSong: null,
            isPlaying: false,
            personalPlaylists: <Playlist>[
              Playlist(
                id: 'local-1',
                name: '我的通勤歌单',
                songs: const <PlaylistSongRef>[],
                builtIn: false,
              ),
            ],
            boardSource: 'all',
            onSelectBoardSource: (s) => selectedBoardSource = s,
            squareSource: 'wy',
            onSelectSquareSource: (s) => selectedSquareSource = s,
            squareTag: '全部',
            onSelectSquareTag: (_) {},
            onOpenAccountImport: () => accountSyncTapped++,
            onTapSearchBar: () {},
            onSelectSource: (_) {},
            onSelectAggregate: () {},
            onPlayHeroDaily: () {},
            onOpenVinylMode: () {},
            onTapMoodStation: (_) {},
            onPlayHotSong: (_, _) {},
            onDownloadSong: (_) {},
            onAddSongToPlaylist: (_) {},
            onOpenSongList: (_) {},
            onOpenLeaderboard: (_) {},
            onImportByLink: () => linkImportTapped++,
            onToggleDesktopLyrics: () {},
            onToggleQuickAppearance: () {},
            onRefresh: () async {},
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 1. 精选跨平台歌单广场不再存在旧的 + 导入歌单 按钮
    expect(
      find.byKey(const ValueKey<String>('discover-import-link-btn')),
      findsNothing,
    );

    // 2. 个人导入的歌单在精选跨平台歌单广场之前
    final personalTop = tester
        .getTopLeft(
          find.byKey(const ValueKey<String>('discover-personal-playlists-section')),
        )
        .dy;
    final squareTop = tester
        .getTopLeft(
          find.byKey(const ValueKey<String>('discover-curated-square-section')),
        )
        .dy;
    expect(personalTop, lessThan(squareTop));

    // 3. 个人导入的歌单具备账号同步 + 链接导入双入口
    await tester.tap(
      find.byKey(const ValueKey<String>('discover-personal-account-sync-btn')),
    );
    await tester.tap(
      find.byKey(const ValueKey<String>('discover-personal-link-import-btn')),
    );
    expect(accountSyncTapped, 1);
    expect(linkImportTapped, 1);

    // 4. 官方自带榜单与精选歌单广场均有 6 平台切换（含汽水）
    expect(find.byKey(const ValueKey<String>('board-source-qs')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('square-source-qs')), findsOneWidget);
    expect(
      find.byKey(const ValueKey<String>('discover-square-netease-tags')),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey<String>('board-source-qs')));
    await tester.tap(find.byKey(const ValueKey<String>('square-source-qs')));
    expect(selectedBoardSource, 'qs');
    expect(selectedSquareSource, 'qs');
  });

  testWidgets('MusicLoginDialog 酷狗支持概念/标准切换，汽水支持汽水扫码与 2046 二次验证', (
    tester,
  ) async {
    var sodaPollCount = 0;
    final seenKugouModes = <String>[];
    final mockClient = MockClient((req) async {
      if (req.url.path == '/api/client/login/sessions' && req.method == 'POST') {
        final src = req.url.queryParameters['source'] ?? 'kg';
        if (src == 'kg') {
          seenKugouModes.add(req.url.queryParameters['mode'] ?? '');
        }
        return http.Response(
          jsonEncode(<String, dynamic>{
            'sessionId': 'sess-$src',
            'source': src,
            'status': 'waiting',
            'message': src == 'qs' ? '请使用汽水音乐 App 扫码确认' : '请扫码确认',
            'imageUrl': '',
            'qrUrl': 'https://example.com/qr/$src',
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      if (req.url.path == '/api/client/login/sessions/sess-qs' &&
          req.method == 'GET') {
        sodaPollCount++;
        return http.Response(
          jsonEncode(<String, dynamic>{
            'sessionId': 'sess-qs',
            'source': 'qs',
            'status': 'second_verify',
            'message': '账号需完成字节安全二次验证',
            'verifyUrl': '/music/api/client/login/sessions/sess-qs/qishui-verify',
          }),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      if (req.url.path == '/api/client/login/kugou/sms') {
        return http.Response(
          jsonEncode(<String, dynamic>{'sent': true, 'message': '酷狗验证码已发送'}),
          200,
          headers: <String, String>{'content-type': 'application/json'},
        );
      }
      return http.Response('{}', 200);
    });
    final api = MusicApi(baseUrl: 'http://music.test', client: mockClient);
    addTearDown(api.close);

    // Kugou shows QR + SMS + Cookie and Lite/Standard mode chips
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: Scaffold(
          body: MusicLoginDialog(
            key: const ValueKey<String>('dialog-kugou'),
            api: api,
            source: MusicSource.kugou,
          ),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.byKey(const ValueKey<String>('login-tab-qr')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('login-tab-sms')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('login-tab-cookie')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('kugou-mode-lite')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('kugou-mode-standard')), findsOneWidget);
    expect(seenKugouModes, <String>['lite']);

    await tester.tap(find.byKey(const ValueKey<String>('kugou-mode-standard')));
    await tester.pump(const Duration(milliseconds: 200));
    expect(seenKugouModes, <String>['lite', 'standard']);

    await tester.tap(find.byKey(const ValueKey<String>('login-tab-sms')));
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.byKey(const ValueKey<String>('sms-mobile-field')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('sms-send-btn')), findsOneWidget);

    // Soda shows Qishui QR + Cookie (no SMS) and transitions into 2046 second_verify UI
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: Scaffold(
          body: MusicLoginDialog(
            key: const ValueKey<String>('dialog-soda'),
            api: api,
            source: MusicSource.soda,
          ),
        ),
      ),
    );
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.byKey(const ValueKey<String>('login-tab-qr')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('login-tab-sms')), findsNothing);
    expect(find.text('请使用汽水音乐 App 扫码确认'), findsOneWidget);

    // Trigger poll interval to receive second_verify + verifyUrl
    await tester.pump(const Duration(milliseconds: 2000));
    expect(sodaPollCount, greaterThanOrEqualTo(1));
    expect(
      find.byKey(const ValueKey<String>('qr-open-second-verify-btn')),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey<String>('qr-copy-second-verify-btn')),
      findsOneWidget,
    );

    // Dispose dialog cleanly to cancel any pending QR poll timer.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });
}
