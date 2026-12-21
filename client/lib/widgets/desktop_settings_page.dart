import 'package:flutter/material.dart';

import '../local_core/local_core_service.dart';
import '../platform/app_platform.dart';
import '../services/app_update_service.dart';
import '../storage/local_library_store.dart';
import '../theme/app_theme.dart';

/// 桌面端 / 平板端本地版设置页：内置 Go 引擎状态、后台配置入口、八套主题配色、平板移动增强与版本信息。
class DesktopSettingsPage extends StatefulWidget {
  const DesktopSettingsPage({
    super.key,
    required this.currentVersion,
    required this.service,
    this.store,
    this.onServerChanged,
    this.onOpenLocalAdmin,
    this.desktopLyricsVisible = false,
    this.lockScreenLyricsEnabled = true,
    this.iosLiveActivityEnabled = false,
    this.notificationsGranted = true,
    this.batteryOptimizationIgnored = true,
    this.overlayPermissionGranted = false,
    this.onToggleDesktopLyrics,
    this.onToggleLockScreenLyrics,
    this.onToggleIosLiveActivity,
    this.onRequestBatteryOptimization,
    this.onOpenOverlaySettings,
    this.onOpenNotificationSettings,
  });

  final String currentVersion;
  final AppUpdateService service;
  final LocalLibraryStore? store;
  final VoidCallback? onServerChanged;
  final void Function({int initialTabIndex})? onOpenLocalAdmin;
  final bool desktopLyricsVisible;
  final bool lockScreenLyricsEnabled;
  final bool iosLiveActivityEnabled;
  final bool notificationsGranted;
  final bool batteryOptimizationIgnored;
  final bool overlayPermissionGranted;
  final VoidCallback? onToggleDesktopLyrics;
  final ValueChanged<bool>? onToggleLockScreenLyrics;
  final ValueChanged<bool>? onToggleIosLiveActivity;
  final Future<void> Function()? onRequestBatteryOptimization;
  final VoidCallback? onOpenOverlaySettings;
  final VoidCallback? onOpenNotificationSettings;

  @override
  State<DesktopSettingsPage> createState() => _DesktopSettingsPageState();
}

class _DesktopSettingsPageState extends State<DesktopSettingsPage> {
  late bool _desktopLyricsVisible = widget.desktopLyricsVisible;
  late bool _lockScreenLyricsEnabled = widget.lockScreenLyricsEnabled;
  late bool _iosLiveActivityEnabled = widget.iosLiveActivityEnabled;

  void _selectTheme(SuxinAccentTheme theme) {
    SuxinThemeController.instance.setAccent(theme);
    widget.store?.setThemePreference(themeId: theme.id);
    setState(() {});
  }

  void _selectAppearance(SuxinAppearance appearance) {
    SuxinThemeController.instance.setAppearance(appearance);
    widget.store?.setThemePreference(appearanceId: appearance.id);
    setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final coreStatus = LocalCoreService.instance.status;
    final themeCtrl = SuxinThemeController.instance;

    return Scaffold(
      backgroundColor: AppColors.background,
      appBar: AppBar(
        title: const Text('设置 · 小柒音乐·本地版'),
        backgroundColor: AppColors.surface,
        surfaceTintColor: Colors.transparent,
      ),
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 780),
          child: ListView(
            padding: const EdgeInsets.all(24),
            children: <Widget>[
              // 1. Local Embedded Engine & Admin Console Entry
              Container(
                padding: const EdgeInsets.all(20),
                decoration: appPanelDecoration(),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Icon(
                          Icons.admin_panel_settings_rounded,
                          color: AppColors.accentStrong,
                          size: 22,
                        ),
                        const SizedBox(width: 9),
                        Text(
                          '本地内置音乐引擎 & 后台配置中心',
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 17,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    Text(
                      coreStatus.running
                          ? '状态：本地回环运行中（127.0.0.1:${coreStatus.port}）· 无需任何外部 Go 服务器'
                          : '状态：${widget.service.api.pool.activeNodeLabel}',
                      style: TextStyle(
                        color: AppColors.textSecondary,
                        fontSize: 13,
                      ),
                    ),
                    if (coreStatus.dataDir.isNotEmpty) ...<Widget>[
                      const SizedBox(height: 4),
                      Text(
                        '数据目录：${coreStatus.dataDir}',
                        style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                      ),
                    ],
                    const SizedBox(height: 16),
                    Wrap(
                      spacing: 10,
                      runSpacing: 10,
                      children: <Widget>[
                        FilledButton.icon(
                          key: const ValueKey<String>('desktop-open-local-admin'),
                          onPressed: widget.onOpenLocalAdmin == null
                              ? null
                              : () => widget.onOpenLocalAdmin!(initialTabIndex: 0),
                          icon: const Icon(Icons.dashboard_customize_rounded, size: 17),
                          label: const Text('打开本地后台配置中心'),
                        ),
                        FilledButton.tonalIcon(
                          onPressed: widget.onOpenLocalAdmin == null
                              ? null
                              : () => widget.onOpenLocalAdmin!(initialTabIndex: 1),
                          icon: const Icon(Icons.people_alt_rounded, size: 16),
                          label: const Text('六平台号池'),
                        ),
                        OutlinedButton.icon(
                          onPressed: widget.onOpenLocalAdmin == null
                              ? null
                              : () => widget.onOpenLocalAdmin!(initialTabIndex: 3),
                          icon: const Icon(Icons.hub_rounded, size: 16),
                          label: const Text('音源与 LX 沙箱'),
                        ),
                        OutlinedButton.icon(
                          onPressed: widget.onOpenLocalAdmin == null
                              ? null
                              : () => widget.onOpenLocalAdmin!(initialTabIndex: 7),
                          icon: const Icon(Icons.sync_lock_rounded, size: 16),
                          label: const Text('跨设备迁移 / 局域网共享'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),

              // 2. Dual-axis 8 themes
              Container(
                padding: const EdgeInsets.all(20),
                decoration: appPanelDecoration(),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        Icon(
                          Icons.palette_rounded,
                          color: AppColors.accentStrong,
                          size: 20,
                        ),
                        const SizedBox(width: 9),
                        Text(
                          '八套主题配色与外观模式',
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 16,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    Wrap(
                      spacing: 10,
                      runSpacing: 10,
                      children: <Widget>[
                        for (final preset in SuxinAccentTheme.values)
                          ChoiceChip(
                            label: Text(preset.label),
                            selected: themeCtrl.accent == preset,
                            selectedColor: AppColors.accentSoft,
                            onSelected: (_) => _selectTheme(preset),
                          ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    SegmentedButton<SuxinAppearance>(
                      segments: <ButtonSegment<SuxinAppearance>>[
                        for (final m in SuxinAppearance.values)
                          ButtonSegment<SuxinAppearance>(
                            value: m,
                            label: Text(m.label),
                          ),
                      ],
                      selected: <SuxinAppearance>{themeCtrl.appearance},
                      onSelectionChanged: (set) => _selectAppearance(set.first),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),

              // 3. Version card
              Container(
                padding: const EdgeInsets.all(20),
                decoration: appPanelDecoration(),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      '关于小柒音乐·本地版',
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 16,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Text(
                      '当前版本：${widget.currentVersion}（包名：com.xiaoqi.music · 独立纯本地模式）',
                      style: TextStyle(
                        color: AppColors.textSecondary,
                        fontSize: 13,
                      ),
                    ),
                    const SizedBox(height: 4),
                    Text(
                      '所有号池账号、音源节点、LX 脚本与歌单数据均安全保存在本机，不依赖任何第三方或官方服务器。',
                      style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                    ),
                  ],
                ),
              ),

              if (AppPlatform.isMobile &&
                  (widget.onToggleDesktopLyrics != null ||
                      widget.onToggleLockScreenLyrics != null ||
                      widget.onToggleIosLiveActivity != null ||
                      widget.onRequestBatteryOptimization != null)) ...<Widget>[
                const SizedBox(height: 16),
                Container(
                  key: const ValueKey<String>('tablet-mobile-features-card'),
                  padding: const EdgeInsets.all(20),
                  decoration: appPanelDecoration(),
                  child: Material(
                    type: MaterialType.transparency,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            Icon(
                              Icons.tablet_mac_rounded,
                              color: AppColors.accentStrong,
                              size: 20,
                            ),
                            const SizedBox(width: 9),
                            Text(
                              '平板端歌词与后台保活',
                              style: TextStyle(
                                color: AppColors.textPrimary,
                                fontSize: 16,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 12),
                        if (widget.onToggleDesktopLyrics != null)
                          SwitchListTile(
                            contentPadding: EdgeInsets.zero,
                            title: const Text('桌面悬浮歌词'),
                            subtitle: Text(
                              AppPlatform.current == AppPlatformKind.iOS
                                  ? 'iPad 画中画悬浮歌词'
                                  : (widget.overlayPermissionGranted
                                        ? '悬浮窗权限已授权'
                                        : '需在系统设置中开启悬浮窗权限'),
                            ),
                            value: _desktopLyricsVisible,
                            onChanged: (_) {
                              setState(
                                () => _desktopLyricsVisible =
                                    !_desktopLyricsVisible,
                              );
                              widget.onToggleDesktopLyrics!();
                            },
                          ),
                        if (AppPlatform.current == AppPlatformKind.android &&
                            widget.onToggleLockScreenLyrics != null)
                          SwitchListTile(
                            contentPadding: EdgeInsets.zero,
                            title: const Text('通知栏 / 锁屏实时歌词'),
                            value: _lockScreenLyricsEnabled,
                            onChanged: (v) {
                              setState(() => _lockScreenLyricsEnabled = v);
                              widget.onToggleLockScreenLyrics!(v);
                            },
                          ),
                        if (AppPlatform.current == AppPlatformKind.iOS &&
                            widget.onToggleIosLiveActivity != null)
                          SwitchListTile(
                            contentPadding: EdgeInsets.zero,
                            title: const Text('灵动岛 / 锁屏实时歌词活动'),
                            value: _iosLiveActivityEnabled,
                            onChanged: (v) {
                              setState(() => _iosLiveActivityEnabled = v);
                              widget.onToggleIosLiveActivity!(v);
                            },
                          ),
                        if (AppPlatform.current ==
                            AppPlatformKind.android) ...<Widget>[
                          const SizedBox(height: 8),
                          Wrap(
                            spacing: 10,
                            runSpacing: 8,
                            children: <Widget>[
                              if (widget.onRequestBatteryOptimization != null)
                                OutlinedButton.icon(
                                  onPressed: () =>
                                      widget.onRequestBatteryOptimization!(),
                                  icon: Icon(
                                    widget.batteryOptimizationIgnored
                                        ? Icons.battery_saver_rounded
                                        : Icons.battery_alert_rounded,
                                    size: 16,
                                  ),
                                  label: Text(
                                    widget.batteryOptimizationIgnored
                                        ? '已忽略电池优化'
                                        : '开启后台保活白名单',
                                  ),
                                ),
                              if (widget.onOpenOverlaySettings != null)
                                OutlinedButton.icon(
                                  onPressed: widget.onOpenOverlaySettings,
                                  icon: const Icon(
                                    Icons.layers_outlined,
                                    size: 16,
                                  ),
                                  label: const Text('悬浮窗权限'),
                                ),
                              if (widget.onOpenNotificationSettings != null)
                                OutlinedButton.icon(
                                  onPressed: widget.onOpenNotificationSettings,
                                  icon: const Icon(
                                    Icons.notifications_active_outlined,
                                    size: 16,
                                  ),
                                  label: Text(
                                    widget.notificationsGranted
                                        ? '通知权限已开'
                                        : '去开启通知',
                                  ),
                                ),
                            ],
                          ),
                        ],
                      ],
                    ),
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
