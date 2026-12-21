import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'api/music_api.dart';
import 'local_core/local_core_service.dart';
import 'platform/app_platform.dart';
import 'player/android_playback_engine.dart';
import 'screens/home_page.dart';
import 'theme/app_theme.dart';

/// 小柒音乐·本地版入口：先启动进程内嵌 Go 音乐引擎（127.0.0.1 随机端口 + 本地 SQLite），再启动界面。
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await LocalCoreService.instance.start();
  if (AppPlatform.current == AppPlatformKind.android ||
      AppPlatform.current == AppPlatformKind.iOS) {
    await initializeMobilePlaybackService();
  }
  runApp(const MusicApp());
}

/// 小柒音乐·本地版跨平台客户端（iOS / Android / macOS / Windows）。
class MusicApp extends StatefulWidget {
  const MusicApp({super.key});

  @override
  State<MusicApp> createState() => _MusicAppState();
}

class _MusicAppState extends State<MusicApp> with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    final platformBrightness =
        WidgetsBinding.instance.platformDispatcher.platformBrightness;
    SuxinThemeController.instance.syncPlatformBrightness(platformBrightness);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangePlatformBrightness() {
    final platformBrightness =
        WidgetsBinding.instance.platformDispatcher.platformBrightness;
    SuxinThemeController.instance.syncPlatformBrightness(platformBrightness);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed &&
        LocalCoreService.instance.isRunning) {
      unawaited(LocalCoreService.instance.ensureListener());
    } else if (state == AppLifecycleState.detached) {
      LocalCoreService.instance.stop();
    }
  }

  @override
  Widget build(BuildContext context) {
    final controller = SuxinThemeController.instance;
    final workshop = NekoWorkshopController.instance;
    final coreService = LocalCoreService.instance;
    return ListenableBuilder(
      listenable: Listenable.merge(<Listenable>[controller, workshop, coreService]),
      builder: (context, _) {
        final lightTheme = buildAppTheme(
          accent: controller.accent,
          isDark: false,
        );
        final darkTheme = buildAppTheme(
          accent: controller.accent,
          isDark: true,
        );
        AppColors.apply(controller.accent, isDark: controller.isDark);
        return MaterialApp(
          title: MusicApi.appDisplayName,
          debugShowCheckedModeBanner: false,
          locale: const Locale('zh', 'CN'),
          supportedLocales: const <Locale>[
            Locale('zh', 'CN'),
            Locale('en', 'US'),
          ],
          localizationsDelegates: const <LocalizationsDelegate<dynamic>>[
            GlobalMaterialLocalizations.delegate,
            GlobalWidgetsLocalizations.delegate,
            GlobalCupertinoLocalizations.delegate,
          ],
          themeMode: controller.appearance.themeMode,
          theme: lightTheme,
          darkTheme: darkTheme,
          home: coreService.isRunning || coreService.lastError == null
              ? const HomePage()
              : _CoreBootstrapErrorView(
                  error: coreService.lastError ?? '本地音乐引擎初始化失败',
                  retrying: coreService.isStarting,
                  onRetry: () => unawaited(coreService.start()),
                ),
        );
      },
    );
  }
}

class _CoreBootstrapErrorView extends StatelessWidget {
  const _CoreBootstrapErrorView({
    required this.error,
    required this.retrying,
    required this.onRetry,
  });

  final String error;
  final bool retrying;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppColors.background,
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 440),
          child: Container(
            margin: const EdgeInsets.all(24),
            padding: const EdgeInsets.all(24),
            decoration: appPanelDecoration(),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Icon(Icons.error_outline_rounded, size: 42, color: AppColors.error),
                const SizedBox(height: 12),
                Text(
                  '本地内置音乐引擎启动失败',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 17,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  error,
                  textAlign: TextAlign.center,
                  style: TextStyle(color: AppColors.textMuted, fontSize: 12.5),
                ),
                const SizedBox(height: 18),
                FilledButton.icon(
                  onPressed: retrying ? null : onRetry,
                  icon: const Icon(Icons.refresh_rounded, size: 17),
                  label: Text(retrying ? '正在重试…' : '重新启动本地引擎'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
