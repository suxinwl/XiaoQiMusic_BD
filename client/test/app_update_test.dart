import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/api/music_api.dart';
import 'package:xiaoqi_music/models/app_update.dart';
import 'package:xiaoqi_music/services/app_update_service.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/desktop_settings_page.dart';

void main() {
  test('版本更新响应解析镜像并忽略空地址', () {
    final update = AppUpdateInfo.fromJson(<String, dynamic>{
      'available': true,
      'version': '1.3.0',
      'buildNumber': 8,
      'notes': '更新说明',
      'urls': <String>['https://cdn.example.com/app.exe', '', '  '],
      'publishedAt': '2026-11-16T09:00:00Z',
    });

    expect(update.available, isTrue);
    expect(update.version, '1.3.0');
    expect(update.buildNumber, 8);
    expect(update.urls, <String>['https://cdn.example.com/app.exe']);
    expect(update.publishedAt, DateTime.utc(2026, 11, 16, 9));
  });

  testWidgets('Windows/macOS 本地版设置页展示本地引擎与后台配置入口', (tester) async {
    final api = MusicApi(baseUrl: 'http://127.0.0.1:54321/music');
    addTearDown(api.close);
    final service = _FakeAppUpdateService(
      api,
      AppUpdateInfo(
        available: false,
        version: '1.2.0',
        buildNumber: 3,
        notes: '',
        urls: const <String>[],
      ),
    );
    int? openedTab;

    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(),
        home: DesktopSettingsPage(
          currentVersion: '1.2.0+3',
          service: service,
          onOpenLocalAdmin: ({int initialTabIndex = 0}) {
            openedTab = initialTabIndex;
          },
        ),
      ),
    );

    expect(find.textContaining('当前版本：1.2.0+3'), findsOneWidget);
    await tester.tap(
      find.byKey(const ValueKey<String>('desktop-open-local-admin')),
    );
    await tester.pumpAndSettle();

    expect(openedTab, 0);
  });
}

class _FakeAppUpdateService extends AppUpdateService {
  _FakeAppUpdateService(MusicApi api, this.result) : super(api: api);

  final AppUpdateInfo result;
  int checkCalls = 0;

  @override
  Future<AppUpdateInfo> check() async {
    checkCalls++;
    return result;
  }
}
