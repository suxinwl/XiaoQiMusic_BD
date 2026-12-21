import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';
import '../dialogs/source_editor_dialog.dart';

/// Tier 2（声明式 HTTP 模板）与 Tier 4（外部 lxserver REST / Subsonic）音源节点管理页，
/// 支持远端零 JS 音源配置拉取同步（可自由修改 GitHub / jsDelivr / 自建 JSON 路径）与脱敏导出。
class AdminSourcesTab extends StatefulWidget {
  const AdminSourcesTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminSourcesTab> createState() => _AdminSourcesTabState();
}

class _AdminSourcesTabState extends State<AdminSourcesTab> {
  static const String _fallbackDefaultUrl =
      'https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/config/zero_js_sources.json';

  List<Map<String, dynamic>> _sources = const <Map<String, dynamic>>[];
  bool _loading = true;
  int? _testingId;

  final TextEditingController _syncUrlCtrl = TextEditingController();
  String _defaultSyncUrl = _fallbackDefaultUrl;
  List<Map<String, dynamic>> _syncPresets = const <Map<String, dynamic>>[];
  bool _autoSyncOnStart = false;
  int _lastSyncedAt = 0;
  String _lastSyncStatus = '';
  String _syncMode = 'merge';
  bool _syncing = false;
  bool _savingSyncCfg = false;
  bool _exporting = false;

  @override
  void initState() {
    super.initState();
    _loadAll();
  }

  @override
  void dispose() {
    _syncUrlCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadAll() async {
    setState(() => _loading = true);
    try {
      final results = await Future.wait<Object>(<Future<Object>>[
        widget.api.listSources(),
        widget.api.getZeroJsSyncConfig().catchError((_) => <String, dynamic>{}),
      ]);
      if (!mounted) return;
      final list = results[0] as List<Map<String, dynamic>>;
      final syncCfg = results[1] as Map<String, dynamic>;
      final defUrl =
          syncCfg['defaultUrl']?.toString().trim().isNotEmpty == true
          ? syncCfg['defaultUrl'].toString().trim()
          : _fallbackDefaultUrl;
      final curUrl = syncCfg['url']?.toString().trim().isNotEmpty == true
          ? syncCfg['url'].toString().trim()
          : defUrl;
      final rawPresets = syncCfg['presets'];
      final presets = rawPresets is List
          ? rawPresets
                .whereType<Map>()
                .map((e) => Map<String, dynamic>.from(e))
                .toList()
          : const <Map<String, dynamic>>[];
      setState(() {
        _sources = list;
        _defaultSyncUrl = defUrl;
        _syncUrlCtrl.text = curUrl;
        _syncPresets = presets;
        _autoSyncOnStart = syncCfg['autoSyncOnStart'] == true;
        _lastSyncedAt =
            int.tryParse(syncCfg['lastSyncedAt']?.toString() ?? '') ?? 0;
        _lastSyncStatus = syncCfg['lastStatus']?.toString() ?? '';
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _loading = false);
      showAdminSnack(context, '加载音源节点失败：$e', isError: true);
    }
  }

  Future<void> _saveSyncConfig({bool? overrideAuto}) async {
    setState(() => _savingSyncCfg = true);
    try {
      final autoVal = overrideAuto ?? _autoSyncOnStart;
      final res = await widget.api.saveZeroJsSyncConfig(
        url: _syncUrlCtrl.text.trim(),
        autoSyncOnStart: autoVal,
      );
      if (!mounted) return;
      setState(() {
        _syncUrlCtrl.text = res['url']?.toString() ?? _syncUrlCtrl.text.trim();
        _autoSyncOnStart = res['autoSyncOnStart'] == true;
      });
      showAdminSnack(context, '远端同步路径配置已保存');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '保存失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _savingSyncCfg = false);
    }
  }

  Future<void> _pullZeroJs({bool useBuiltin = false}) async {
    setState(() => _syncing = true);
    try {
      final res = await widget.api.pullZeroJsSources(
        url: useBuiltin ? null : _syncUrlCtrl.text.trim(),
        mode: _syncMode,
        saveUrl: !useBuiltin,
        useBuiltin: useBuiltin,
      );
      if (!mounted) return;
      final statusText =
          res['statusText']?.toString().trim().isNotEmpty == true
          ? res['statusText'].toString().trim()
          : '同步完成（新增 ${res['inserted'] ?? 0}，更新 ${res['updated'] ?? 0}，删除 ${res['removed'] ?? 0}）';
      showAdminSnack(context, statusText);
      await _loadAll();
    } on Object catch (e) {
      if (mounted) {
        showAdminSnack(context, '零 JS 源同步失败：$e', isError: true);
      }
      await _loadAll();
    } finally {
      if (mounted) setState(() => _syncing = false);
    }
  }

  Future<void> _exportZeroJsJson() async {
    setState(() => _exporting = true);
    try {
      final res = await widget.api.exportZeroJsSources();
      final jsonStr = res['json']?.toString() ?? '';
      final count = res['count'] ?? 0;
      if (jsonStr.isEmpty) {
        if (mounted) showAdminSnack(context, '当前没有可导出的零 JS HTTP 音源', isError: true);
        return;
      }
      await Clipboard.setData(ClipboardData(text: jsonStr));
      if (!mounted) return;
      showAdminSnack(context, '已复制 $count 个零 JS 源的脱敏 JSON，可直接提交到 GitHub 或自建地址');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '导出失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _exporting = false);
    }
  }

  Future<void> _openEditor({
    Map<String, dynamic>? existing,
    String kind = 'http_template',
  }) async {
    final ok = await showSourceEditorDialog(
      context,
      api: widget.api,
      existing: existing,
      initialKind: kind,
    );
    if (ok && mounted) {
      showAdminSnack(context, '音源节点已保存');
      await _loadAll();
    }
  }

  Future<void> _testNode(int id) async {
    setState(() => _testingId = id);
    try {
      final res = await widget.api.testSource(id);
      if (!mounted) return;
      final st = res['status']?.toString() ?? 'unknown';
      final lat = res['latencyMs'] ?? 0;
      final detail = res['detail']?.toString() ?? res['error']?.toString() ?? '';
      showAdminSnack(
        context,
        '探测结果：$st (${lat}ms) $detail',
        isError: st != 'healthy',
      );
      await _loadAll();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '测试失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _testingId = null);
    }
  }

  Future<void> _deleteNode(int id) async {
    try {
      await widget.api.deleteSource(id);
      await _loadAll();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '删除失败：$e', isError: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    return RefreshIndicator(
      onRefresh: _loadAll,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          _buildRemoteSyncCard(),
          const SizedBox(height: 12),
          AdminSectionCard(
            title: 'Tier 2 声明式 HTTP & Tier 4 外部 lxserver 音源节点',
            subtitle: '按优先级热调度。零 JS 节点可播时直接出流，遇试听或异常时自动回落同平台 VIP 号池。',
            child: Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                FilledButton.icon(
                  onPressed: () => _openEditor(kind: 'http_template'),
                  icon: const Icon(Icons.add_rounded, size: 16),
                  label: const Text('新增零 JS HTTP 音源'),
                ),
                FilledButton.tonal(
                  onPressed: () => _openEditor(kind: 'lxserver_rest'),
                  child: const Text('+ 外部 lxserver (REST)'),
                ),
                OutlinedButton(
                  onPressed: () => _openEditor(kind: 'lxserver_subsonic'),
                  child: const Text('+ 外部 lxserver (Subsonic)'),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),
          AdminSectionCard(
            title: '已配置节点（${_sources.length}）',
            child: _loading && _sources.isEmpty
                ? const Padding(
                    padding: EdgeInsets.symmetric(vertical: 24),
                    child: Center(child: CircularProgressIndicator()),
                  )
                : _sources.isEmpty
                ? Padding(
                    padding: const EdgeInsets.symmetric(vertical: 20),
                    child: Text(
                      '暂无外部/声明式音源节点，可点击上方「立即从远端拉取并写入」或「导入内置 12 源预设」。',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: AppColors.textMuted, fontSize: 12.5),
                    ),
                  )
                : Column(
                    children: <Widget>[
                      for (final node in _sources) _buildNodeCard(node),
                    ],
                  ),
          ),
        ],
      ),
    );
  }

  Widget _buildRemoteSyncCard() {
    return AdminSectionCard(
      key: const ValueKey<String>('zerojs-remote-sync-card'),
      title: '远端零 JS 音源配置同步（Android / iOS / macOS / Windows 共享）',
      subtitle:
          '从可自由修改的 JSON 远端路径（支持 GitHub Raw / Blob、jsDelivr、Gitee 或自建 HTTP 地址）拉取并写入六平台零 JS 源，绝不覆盖私有密钥与外部节点。',
      child: Material(
        type: MaterialType.transparency,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            TextField(
              key: const ValueKey<String>('zerojs-sync-url-field'),
              controller: _syncUrlCtrl,
              decoration: InputDecoration(
                labelText: '远端零 JS 配置 JSON 路径（可自由修改）',
                hintText: _defaultSyncUrl,
                prefixIcon: const Icon(Icons.cloud_sync_rounded, size: 18),
              ),
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: <Widget>[
                for (final preset in _syncPresets)
                  ActionChip(
                    avatar: const Icon(Icons.link_rounded, size: 14),
                    label: Text(
                      preset['label']?.toString() ?? '预设源',
                      style: const TextStyle(fontSize: 11.5),
                    ),
                    onPressed: () {
                      final u = preset['url']?.toString() ?? '';
                      if (u.isNotEmpty) {
                        setState(() => _syncUrlCtrl.text = u);
                      }
                    },
                  ),
                ActionChip(
                  avatar: const Icon(Icons.restore_rounded, size: 14),
                  label: const Text('恢复默认路径', style: TextStyle(fontSize: 11.5)),
                  onPressed: () =>
                      setState(() => _syncUrlCtrl.text = _defaultSyncUrl),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 12,
              runSpacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                Text(
                  '写入策略：',
                  style: TextStyle(
                    color: AppColors.textSecondary,
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                ChoiceChip(
                  key: const ValueKey<String>('zerojs-sync-mode-merge'),
                  label: const Text('合并更新（保留本地自建源）'),
                  selected: _syncMode == 'merge',
                  onSelected: (_) => setState(() => _syncMode = 'merge'),
                ),
                ChoiceChip(
                  key: const ValueKey<String>('zerojs-sync-mode-replace'),
                  label: const Text('覆盖全部零 JS 源'),
                  selected: _syncMode == 'replace',
                  onSelected: (_) => setState(() => _syncMode = 'replace'),
                ),
              ],
            ),
            const SizedBox(height: 6),
            SwitchListTile(
              key: const ValueKey<String>('zerojs-sync-auto-switch'),
              contentPadding: EdgeInsets.zero,
              dense: true,
              title: const Text('启动客户端时后台自动拉取最新零 JS 源'),
              subtitle: Text(
                '开启后每次启动应用将在后台静默按「合并更新」同步远端配置',
                style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
              ),
              value: _autoSyncOnStart,
              onChanged: _savingSyncCfg
                  ? null
                  : (v) {
                      setState(() => _autoSyncOnStart = v);
                      _saveSyncConfig(overrideAuto: v);
                    },
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                FilledButton.icon(
                  key: const ValueKey<String>('zerojs-sync-pull-btn'),
                  onPressed: _syncing ? null : () => _pullZeroJs(useBuiltin: false),
                  icon: _syncing
                      ? const SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.sync_rounded, size: 16),
                  label: Text(_syncing ? '正在同步…' : '立即从远端拉取并写入'),
                ),
                FilledButton.tonalIcon(
                  key: const ValueKey<String>('zerojs-sync-save-btn'),
                  onPressed: _savingSyncCfg ? null : () => _saveSyncConfig(),
                  icon: const Icon(Icons.save_outlined, size: 16),
                  label: const Text('保存路径'),
                ),
                OutlinedButton.icon(
                  key: const ValueKey<String>('zerojs-sync-builtin-btn'),
                  onPressed: _syncing ? null : () => _pullZeroJs(useBuiltin: true),
                  icon: const Icon(Icons.inventory_2_outlined, size: 16),
                  label: const Text('导入内置 12 源预设'),
                ),
                OutlinedButton.icon(
                  key: const ValueKey<String>('zerojs-export-json-btn'),
                  onPressed: _exporting ? null : _exportZeroJsJson,
                  icon: const Icon(Icons.copy_all_rounded, size: 16),
                  label: const Text('复制当前零 JS JSON'),
                ),
              ],
            ),
            if (_lastSyncStatus.isNotEmpty || _lastSyncedAt > 0) ...<Widget>[
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                decoration: BoxDecoration(
                  color: AppColors.surfaceRaised,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: AppColors.border),
                ),
                child: Text(
                  '最近同步（${formatUnixTime(_lastSyncedAt)}）：$_lastSyncStatus',
                  style: TextStyle(
                    color: _lastSyncStatus.contains('失败')
                        ? AppColors.error
                        : AppColors.textSecondary,
                    fontSize: 11.5,
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _buildNodeCard(Map<String, dynamic> node) {
    final id = int.tryParse(node['id']?.toString() ?? '') ?? 0;
    final kind = node['kind']?.toString() ?? '';
    final enabled = node['enabled'] == true;
    final health = node['healthStatus']?.toString() ?? 'unknown';
    final latency = node['lastLatencyMs'] ?? 0;
    final platforms = (node['platforms'] is List)
        ? (node['platforms'] as List).map((e) => e.toString()).join(', ')
        : '';
    final targetInfo = kind == 'http_template'
        ? ((node['allowedDomains'] is List)
              ? (node['allowedDomains'] as List).join(', ')
              : '')
        : (node['baseUrl']?.toString() ?? '');
    final healthColor = health == 'healthy'
        ? AppColors.accentStrong
        : health == 'unhealthy'
        ? AppColors.error
        : AppColors.textMuted;

    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: AppColors.surfaceRaised,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              AdminBadge(label: '#${node['priority'] ?? 100}', color: AppColors.info),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  node['name']?.toString() ?? '未命名节点',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              AdminBadge(
                label: '$health${latency != 0 ? ' · ${latency}ms' : ''}',
                color: healthColor,
              ),
            ],
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              AdminBadge(
                label: kind == 'http_template'
                    ? 'Tier2 声明式HTTP'
                    : kind == 'lxserver_rest'
                    ? 'Tier4 lxserver REST'
                    : 'Tier4 Subsonic',
                color: AppColors.accent,
              ),
              if (!enabled) AdminBadge(label: '已停用', color: AppColors.textMuted),
              if (platforms.isNotEmpty)
                AdminBadge(label: '平台: $platforms', color: AppColors.textSecondary),
            ],
          ),
          if (targetInfo.isNotEmpty) ...<Widget>[
            const SizedBox(height: 6),
            Text(
              targetInfo,
              style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
            ),
          ],
          const SizedBox(height: 10),
          Wrap(
            spacing: 6,
            children: <Widget>[
              FilledButton.tonal(
                onPressed: _testingId == id ? null : () => _testNode(id),
                child: Text(_testingId == id ? '探测中…' : '实时探测'),
              ),
              OutlinedButton(
                onPressed: () => _openEditor(existing: node),
                child: const Text('编辑'),
              ),
              TextButton(
                onPressed: () => _deleteNode(id),
                style: TextButton.styleFrom(foregroundColor: AppColors.error),
                child: const Text('删除'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
