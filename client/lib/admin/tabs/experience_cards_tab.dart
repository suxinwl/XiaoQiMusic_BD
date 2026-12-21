import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// QQ / 网易云 VIP 体验卡池、已有 VIP 自动产卡与轮询接力管理页。
class AdminExperienceCardsTab extends StatefulWidget {
  const AdminExperienceCardsTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminExperienceCardsTab> createState() =>
      _AdminExperienceCardsTabState();
}

class _AdminExperienceCardsTabState extends State<AdminExperienceCardsTab> {
  bool _loading = true;
  bool _busy = false;
  String _platformFilter = 'all';
  Map<String, dynamic>? _summary;
  List<Map<String, dynamic>> _cards = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _claims = const <Map<String, dynamic>>[];
  Map<String, dynamic>? _settings;
  String? _lastReport;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final results = await Future.wait<Map<String, dynamic>>(<Future<Map<String, dynamic>>>[
        widget.api.listExperienceCards(limit: 40),
        widget.api.getSettings(),
      ]);
      if (!mounted) return;
      final cardRes = results[0];
      final setRes = results[1];
      setState(() {
        _summary = cardRes['summary'] is Map
            ? Map<String, dynamic>.from(cardRes['summary'] as Map)
            : null;
        _cards = (cardRes['cards'] is List)
            ? (cardRes['cards'] as List)
                  .whereType<Map>()
                  .map((e) => Map<String, dynamic>.from(e))
                  .toList()
            : <Map<String, dynamic>>[];
        _claims = (cardRes['claims'] is List)
            ? (cardRes['claims'] as List)
                  .whereType<Map>()
                  .map((e) => Map<String, dynamic>.from(e))
                  .toList()
            : <Map<String, dynamic>>[];
        _settings = setRes['settings'] is Map
            ? Map<String, dynamic>.from(setRes['settings'] as Map)
            : null;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _loading = false);
      showAdminSnack(context, '加载体验卡池失败：$e', isError: true);
    }
  }

  Future<void> _savePolicy() async {
    final s = _settings;
    if (s == null) return;
    setState(() => _busy = true);
    try {
      await widget.api.saveSettings(s);
      if (mounted) showAdminSnack(context, '体验卡与接力策略已保存并热生效');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '保存失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openImportDialog() async {
    final textCtrl = TextEditingController();
    String src = '';
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setLocal) => AlertDialog(
          backgroundColor: AppColors.surface,
          title: const Text('导入 VIP 体验卡链接'),
          content: SizedBox(
            width: 420,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                DropdownButtonFormField<String>(
                  initialValue: src,
                  decoration: const InputDecoration(labelText: '平台（留空自动识别）'),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem(value: '', child: Text('自动识别')),
                    DropdownMenuItem(value: 'tx', child: Text('QQ 音乐 (tx)')),
                    DropdownMenuItem(value: 'wy', child: Text('网易云 (wy)')),
                  ],
                  onChanged: (v) => setLocal(() => src = v ?? ''),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: textCtrl,
                  maxLines: 5,
                  decoration: const InputDecoration(
                    labelText: '粘贴体验卡链接 / cardid / token（每行一条）',
                  ),
                ),
              ],
            ),
          ),
          actions: <Widget>[
            TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
            FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('导入并探测')),
          ],
        ),
      ),
    );
    final rawText = textCtrl.text.trim();
    textCtrl.dispose();
    if (ok != true || rawText.isEmpty) return;
    setState(() => _busy = true);
    try {
      await widget.api.addExperienceCards(rawText: rawText, source: src);
      if (mounted) showAdminSnack(context, '体验卡导入成功');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '导入失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _runAutoIssue() async {
    setState(() => _busy = true);
    try {
      final res = await widget.api.autoIssueExperienceCards(
        source: _platformFilter == 'all' ? '' : _platformFilter,
      );
      if (!mounted) return;
      setState(() => _lastReport = '自动产卡结果：${res['reason'] ?? '完成'}');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '自动产卡失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _runRelay({required bool force}) async {
    setState(() => _busy = true);
    try {
      final res = await widget.api.relayExperienceCards(
        source: _platformFilter == 'wy' ? 'wy' : 'tx',
        force: force,
      );
      if (!mounted) return;
      setState(() => _lastReport = '轮询接力结果：${res['reason'] ?? '完成'}');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '轮询接力失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = _settings;
    final sum = _summary ?? const <String, dynamic>{};
    final filteredCards = _cards.where((c) {
      if (_platformFilter == 'all') return true;
      return (c['source']?.toString() ?? 'tx') == _platformFilter;
    }).toList();

    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          AdminSectionCard(
            title: '会员体验卡池与自动轮询接力（QQ / 网易云 / 酷狗每日 VIP）',
            subtitle: '支持已有 VIP 账号一键产卡入池、缺口自动轮询接力及酷狗概念版每日自动领 VIP。',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: <Widget>[
                    FilledButton.icon(
                      onPressed: _busy ? null : _openImportDialog,
                      icon: const Icon(Icons.add_card_rounded, size: 16),
                      label: const Text('导入体验卡链接'),
                    ),
                    FilledButton.tonal(
                      onPressed: _busy ? null : _runAutoIssue,
                      child: const Text('已有 VIP 自动产卡'),
                    ),
                    OutlinedButton(
                      onPressed: _busy ? null : () => _runRelay(force: false),
                      child: const Text('按策略轮询接力'),
                    ),
                    OutlinedButton(
                      onPressed: _busy ? null : () => _runRelay(force: true),
                      child: const Text('强制领 1 张'),
                    ),
                  ],
                ),
                if (_summary != null) ...<Widget>[
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: <Widget>[
                      AdminBadge(
                        label: 'QQ VIP ${sum['coveredVipCount'] ?? 0}/${sum['minActiveVips'] ?? 1} · 可用卡 ${sum['activeCardCount'] ?? 0}',
                        color: adminSourceColor('tx'),
                      ),
                      AdminBadge(
                        label: '网易云 VIP ${sum['wyCoveredVipCount'] ?? 0} · 可用卡 ${sum['wyActiveCardCount'] ?? 0}',
                        color: adminSourceColor('wy'),
                      ),
                      AdminBadge(
                        label: '本月冷却 QQ:${sum['monthlyCooldownCount'] ?? 0} 网易云:${sum['wyMonthlyCooldownCount'] ?? 0}',
                        color: AppColors.textSecondary,
                      ),
                    ],
                  ),
                ],
                if (_lastReport != null) ...<Widget>[
                  const SizedBox(height: 10),
                  Container(
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: AppColors.accentSoft,
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Text(
                      _lastReport!,
                      style: TextStyle(color: AppColors.textPrimary, fontSize: 12),
                    ),
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(height: 12),

          if (s != null)
            AdminSectionCard(
              title: '自动产卡与轮询策略',
              trailing: FilledButton(
                onPressed: _busy ? null : _savePolicy,
                child: const Text('保存策略'),
              ),
              child: Column(
                children: <Widget>[
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('启用会员体验卡领取', style: TextStyle(fontSize: 13.5)),
                    subtitle: const Text('开启后才允许手动领卡或自动轮询接力', style: TextStyle(fontSize: 11.5)),
                    value: s['enableExperienceCard'] == true,
                    onChanged: (v) => setState(() => s['enableExperienceCard'] = v),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('已有 VIP 自动产卡入池', style: TextStyle(fontSize: 13.5)),
                    value: s['experienceCardAutoIssue'] == true,
                    onChanged: s['enableExperienceCard'] == true
                        ? (v) => setState(() => s['experienceCardAutoIssue'] = v)
                        : null,
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('开启后台自动轮询接力', style: TextStyle(fontSize: 13.5)),
                    value: s['experienceCardAutoRelay'] == true,
                    onChanged: s['enableExperienceCard'] == true
                        ? (v) => setState(() => s['experienceCardAutoRelay'] = v)
                        : null,
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('酷狗概念版每日自动领 1 天畅听 VIP', style: TextStyle(fontSize: 13.5)),
                    value: s['kugouAutoDailyVip'] == true,
                    onChanged: (v) => setState(() => s['kugouAutoDailyVip'] = v),
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: <Widget>[
                      Expanded(
                        child: TextFormField(
                          initialValue: (s['experienceCardMinActiveVips'] ?? 1).toString(),
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(labelText: '保底有效 VIP 数 (1~10)'),
                          onChanged: (v) => s['experienceCardMinActiveVips'] = int.tryParse(v) ?? 1,
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: TextFormField(
                          initialValue: (s['experienceCardLeadHours'] ?? 6).toString(),
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(labelText: '提前接力窗口(小时 0~72)'),
                          onChanged: (v) => s['experienceCardLeadHours'] = int.tryParse(v) ?? 6,
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          const SizedBox(height: 12),

          AdminSectionCard(
            title: '体验卡池列表（${filteredCards.length}）',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Wrap(
                  spacing: 6,
                  children: <Widget>[
                    ChoiceChip(
                      label: Text('全部 (${_cards.length})'),
                      selected: _platformFilter == 'all',
                      onSelected: (_) => setState(() => _platformFilter = 'all'),
                    ),
                    ChoiceChip(
                      label: const Text('QQ 音乐'),
                      selected: _platformFilter == 'tx',
                      onSelected: (_) => setState(() => _platformFilter = 'tx'),
                    ),
                    ChoiceChip(
                      label: const Text('网易云'),
                      selected: _platformFilter == 'wy',
                      onSelected: (_) => setState(() => _platformFilter = 'wy'),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                if (_loading && _cards.isEmpty)
                  const Center(child: CircularProgressIndicator())
                else if (filteredCards.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 16),
                    child: Text(
                      '暂无体验卡记录。',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                    ),
                  )
                else
                  for (final card in filteredCards) _buildCardItem(card),
              ],
            ),
          ),
          const SizedBox(height: 12),

          AdminSectionCard(
            title: '最近领卡与酷狗每日 VIP 日志（${_claims.length}）',
            child: _claims.isEmpty
                ? Text('暂无领卡记录。', style: TextStyle(color: AppColors.textMuted, fontSize: 12))
                : Column(
                    children: <Widget>[
                      for (final cl in _claims.take(25))
                        ListTile(
                          dense: true,
                          contentPadding: EdgeInsets.zero,
                          leading: AdminBadge(
                            label: adminSourceLabel(cl['source']?.toString() ?? 'tx'),
                            color: adminSourceColor(cl['source']?.toString() ?? 'tx'),
                          ),
                          title: Text(
                            '${cl['maskedAccountId'] ?? ''} ${cl['accountNickname'] ?? ''} · ${cl['status'] ?? ''}',
                            style: TextStyle(color: AppColors.textPrimary, fontSize: 12.5),
                          ),
                          subtitle: Text(
                            '${formatUnixTime(cl['createdAt'])} · ${cl['message'] ?? ''}',
                            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                          ),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }

  Widget _buildCardItem(Map<String, dynamic> card) {
    final id = int.tryParse(card['id']?.toString() ?? '') ?? 0;
    final src = card['source']?.toString() ?? 'tx';
    final enabled = card['enabled'] == true;
    final left = int.tryParse(card['leftQuota']?.toString() ?? '') ?? -1;
    final total = int.tryParse(card['totalQuota']?.toString() ?? '') ?? 0;
    final rawLink = card['rawLink']?.toString() ?? '';

    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: AppColors.surfaceRaised,
        borderRadius: BorderRadius.circular(10),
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
                  card['title']?.toString().isNotEmpty == true
                      ? '${card['title']} (${card['cardId']})'
                      : card['cardId']?.toString() ?? '',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: AppColors.textPrimary, fontSize: 12.5, fontWeight: FontWeight.w700),
                ),
              ),
              AdminBadge(
                label: left >= 0 ? '余量 $left/$total' : (card['status']?.toString() ?? 'active'),
                color: enabled ? AppColors.accentStrong : AppColors.textMuted,
              ),
            ],
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              if (rawLink.isNotEmpty)
                OutlinedButton(
                  onPressed: () => copyAdminText(context, rawLink, message: '体验卡链接已复制'),
                  child: const Text('复制链接'),
                ),
              OutlinedButton(
                onPressed: _busy
                    ? null
                    : () async {
                        setState(() => _busy = true);
                        try {
                          await widget.api.checkExperienceCard(id);
                          await _load();
                        } on Object catch (e) {
                          if (mounted) showAdminSnack(context, '探测失败：$e', isError: true);
                        } finally {
                          if (mounted) setState(() => _busy = false);
                        }
                      },
                child: const Text('探测余量'),
              ),
              OutlinedButton(
                onPressed: _busy
                    ? null
                    : () async {
                        await widget.api.updateExperienceCard(id, enabled: !enabled);
                        await _load();
                      },
                child: Text(enabled ? '停用' : '启用'),
              ),
              TextButton(
                onPressed: _busy
                    ? null
                    : () async {
                        await widget.api.deleteExperienceCard(id);
                        await _load();
                      },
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
