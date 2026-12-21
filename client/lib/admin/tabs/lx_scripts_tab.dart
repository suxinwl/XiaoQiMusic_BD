import 'dart:convert';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../platform/app_platform.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// Tier 3 纯 Go goja 无 Node 受限 LX 脚本沙箱管理页（支持原生选文件、安全预审计与域名白名单）。
class AdminLxScriptsTab extends StatefulWidget {
  const AdminLxScriptsTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminLxScriptsTab> createState() => _AdminLxScriptsTabState();
}

class _AdminLxScriptsTabState extends State<AdminLxScriptsTab> {
  List<Map<String, dynamic>> _scripts = const <Map<String, dynamic>>[];
  Map<String, dynamic>? _settings;
  bool _loading = true;
  bool _busy = false;
  Map<String, dynamic>? _auditPreview;

  final _filenameCtrl = TextEditingController(text: 'my-source.js');
  final _domainsCtrl = TextEditingController();
  final _codeCtrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _filenameCtrl.dispose();
    _domainsCtrl.dispose();
    _codeCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final results = await Future.wait<dynamic>(<Future<dynamic>>[
        widget.api.listLxScripts(),
        widget.api.getSettings(),
      ]);
      if (!mounted) return;
      final setRes = results[1] as Map<String, dynamic>;
      setState(() {
        _scripts = results[0] as List<Map<String, dynamic>>;
        _settings = setRes['settings'] is Map
            ? Map<String, dynamic>.from(setRes['settings'] as Map)
            : null;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _loading = false);
      showAdminSnack(context, '加载 LX 脚本列表失败：$e', isError: true);
    }
  }

  Future<void> _toggleSandboxMaster(bool next) async {
    final s = _settings;
    if (s == null) return;
    setState(() => _busy = true);
    try {
      s['enableLxSandbox'] = next;
      await widget.api.saveSettings(s);
      if (mounted) {
        showAdminSnack(context, next ? '已开启纯 Go LX 受限沙箱' : '已关闭 LX 沙箱');
      }
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '切换失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pickJsFile() async {
    try {
      if (AppPlatform.current == AppPlatformKind.macOS) {
        await FilePicker.skipEntitlementsChecks();
      }
      final file = await FilePicker.pickFile(
        type: FileType.custom,
        allowedExtensions: const <String>['js', 'txt'],
      );
      if (file == null) return;
      final content = utf8.decode(await file.readAsBytes());
      if (!mounted) return;
      setState(() {
        _filenameCtrl.text = file.name;
        _codeCtrl.text = content;
        _auditPreview = null;
      });
      await _runPreAudit();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '读取脚本文件失败：$e', isError: true);
    }
  }

  Future<void> _runPreAudit() async {
    final code = _codeCtrl.text.trim();
    if (code.isEmpty) return;
    setState(() => _busy = true);
    try {
      final res = await widget.api.auditLxScript(code);
      if (!mounted) return;
      setState(() => _auditPreview = res);
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '预审计失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _appendDomain(String domain) {
    final existing = _domainsCtrl.text
        .split(RegExp(r'[,;\n]+'))
        .map((e) => e.trim())
        .where((e) => e.isNotEmpty)
        .toList();
    if (!existing.contains(domain)) {
      existing.add(domain);
      _domainsCtrl.text = existing.join(', ');
    }
  }

  Future<void> _importScript() async {
    final code = _codeCtrl.text.trim();
    if (code.isEmpty) return;
    final domains = _domainsCtrl.text
        .split(RegExp(r'[,;\n]+'))
        .map((e) => e.trim())
        .where((e) => e.isNotEmpty)
        .toList();
    setState(() => _busy = true);
    try {
      await widget.api.importLxScript(
        filename: _filenameCtrl.text.trim().isEmpty
            ? 'custom-source.js'
            : _filenameCtrl.text.trim(),
        code: code,
        allowedDomains: domains,
        enableNow: (_settings?['enableLxSandbox'] == true) && domains.isNotEmpty,
      );
      if (!mounted) return;
      _codeCtrl.clear();
      _domainsCtrl.clear();
      setState(() => _auditPreview = null);
      showAdminSnack(context, 'LX 脚本已通过审计并导入');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '导入失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sandboxOn = _settings?['enableLxSandbox'] == true;
    final auditMap = (_auditPreview?['audit'] is Map)
        ? Map<String, dynamic>.from(_auditPreview!['audit'] as Map)
        : null;

    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          AdminSectionCard(
            title: 'Tier 3 纯 Go goja 受限 LX 脚本沙箱',
            subtitle: '彻底无 Node.js / child_process / fs，每次执行限 3 秒 CPU 中断，外连强制每脚本独立域名白名单 + SSRF 防护。',
            trailing: Switch.adaptive(
              value: sandboxOn,
              onChanged: _busy ? null : _toggleSandboxMaster,
            ),
            child: AdminBadge(
              label: sandboxOn ? '沙箱总开关：已开启' : '沙箱总开关：默认关闭（更安全）',
              color: sandboxOn ? AppColors.warning : AppColors.accentStrong,
            ),
          ),
          const SizedBox(height: 12),

          AdminSectionCard(
            title: '安全导入与静态预审计（LX v2.0.0 脚本）',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: <Widget>[
                    FilledButton.tonalIcon(
                      onPressed: _busy ? null : _pickJsFile,
                      icon: const Icon(Icons.folder_open_rounded, size: 16),
                      label: const Text('选择本地 .js 文件'),
                    ),
                    OutlinedButton.icon(
                      onPressed: _busy ? null : _runPreAudit,
                      icon: const Icon(Icons.security_rounded, size: 16),
                      label: const Text('执行安全预审计'),
                    ),
                    FilledButton.icon(
                      onPressed: _busy ? null : _importScript,
                      icon: const Icon(Icons.upload_file_rounded, size: 16),
                      label: const Text('导入脚本'),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _filenameCtrl,
                  decoration: const InputDecoration(labelText: '脚本文件名'),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _domainsCtrl,
                  decoration: const InputDecoration(
                    labelText: '允许外连的域名白名单（启用前必填，逗号分隔）',
                    hintText: 'api.example.com, *.music.example.com',
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _codeCtrl,
                  maxLines: 6,
                  decoration: const InputDecoration(
                    labelText: 'LX 脚本源码 (.js)',
                    hintText: '粘贴或点击上方按钮选取本地 .js 文件…',
                  ),
                ),
                if (auditMap != null) ...<Widget>[
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: auditMap['passed'] == true
                          ? AppColors.accentSoft
                          : AppColors.error.withValues(alpha: 0.14),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          auditMap['passed'] == true
                              ? '✅ 静态审计通过 · 熵值 ${auditMap['entropy']} · ${auditMap['scriptByteLength']} 字节'
                              : '⛔ 发现高危恶意特征，已拦截导入！',
                          style: TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 12.5,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        if (auditMap['detectedDomains'] is List &&
                            (auditMap['detectedDomains'] as List).isNotEmpty) ...<Widget>[
                          const SizedBox(height: 8),
                          Wrap(
                            spacing: 6,
                            runSpacing: 6,
                            children: <Widget>[
                              for (final d in auditMap['detectedDomains'] as List)
                                ActionChip(
                                  label: Text('+ $d'),
                                  onPressed: () => setState(() => _appendDomain(d.toString())),
                                ),
                            ],
                          ),
                        ],
                        if (auditMap['findings'] is List &&
                            (auditMap['findings'] as List).isNotEmpty) ...<Widget>[
                          const SizedBox(height: 8),
                          for (final f in auditMap['findings'] as List)
                            if (f is Map)
                              Text(
                                '• [${(f['severity'] ?? '').toString().toUpperCase()}] ${f['message'] ?? ''}',
                                style: TextStyle(color: AppColors.textSecondary, fontSize: 11.5),
                              ),
                        ],
                      ],
                    ),
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(height: 12),

          AdminSectionCard(
            title: '已导入脚本（${_scripts.length}）',
            child: _loading && _scripts.isEmpty
                ? const Center(child: CircularProgressIndicator())
                : _scripts.isEmpty
                ? Text(
                    '暂无已导入的 LX 脚本。',
                    textAlign: TextAlign.center,
                    style: TextStyle(color: AppColors.textMuted, fontSize: 12.5),
                  )
                : Column(
                    children: <Widget>[
                      for (final sc in _scripts) _buildScriptCard(sc),
                    ],
                  ),
          ),
        ],
      ),
    );
  }

  Widget _buildScriptCard(Map<String, dynamic> sc) {
    final id = int.tryParse(sc['id']?.toString() ?? '') ?? 0;
    final enabled = sc['enabled'] == true;
    final auditStatus = sc['auditStatus']?.toString() ?? 'pending';
    final domains = (sc['allowedDomains'] is List)
        ? (sc['allowedDomains'] as List).join(', ')
        : '';
    final platforms = (sc['supportedSources'] is List)
        ? (sc['supportedSources'] as List).join(', ')
        : '';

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
              Expanded(
                child: Text(
                  '${sc['name'] ?? '未命名'} ${sc['version'] ?? ''}',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              AdminBadge(
                label: auditStatus,
                color: auditStatus == 'passed'
                    ? AppColors.accentStrong
                    : auditStatus == 'warned'
                    ? AppColors.warning
                    : AppColors.error,
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            '支持平台：${platforms.isEmpty ? '—' : platforms} · 白名单：${domains.isEmpty ? '未配置' : domains}',
            style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            children: <Widget>[
              FilledButton.tonal(
                onPressed: _busy
                    ? null
                    : () async {
                        try {
                          await widget.api.updateLxScript(id, enabled: !enabled);
                          await _load();
                        } on Object catch (e) {
                          if (mounted) showAdminSnack(context, '$e', isError: true);
                        }
                      },
                child: Text(enabled ? '停用' : '启用'),
              ),
              TextButton(
                onPressed: _busy
                    ? null
                    : () async {
                        await widget.api.deleteLxScript(id);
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
