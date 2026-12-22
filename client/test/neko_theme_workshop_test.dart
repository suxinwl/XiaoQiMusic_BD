import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:xiaoqi_music/theme/app_theme.dart';
import 'package:xiaoqi_music/widgets/neko/neko_dynamic_wallpaper.dart';
import 'package:xiaoqi_music/widgets/neko/neko_peeker_companion.dart';
import 'package:xiaoqi_music/widgets/neko/neko_workshop_dialog.dart';

void main() {
  setUp(() {
    final w = NekoWorkshopController.instance;
    w.bindPersistence(null);
    w.unlockWhiteForSession();
    for (final spec in kNekoCatSpecs) {
      w.resetThemeMix(spec.id);
    }
    w.resetSessionLocks();
    w.setWallpaperEnabled(true);
    w.setParticlesEnabled(true);
    w.setPeekerEnabled(true);
    w.setPeekerOnAllThemes(false);
    w.setPanelPreset(CodexPanelPreset.modern);
    SuxinThemeController.instance.applySaved(
      themeId: 'gemini',
      appearanceId: 'dark',
    );
  });

  test('29s wallpaper micro-expression rhythm starts blink at 1.6s and winks at 11.6s', () {
    expect(nekoWallpaperPatchAt(0.5), 0);
    expect(nekoWallpaperPatchAt(1.65), 1); // 1.6s initial blink
    expect(nekoWallpaperPatchAt(12.0), 2); // first wink
    expect(nekoWallpaperPatchAt(24.0), 2); // second wink
    expect(nekoWallpaperPatchAt(28.5), 0);
  });

  test('191s 4-act single-cat peeker script exercises all 6 frames', () {
    expect(nekoPeekerFrameAt(1.0), 1); // awake
    expect(nekoPeekerFrameAt(6.3), 2); // smile/blink
    expect(nekoPeekerFrameAt(35.5), 3); // wink
    expect(nekoPeekerFrameAt(90.0), 4); // sleepy
    expect(nekoPeekerFrameAt(110.0), 5); // sleeping Zzz
    expect(nekoPeekerFrameAt(138.0), 6); // shy wake
  });

  test('pure-white theme is locked by default until session temporary unlock', () {
    final w = NekoWorkshopController.instance;
    expect(w.isThemeLocked('white'), isTrue);
    expect(w.toggleCatInPool('white', 'gemini'), isFalse);
    expect(w.setAllCatsBlindBox('white'), isFalse);
    expect(w.mixFor('white').cats, <String>['white']);

    w.unlockWhiteForSession();
    expect(w.isThemeLocked('white'), isFalse);
    expect(w.toggleCatInPool('white', 'gemini'), isTrue);
    expect(w.mixFor('white').cats, containsAll(<String>['white', 'gemini']));

    // Next session resets lock
    w.resetSessionLocks();
    expect(w.isThemeLocked('white'), isTrue);
    expect(w.toggleCatInPool('white', 'pink'), isFalse);
  });

  test('workshop config serializes and restores offline JSON losslessly', () {
    final w = NekoWorkshopController.instance;
    expect(w.toggleCatInPool('gemini', 'cyber'), isTrue);
    expect(w.setStaySeconds('gemini', 32), isTrue);
    expect(w.setHomeCat('gemini', 'dark'), isTrue);
    w.setPanelPreset(CodexPanelPreset.classic);
    w.setParticlesEnabled(false);

    final encoded = w.toJsonString();

    // Mutate and reload
    w.resetThemeMix('gemini');
    w.setPanelPreset(CodexPanelPreset.modern);
    w.setParticlesEnabled(true);

    w.loadFromJsonString(encoded);
    expect(w.mixFor('gemini').cats, containsAll(<String>['gemini', 'cyber']));
    expect(w.mixFor('gemini').staySeconds, 32);
    expect(w.mixFor('gemini').homeCat, 'dark');
    expect(w.panelPreset, CodexPanelPreset.classic);
    expect(w.particlesEnabled, isFalse);
  });

  testWidgets('NekoWorkshopPanel renders 8 themes, 4x2 grid, blind-box toggle & pure-white lock', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1100, 760);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    SuxinAccentTheme? lastSelected;
    await tester.pumpWidget(
      MaterialApp(
        theme: buildAppTheme(accent: SuxinAccentTheme.gemini, isDark: true),
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: 860,
              height: 600,
              child: NekoWorkshopPanel(
                onThemeSelected: (t) {
                  lastSelected = t;
                  SuxinThemeController.instance.setAccent(t);
                  if (t.preferredAppearance != null) {
                    SuxinThemeController.instance.setAppearance(
                      t.preferredAppearance!,
                    );
                  }
                },
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('NekoGravity 猫娘工坊'), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('workshop-theme-gemini')), findsOneWidget);
    expect(find.byKey(const ValueKey<String>('workshop-theme-white')), findsOneWidget);
    expect(find.text('已锁定 · 默认雪猫'), findsOneWidget);

    // Toggle a second cat on Gemini -> blind-box 2只
    await tester.tap(find.byKey(const ValueKey<String>('workshop-cat-cyber')));
    await tester.pumpAndSettle();
    expect(find.text('盲盒 · 2只'), findsOneWidget);

    // Switch to white theme -> shows pure-white lock banner
    await tester.tap(find.byKey(const ValueKey<String>('workshop-theme-white')));
    await tester.pumpAndSettle();
    expect(lastSelected, SuxinAccentTheme.white);
    expect(find.byKey(const ValueKey<String>('workshop-white-lock-banner')), findsOneWidget);
    expect(find.text('临时解锁'), findsOneWidget);

    // Unlock temporarily for current session and switch to all 8 blind-box
    await tester.tap(find.byKey(const ValueKey<String>('workshop-white-unlock-btn')));
    await tester.pumpAndSettle();
    expect(find.text('重新锁定'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey<String>('workshop-all-blindbox')));
    await tester.pumpAndSettle();
    expect(find.text('全员盲盒 · 8只'), findsOneWidget);

    // Switch to Codex-Manager collection -> pick 石墨黑金
    await tester.tap(find.byKey(const ValueKey<String>('workshop-collection-codex')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey<String>('workshop-theme-graphite')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('workshop-theme-graphite')));
    await tester.pumpAndSettle();
    expect(lastSelected, SuxinAccentTheme.graphite);
    expect(find.byKey(const ValueKey<String>('workshop-peeker-all-themes')), findsOneWidget);

    // Switch to XiaoQi Classic collection -> pick 小柒极光
    await tester.tap(find.byKey(const ValueKey<String>('workshop-collection-classic')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey<String>('workshop-theme-aurora')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey<String>('workshop-theme-aurora')));
    await tester.pumpAndSettle();
    expect(lastSelected, SuxinAccentTheme.aurora);
  });
}
