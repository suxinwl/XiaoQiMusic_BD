import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';
import '../dialogs/account_login_dialogs.dart';

/// Tier 1 六平台账号号池与自动续签管理页。
class AdminAccountsTab extends StatefulWidget {
  const AdminAccountsTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminAccountsTab> createState() => _AdminAccountsTabState();
}

class _AdminAccountsTabState extends State<AdminAccountsTab> {
  List<Map<String, dynamic>> _accounts = const <Map<String, dynamic>>[];
  bool _loading = true;
  bool _checkingAll = false;
  int? _busyAccountId;
  String _platformFilter = 'all';
  String _statusFilter = 'all';
  final _searchCtrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final list = await widget.api.listAccounts();
      if (!mounted) return;
      setState(() {
        _accounts = list;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _loading = false);
      showAdminSnack(context, '加载账号失败：$e', isError: true);
    }
  }

  List<Map<String, dynamic>> get _filtered {
    final q = _searchCtrl.text.trim().toLowerCase();
    return _accounts.where((acc) {
      final src = acc['source']?.toString() ?? '';
      if (_platformFilter != 'all' && src != _platformFilter) return false;
      if (_statusFilter == 'pool' && acc['poolEnabled'] != true) return false;
      if (_statusFilter == 'non_pool' && acc['poolEnabled'] == true) return false;
      if (_statusFilter == 'vip' && !isAccountVipActive(acc)) return false;
      if (_statusFilter == 'invalid' && acc['loginValid'] == true) return false;
      if (q.isNotEmpty) {
        final hay =
            '${acc['nickname'] ?? ''} ${acc['maskedAccountId'] ?? ''} $src'.toLowerCase();
        if (!hay.contains(q)) return false;
      }
      return true;
    }).toList();
  }

  Future<void> _startQr(String source) async {
    final ok = await showAdminQrLoginDialog(context, api: widget.api, source: source);
    if (ok && mounted) {
      showAdminSnack(context, '${adminSourceLabel(source)} 账号绑定成功');
      await _load();
    }
  }

  Future<void> _startSms(String source) async {
    final ok = await showAdminSmsLoginDialog(context, api: widget.api, source: source);
    if (ok && mounted) {
      showAdminSnack(context, '${adminSourceLabel(source)} 短信登录绑定成功');
      await _load();
    }
  }

  Future<void> _startKuwoMigu(String source) async {
    final ok = await showAdminKuwoMiguLoginDialog(
      context,
      api: widget.api,
      source: source,
    );
    if (ok && mounted) {
      showAdminSnack(context, '${adminSourceLabel(source)} 账号绑定成功');
      await _load();
    }
  }

  Future<void> _startManual() async {
    final ok = await showAdminManualAccountDialog(context, api: widget.api);
    if (ok && mounted) {
      showAdminSnack(context, '手动凭据已保存');
      await _load();
    }
  }

  Future<void> _checkAll() async {
    setState(() => _checkingAll = true);
    try {
      final list = await widget.api.checkAllAccounts();
      if (!mounted) return;
      setState(() => _accounts = list);
      showAdminSnack(context, '已完成全量账号巡检与续签');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '巡检失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _checkingAll = false);
    }
  }

  Future<void> _togglePool(Map<String, dynamic> acc) async {
    final id = int.tryParse(acc['id']?.toString() ?? '') ?? 0;
    final next = acc['poolEnabled'] != true;
    setState(() => _busyAccountId = id);
    try {
      await widget.api.toggleAccountPool(id, next);
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '操作失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busyAccountId = null);
    }
  }

  Future<void> _refreshAccount(int id) async {
    setState(() => _busyAccountId = id);
    try {
      await widget.api.refreshAccount(id);
      if (mounted) showAdminSnack(context, '账号已续签刷新');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '续签失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busyAccountId = null);
    }
  }

  Future<void> _shareVip(int id) async {
    setState(() => _busyAccountId = id);
    try {
      final res = await widget.api.shareAccountVip(id);
      if (!mounted) return;
      final link = res['shareUrl']?.toString() ?? res['rawLink']?.toString() ?? '';
      showAdminSnack(
        context,
        link.isNotEmpty ? '已生成体验卡并入池' : '已同步该 VIP 体验卡到卡池',
      );
      if (link.isNotEmpty) {
        await copyAdminText(context, link, message: '体验卡链接已同步入池并复制到剪贴板');
      }
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '生成体验卡失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busyAccountId = null);
    }
  }

  Future<void> _claimKugouDaily(int id) async {
    setState(() => _busyAccountId = id);
    try {
      final res = await widget.api.claimKugouDailyVip(id);
      if (!mounted) return;
      final msg = (res['result'] as Map?)?['message']?.toString() ?? '已执行今日酷狗 VIP 领取';
      showAdminSnack(context, msg);
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '领取失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busyAccountId = null);
    }
  }

  Future<void> _deleteAccount(int id) async {
    final confirm = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        backgroundColor: AppColors.surface,
        title: const Text('删除账号'),
        content: const Text('确定从本地号池移除此账号及其加密凭据？'),
        actions: <Widget>[
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('删除')),
        ],
      ),
    );
    if (confirm != true) return;
    setState(() => _busyAccountId = id);
    try {
      await widget.api.deleteAccount(id);
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '删除失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busyAccountId = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final filtered = _filtered;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          AdminSectionCard(
            title: '六平台账号登录与号池接入',
            subtitle: '所有登录凭据均以本机随机密钥 AES-256-GCM 加密落盘至本地 SQLite，后台自动保活与续签。',
            trailing: OutlinedButton.icon(
              onPressed: _checkingAll ? null : _checkAll,
              icon: _checkingAll
                  ? const SizedBox.square(
                      dimension: 14,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.health_and_safety_outlined, size: 16),
              label: Text(_checkingAll ? '巡检中…' : '全量巡检'),
            ),
            child: Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                FilledButton.icon(
                  onPressed: () => _startQr('tx'),
                  icon: const Icon(Icons.qr_code_2_rounded, size: 16),
                  label: const Text('QQ 扫码'),
                ),
                FilledButton.icon(
                  onPressed: () => _startQr('wy'),
                  icon: const Icon(Icons.qr_code_2_rounded, size: 16),
                  label: const Text('网易云扫码'),
                ),
                FilledButton.tonal(
                  onPressed: () => _startSms('wy'),
                  child: const Text('网易云短信'),
                ),
                FilledButton.icon(
                  onPressed: () => _startQr('kg'),
                  icon: const Icon(Icons.qr_code_2_rounded, size: 16),
                  label: const Text('酷狗扫码'),
                ),
                FilledButton.tonal(
                  onPressed: () => _startSms('kg'),
                  child: const Text('酷狗短信'),
                ),
                FilledButton.icon(
                  onPressed: () => _startQr('qs'),
                  icon: const Icon(Icons.qr_code_2_rounded, size: 16),
                  label: const Text('汽水扫码'),
                ),
                FilledButton.tonal(
                  onPressed: () => _startKuwoMigu('mg'),
                  child: const Text('咪咕登录'),
                ),
                FilledButton.tonal(
                  onPressed: () => _startKuwoMigu('kw'),
                  child: const Text('酷我登录'),
                ),
                OutlinedButton.icon(
                  onPressed: _startManual,
                  icon: const Icon(Icons.add_rounded, size: 16),
                  label: const Text('手动凭据 / Cookie'),
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),

          // Filter Bar
          AdminSectionCard(
            title: '已绑定账号（${filtered.length} / ${_accounts.length}）',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: <Widget>[
                    ChoiceChip(
                      label: Text('全部 (${_accounts.length})'),
                      selected: _platformFilter == 'all',
                      onSelected: (_) => setState(() => _platformFilter = 'all'),
                    ),
                    for (final p in kMusicPlatforms)
                      ChoiceChip(
                        label: Text(
                          '${p.label} (${_accounts.where((a) => a['source'] == p.id).length})',
                        ),
                        selected: _platformFilter == p.id,
                        onSelected: (_) => setState(() => _platformFilter = p.id),
                      ),
                  ],
                ),
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    SizedBox(
                      width: 156,
                      child: DropdownButtonFormField<String>(
                        initialValue: _statusFilter,
                        isDense: true,
                        isExpanded: true,
                        decoration: const InputDecoration(
                          contentPadding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                        ),
                        items: const <DropdownMenuItem<String>>[
                          DropdownMenuItem(value: 'all', child: Text('全部状态')),
                          DropdownMenuItem(value: 'pool', child: Text('已入号池')),
                          DropdownMenuItem(value: 'non_pool', child: Text('未入号池')),
                          DropdownMenuItem(value: 'vip', child: Text('活跃 VIP')),
                          DropdownMenuItem(value: 'invalid', child: Text('已失效')),
                        ],
                        onChanged: (v) => setState(() => _statusFilter = v ?? 'all'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _searchCtrl,
                        onChanged: (_) => setState(() {}),
                        decoration: const InputDecoration(
                          isDense: true,
                          hintText: '搜索昵称 / 脱敏账号…',
                          prefixIcon: Icon(Icons.search_rounded, size: 18),
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                if (_loading && _accounts.isEmpty)
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 24),
                    child: Center(child: CircularProgressIndicator()),
                  )
                else if (filtered.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 24),
                    child: Text(
                      '暂无匹配账号，点击上方任意平台按钮扫码或绑定凭据。',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: AppColors.textMuted, fontSize: 12.5),
                    ),
                  )
                else
                  for (final acc in filtered) _buildAccountCard(acc),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildAccountCard(Map<String, dynamic> acc) {
    final id = int.tryParse(acc['id']?.toString() ?? '') ?? 0;
    final src = acc['source']?.toString() ?? '';
    final vipActive = isAccountVipActive(acc);
    final valid = acc['loginValid'] == true;
    final poolEnabled = acc['poolEnabled'] == true;
    final busy = _busyAccountId == id;
    final expStr = formatVipExpiry(acc['vipExpiresAt']);
    final lastErr = acc['lastError']?.toString() ?? '';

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
              AdminBadge(label: adminSourceLabel(src), color: adminSourceColor(src)),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  '${(acc['nickname']?.toString().isNotEmpty == true ? acc['nickname'] : acc['maskedAccountId']) ?? '—'}  (${acc['maskedAccountId'] ?? ''})',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              AdminBadge(
                label: valid ? '有效' : '已失效',
                color: valid ? AppColors.accentStrong : AppColors.error,
              ),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              AdminBadge(
                label: acc['vipLabel']?.toString().isNotEmpty == true
                    ? acc['vipLabel'].toString()
                    : '普通用户',
                color: vipActive ? AppColors.accent : AppColors.textMuted,
              ),
              AdminBadge(
                label: poolEnabled ? '已入号池' : '未入号池',
                color: poolEnabled ? AppColors.info : AppColors.textMuted,
              ),
              AdminBadge(
                label: acc['renewStrategy']?.toString().isNotEmpty == true
                    ? acc['renewStrategy'].toString()
                    : '自动保活',
                color: AppColors.textSecondary,
              ),
            ],
          ),
          if (expStr.isNotEmpty) ...<Widget>[
            const SizedBox(height: 6),
            Text(
              expStr,
              style: TextStyle(
                color: vipActive ? AppColors.textMuted : AppColors.error,
                fontSize: 11.5,
              ),
            ),
          ],
          if (!valid && lastErr.isNotEmpty) ...<Widget>[
            const SizedBox(height: 4),
            Text(
              lastErr,
              style: TextStyle(color: AppColors.error, fontSize: 11.5),
            ),
          ],
          const SizedBox(height: 10),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              OutlinedButton(
                onPressed: busy ? null : () => _togglePool(acc),
                child: Text(poolEnabled ? '移出号池' : '加入号池'),
              ),
              OutlinedButton(
                onPressed: busy ? null : () => _refreshAccount(id),
                child: const Text('续签/刷新'),
              ),
              if ((src == 'tx' || src == 'wy') && valid && vipActive)
                FilledButton.tonal(
                  onPressed: busy ? null : () => _shareVip(id),
                  child: const Text('分享体验卡'),
                ),
              if (src == 'kg' && valid)
                FilledButton.tonal(
                  onPressed: busy ? null : () => _claimKugouDaily(id),
                  child: const Text('领今日 VIP'),
                ),
              TextButton(
                onPressed: busy ? null : () => _deleteAccount(id),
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
