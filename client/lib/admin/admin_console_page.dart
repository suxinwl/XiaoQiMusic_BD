import 'package:flutter/material.dart';

import '../local_core/local_admin_api.dart';
import '../local_core/local_core_service.dart';
import '../theme/app_theme.dart';
import 'tabs/accounts_tab.dart';
import 'tabs/backup_lan_tab.dart';
import 'tabs/diagnostic_tab.dart';
import 'tabs/experience_cards_tab.dart';
import 'tabs/lx_scripts_tab.dart';
import 'tabs/overview_tab.dart';
import 'tabs/settings_proxy_tab.dart';
import 'tabs/sources_tab.dart';

class _AdminNavItem {
  const _AdminNavItem({
    required this.id,
    required this.label,
    required this.icon,
  });

  final String id;
  final String label;
  final IconData icon;
}

const List<_AdminNavItem> _kAdminNavItems = <_AdminNavItem>[
  _AdminNavItem(id: 'overview', label: '引擎总览', icon: Icons.dashboard_rounded),
  _AdminNavItem(id: 'accounts', label: '六平台号池', icon: Icons.people_alt_rounded),
  _AdminNavItem(id: 'cards', label: 'VIP 体验卡', icon: Icons.card_giftcard_rounded),
  _AdminNavItem(id: 'sources', label: '外部/HTTP源', icon: Icons.hub_rounded),
  _AdminNavItem(id: 'lxscripts', label: 'LX 脚本沙箱', icon: Icons.code_rounded),
  _AdminNavItem(id: 'diagnostic', label: '解析诊断', icon: Icons.troubleshoot_rounded),
  _AdminNavItem(id: 'settings', label: '策略与代理', icon: Icons.tune_rounded),
  _AdminNavItem(id: 'backup', label: '迁移与共享', icon: Icons.sync_lock_rounded),
];

/// 小柒音乐·本地版 全原生 Flutter 后台配置中心（桌面侧栏 / 移动分栏自适应）。
class LocalAdminConsolePage extends StatefulWidget {
  const LocalAdminConsolePage({
    super.key,
    this.coreService,
    this.adminApi,
    this.initialTabIndex = 0,
  });

  final LocalCoreService? coreService;
  final LocalAdminApi? adminApi;
  final int initialTabIndex;

  @override
  State<LocalAdminConsolePage> createState() => _LocalAdminConsolePageState();
}

class _LocalAdminConsolePageState extends State<LocalAdminConsolePage> {
  late final LocalCoreService _coreService;
  late final LocalAdminApi _api;
  late final bool _ownsApi;
  late int _selectedIndex;

  @override
  void initState() {
    super.initState();
    _coreService = widget.coreService ?? LocalCoreService.instance;
    _ownsApi = widget.adminApi == null;
    _api = widget.adminApi ?? _coreService.createAdminApi();
    _selectedIndex = widget.initialTabIndex.clamp(0, _kAdminNavItems.length - 1);
  }

  @override
  void dispose() {
    if (_ownsApi) {
      _api.dispose();
    }
    super.dispose();
  }

  Widget _buildActiveTab() {
    return switch (_selectedIndex) {
      0 => AdminOverviewTab(api: _api, coreService: _coreService),
      1 => AdminAccountsTab(api: _api),
      2 => AdminExperienceCardsTab(api: _api),
      3 => AdminSourcesTab(api: _api),
      4 => AdminLxScriptsTab(api: _api),
      5 => AdminDiagnosticTab(api: _api),
      6 => AdminSettingsProxyTab(api: _api),
      7 => AdminBackupLanTab(api: _api, coreService: _coreService),
      _ => AdminOverviewTab(api: _api, coreService: _coreService),
    };
  }

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final isWide = constraints.maxWidth >= 860;
        if (isWide) {
          return Scaffold(
            backgroundColor: AppColors.background,
            appBar: AppBar(
              title: const Text('本地后台配置中心 · 小柒音乐·本地版'),
              backgroundColor: AppColors.surface,
              surfaceTintColor: Colors.transparent,
            ),
            body: Row(
              children: <Widget>[
                Container(
                  width: 224,
                  decoration: BoxDecoration(
                    color: AppColors.surface,
                    border: Border(right: BorderSide(color: AppColors.border)),
                  ),
                  child: ListView(
                    padding: const EdgeInsets.all(12),
                    children: <Widget>[
                      for (var i = 0; i < _kAdminNavItems.length; i++)
                        _buildSidebarItem(i, _kAdminNavItems[i]),
                    ],
                  ),
                ),
                Expanded(
                  child: KeyedSubtree(
                    key: ValueKey<int>(_selectedIndex),
                    child: _buildActiveTab(),
                  ),
                ),
              ],
            ),
          );
        }

        return Scaffold(
          backgroundColor: AppColors.background,
          appBar: AppBar(
            title: const Text('本地后台配置中心'),
            backgroundColor: AppColors.surface,
            surfaceTintColor: Colors.transparent,
          ),
          body: Column(
            children: <Widget>[
              Container(
                height: 52,
                decoration: BoxDecoration(
                  color: AppColors.surface,
                  border: Border(bottom: BorderSide(color: AppColors.border)),
                ),
                child: ListView.separated(
                  scrollDirection: Axis.horizontal,
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                  itemCount: _kAdminNavItems.length,
                  separatorBuilder: (_, _) => const SizedBox(width: 8),
                  itemBuilder: (context, index) {
                    final item = _kAdminNavItems[index];
                    final selected = index == _selectedIndex;
                    return ChoiceChip(
                      key: ValueKey<String>('admin-nav-${item.id}'),
                      avatar: Icon(
                        item.icon,
                        size: 16,
                        color: selected ? AppColors.accentStrong : AppColors.textMuted,
                      ),
                      label: Text(item.label),
                      selected: selected,
                      selectedColor: AppColors.accentSoft,
                      onSelected: (_) => setState(() => _selectedIndex = index),
                    );
                  },
                ),
              ),
              Expanded(
                child: KeyedSubtree(
                  key: ValueKey<int>(_selectedIndex),
                  child: _buildActiveTab(),
                ),
              ),
            ],
          ),
        );
      },
    );
  }

  Widget _buildSidebarItem(int index, _AdminNavItem item) {
    final selected = index == _selectedIndex;
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Material(
        color: selected ? AppColors.accentSoft : Colors.transparent,
        borderRadius: BorderRadius.circular(10),
        child: InkWell(
          key: ValueKey<String>('admin-nav-${item.id}'),
          borderRadius: BorderRadius.circular(10),
          onTap: () => setState(() => _selectedIndex = index),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
            child: Row(
              children: <Widget>[
                Icon(
                  item.icon,
                  size: 18,
                  color: selected ? AppColors.accentStrong : AppColors.textMuted,
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    item.label,
                    style: TextStyle(
                      color: selected ? AppColors.textPrimary : AppColors.textSecondary,
                      fontSize: 13.5,
                      fontWeight: selected ? FontWeight.w800 : FontWeight.w500,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
