import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// 播放解析瀑布流诊断工具与最近解析审计日志页。
class AdminDiagnosticTab extends StatefulWidget {
  const AdminDiagnosticTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminDiagnosticTab> createState() => _AdminDiagnosticTabState();
}

class _AdminDiagnosticTabState extends State<AdminDiagnosticTab> {
  String _source = 'tx';
  String _quality = 'flac';
  bool _allowFallback = true;
  bool _allowCrossSource = true;
  final _trackIdCtrl = TextEditingController(text: '97773');
  final _midCtrl = TextEditingController(text: '0039MnYb0qxYhV');
  final _nameCtrl = TextEditingController(text: '晴天');
  final _artistCtrl = TextEditingController(text: '周杰伦');

  bool _running = false;
  Map<String, dynamic>? _result;
  List<Map<String, dynamic>> _logs = const <Map<String, dynamic>>[];

  @override
  void initState() {
    super.initState();
    _loadLogs();
  }

  @override
  void dispose() {
    _trackIdCtrl.dispose();
    _midCtrl.dispose();
    _nameCtrl.dispose();
    _artistCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadLogs() async {
    try {
      final list = await widget.api.listResolveLogs(limit: 50);
      if (!mounted) return;
      setState(() => _logs = list);
    } on Object {
      // Ignore transient log load errors.
    }
  }

  Future<void> _runDiagnostic() async {
    setState(() {
      _running = true;
      _result = null;
    });
    try {
      final res = await widget.api.runDiagnosticResolve(
        source: _source,
        trackId: _trackIdCtrl.text.trim(),
        mid: _midCtrl.text.trim(),
        name: _nameCtrl.text.trim(),
        artist: _artistCtrl.text.trim(),
        quality: _quality,
        allowFallback: _allowFallback,
        allowCrossSource: _allowCrossSource,
      );
      if (!mounted) return;
      setState(() => _result = res);
      await _loadLogs();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '解析诊断失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _running = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final res = _result;
    final attempts = (res?['attempts'] is List)
        ? (res!['attempts'] as List).whereType<Map>().toList()
        : const <Map>[];

    return RefreshIndicator(
      onRefresh: _loadLogs,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          AdminSectionCard(
            title: '多源播放解析瀑布流诊断',
            subtitle: '实测当前策略下各层级提供者、跨源打分匹配与 Range 0-0 探活链路。',
            trailing: FilledButton.icon(
              onPressed: _running ? null : _runDiagnostic,
              icon: _running
                  ? const SizedBox.square(
                      dimension: 14,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.play_arrow_rounded, size: 17),
              label: Text(_running ? '解析中…' : '执行诊断'),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Expanded(
                      child: DropdownButtonFormField<String>(
                        initialValue: _source,
                        decoration: const InputDecoration(labelText: '目标平台'),
                        items: <DropdownMenuItem<String>>[
                          for (final p in kMusicPlatforms)
                            DropdownMenuItem(value: p.id, child: Text('${p.label} (${p.id})')),
                        ],
                        onChanged: (v) => setState(() => _source = v ?? 'tx'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: DropdownButtonFormField<String>(
                        initialValue: _quality,
                        decoration: const InputDecoration(labelText: '目标音质'),
                        items: const <DropdownMenuItem<String>>[
                          DropdownMenuItem(value: 'master', child: Text('master (母带)')),
                          DropdownMenuItem(value: 'flac', child: Text('flac (无损)')),
                          DropdownMenuItem(value: '320k', child: Text('320k (高品)')),
                          DropdownMenuItem(value: '128k', child: Text('128k (标准)')),
                        ],
                        onChanged: (v) => setState(() => _quality = v ?? 'flac'),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _trackIdCtrl,
                        decoration: const InputDecoration(labelText: '歌曲 ID / Hash'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _midCtrl,
                        decoration: const InputDecoration(labelText: 'MID (QQ 选填)'),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _nameCtrl,
                        decoration: const InputDecoration(labelText: '歌名'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _artistCtrl,
                        decoration: const InputDecoration(labelText: '歌手'),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Wrap(
                  spacing: 12,
                  children: <Widget>[
                    FilterChip(
                      label: const Text('允许音质降级'),
                      selected: _allowFallback,
                      onSelected: (v) => setState(() => _allowFallback = v),
                    ),
                    FilterChip(
                      label: const Text('允许跨平台换源'),
                      selected: _allowCrossSource,
                      onSelected: (v) => setState(() => _allowCrossSource = v),
                    ),
                  ],
                ),
                if (res != null) ...<Widget>[
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: res['available'] == true
                          ? AppColors.accentSoft
                          : AppColors.error.withValues(alpha: 0.14),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          res['available'] == true
                              ? '✅ 解析成功：${res['resolvedProvider']} (${res['resolvedSource']} · ${res['quality']}) · ${res['latencyMs']}ms'
                              : '❌ 解析失败：${res['reason'] ?? '无可用音源'} · ${res['latencyMs'] ?? 0}ms',
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 13,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        if (res['proxyUrl']?.toString().isNotEmpty == true) ...<Widget>[
                          const SizedBox(height: 6),
                          TextButton.icon(
                            onPressed: () => copyAdminText(
                              context,
                              widget.api.resolvePublicUrl(res['proxyUrl'].toString()),
                              message: '本地音频代理直链已复制',
                            ),
                            icon: const Icon(Icons.copy_rounded, size: 15),
                            label: const Text('复制本次解析本地音频流地址'),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
                if (attempts.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 10),
                  for (final att in attempts)
                    Container(
                      margin: const EdgeInsets.only(bottom: 6),
                      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                      decoration: BoxDecoration(
                        color: AppColors.surfaceRaised,
                        borderRadius: BorderRadius.circular(8),
                        border: Border.all(color: AppColors.border),
                      ),
                      child: Row(
                        children: <Widget>[
                          AdminBadge(
                            label: att['status']?.toString() ?? '',
                            color: att['status'] == 'ok'
                                ? AppColors.accentStrong
                                : att['status'] == 'timeout'
                                ? AppColors.warning
                                : AppColors.error,
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Text(
                              '${att['stage']} · ${att['provider']} (${att['source']}/${att['quality']}) ${att['reason'] ?? ''}',
                              style: TextStyle(color: AppColors.textSecondary, fontSize: 11.5),
                            ),
                          ),
                          Text(
                            '${att['latencyMs'] ?? 0}ms',
                            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                          ),
                        ],
                      ),
                    ),
                ],
              ],
            ),
          ),
          const SizedBox(height: 12),

          AdminSectionCard(
            title: '最近播放解析日志（${_logs.length}）',
            trailing: IconButton(
              onPressed: _loadLogs,
              icon: const Icon(Icons.refresh_rounded, size: 18),
            ),
            child: _logs.isEmpty
                ? Text('暂无解析日志。', style: TextStyle(color: AppColors.textMuted, fontSize: 12))
                : Column(
                    children: <Widget>[
                      for (final log in _logs.take(30))
                        ListTile(
                          dense: true,
                          contentPadding: EdgeInsets.zero,
                          leading: AdminBadge(
                            label: adminSourceLabel(log['source']?.toString() ?? ''),
                            color: adminSourceColor(log['source']?.toString() ?? ''),
                          ),
                          title: Text(
                            '${log['trackName']?.toString().isNotEmpty == true ? log['trackName'] : log['trackId']} (${log['requestedQuality']})',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: AppColors.textPrimary, fontSize: 12.5),
                          ),
                          subtitle: Text(
                            '${formatUnixTime(log['createdAt'])} · ${log['resolvedProvider'] ?? '—'} · ${log['latencyMs'] ?? 0}ms',
                            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                          ),
                          trailing: AdminBadge(
                            label: log['success'] == true
                                ? (log['resolvedQuality']?.toString() ?? 'ok')
                                : '失败',
                            color: log['success'] == true
                                ? AppColors.accentStrong
                                : AppColors.error,
                          ),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}
