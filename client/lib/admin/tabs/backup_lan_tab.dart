import 'dart:convert';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../local_core/local_core_service.dart';
import '../../local_core/xiaoqi_core_ffi.dart';
import '../../platform/app_platform.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// 跨设备加密配置迁移（.xqbackup）与桌面端可选局域网共享管理页。
class AdminBackupLanTab extends StatefulWidget {
  const AdminBackupLanTab({
    super.key,
    required this.api,
    required this.coreService,
  });

  final LocalAdminApi api;
  final LocalCoreService coreService;

  @override
  State<AdminBackupLanTab> createState() => _AdminBackupLanTabState();
}

class _AdminBackupLanTabState extends State<AdminBackupLanTab> {
  final _exportPassCtrl = TextEditingController();
  final _importPassCtrl = TextEditingController();
  final _importContentCtrl = TextEditingController();
  final _lanPortCtrl = TextEditingController(text: '5321');
  String _importMode = 'merge';
  bool _busy = false;
  String? _exportedPreview;
  String? _importResultText;
  LanShareStatus _lanStatus = const LanShareStatus();

  @override
  void initState() {
    super.initState();
    _loadLanStatus();
  }

  @override
  void dispose() {
    _exportPassCtrl.dispose();
    _importPassCtrl.dispose();
    _importContentCtrl.dispose();
    _lanPortCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadLanStatus() async {
    try {
      final raw = await widget.api.getLanShareStatus();
      if (!mounted) return;
      final st = LanShareStatus.fromJson(raw);
      setState(() {
        _lanStatus = st;
        _lanPortCtrl.text = st.port.toString();
      });
    } on Object {
      // Ignore if not available.
    }
  }

  Future<void> _exportBackup({required bool saveToFile}) async {
    final pass = _exportPassCtrl.text.trim();
    if (pass.length < 6) {
      showAdminSnack(context, '请先输入至少 6 位加密口令', isError: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final res = await widget.api.exportBackup(pass);
      final content = res['content']?.toString() ?? '';
      final filename = res['filename']?.toString() ?? 'xiaoqi-local-backup.xqbackup';
      if (!mounted) return;
      setState(() => _exportedPreview = content);
      if (saveToFile) {
        if (AppPlatform.current == AppPlatformKind.macOS) {
          await FilePicker.skipEntitlementsChecks();
        }
        final savedUri = await FilePicker.saveFile(
          dialogTitle: '保存加密配置备份',
          fileName: filename,
          bytes: Uint8List.fromList(utf8.encode(content)),
        );
        if (!mounted) return;
        if (savedUri != null) {
          showAdminSnack(context, '加密备份已保存：${savedUri.toString()}');
        } else {
          showAdminSnack(context, '已生成加密备份，可点击下方按钮复制文本传输');
        }
      } else {
        await copyAdminText(
          context,
          content,
          message: '加密备份文本已复制（仅持口令可解密），可粘贴到手机/其他电脑导入',
        );
      }
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '导出失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pickBackupFile() async {
    try {
      if (AppPlatform.current == AppPlatformKind.macOS) {
        await FilePicker.skipEntitlementsChecks();
      }
      final f = await FilePicker.pickFile(type: FileType.any);
      if (f == null) return;
      final content = utf8.decode(await f.readAsBytes());
      if (!mounted) return;
      setState(() => _importContentCtrl.text = content);
      showAdminSnack(context, '已载入备份文件 ${f.name}，请输入解密口令后点击导入');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '读取文件失败：$e', isError: true);
    }
  }

  Future<void> _importBackup() async {
    final content = _importContentCtrl.text.trim();
    final pass = _importPassCtrl.text.trim();
    if (content.isEmpty || pass.isEmpty) {
      showAdminSnack(context, '请先选择/粘贴备份内容并输入解密口令', isError: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final summary = await widget.api.importBackup(
        content: content,
        passphrase: pass,
        mode: _importMode,
      );
      if (!mounted) return;
      final warnings = (summary['warnings'] is List)
          ? (summary['warnings'] as List).join('\n')
          : '';
      setState(() {
        _importResultText =
            '✅ 导入成功（模式：${summary['mode']}）：'
            '账号 ${summary['accountsImported'] ?? 0} 个、'
            '音源 ${summary['sourcesImported'] ?? 0} 个、'
            'LX 脚本 ${summary['scriptsImported'] ?? 0} 个、'
            '体验卡 ${summary['cardsImported'] ?? 0} 张'
            '${warnings.isNotEmpty ? '\n提示：$warnings' : ''}';
      });
      showAdminSnack(context, '配置已成功解密并写入本机 SQLite');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '导入失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _toggleLanShare(bool enabled) async {
    final port = int.tryParse(_lanPortCtrl.text.trim()) ?? 5321;
    setState(() => _busy = true);
    try {
      final raw = await widget.api.setLanShare(enabled: enabled, port: port);
      if (!mounted) return;
      final st = LanShareStatus.fromJson(raw);
      setState(() => _lanStatus = st);
      showAdminSnack(
        context,
        st.enabled ? '局域网共享已开启（端口 ${st.port}）' : '局域网共享已关闭，恢复纯回环模式',
      );
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '切换局域网共享失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.all(16),
      children: <Widget>[
        AdminSectionCard(
          title: '跨设备加密配置备份与导出（.xqbackup）',
          subtitle: '使用口令通过 PBKDF2-SHA256 + AES-256-GCM 打包六平台号池、音源节点、LX 脚本、体验卡与代理策略，轻松在 Windows / macOS / iOS / Android 间迁移。',
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              TextField(
                controller: _exportPassCtrl,
                obscureText: true,
                decoration: const InputDecoration(
                  labelText: '设置加密口令（至少 6 位）',
                  hintText: '导入目标设备时需输入相同口令',
                ),
              ),
              const SizedBox(height: 10),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: <Widget>[
                  FilledButton.icon(
                    onPressed: _busy ? null : () => _exportBackup(saveToFile: true),
                    icon: const Icon(Icons.save_alt_rounded, size: 16),
                    label: const Text('导出加密 .xqbackup 文件'),
                  ),
                  FilledButton.tonalIcon(
                    onPressed: _busy ? null : () => _exportBackup(saveToFile: false),
                    icon: const Icon(Icons.copy_rounded, size: 16),
                    label: const Text('生成并复制加密文本'),
                  ),
                ],
              ),
              if (_exportedPreview != null) ...<Widget>[
                const SizedBox(height: 8),
                Text(
                  '已生成 ${_exportedPreview!.length} 字节密文（绝不含明文凭据）。',
                  style: TextStyle(color: AppColors.accentStrong, fontSize: 12),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 12),

        AdminSectionCard(
          title: '导入其他设备的加密配置',
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: <Widget>[
                  FilledButton.tonalIcon(
                    onPressed: _busy ? null : _pickBackupFile,
                    icon: const Icon(Icons.file_open_rounded, size: 16),
                    label: const Text('选择 .xqbackup 文件'),
                  ),
                  SegmentedButton<String>(
                    segments: const <ButtonSegment<String>>[
                      ButtonSegment<String>(value: 'merge', label: Text('合并导入')),
                      ButtonSegment<String>(value: 'overwrite', label: Text('覆盖导入')),
                    ],
                    selected: <String>{_importMode},
                    onSelectionChanged: (set) => setState(() => _importMode = set.first),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _importContentCtrl,
                maxLines: 4,
                decoration: const InputDecoration(
                  labelText: '加密备份内容（选择文件自动填充，或直接粘贴密文）',
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _importPassCtrl,
                obscureText: true,
                decoration: const InputDecoration(labelText: '备份解密口令'),
              ),
              const SizedBox(height: 10),
              Align(
                alignment: Alignment.centerLeft,
                child: FilledButton.icon(
                  onPressed: _busy ? null : _importBackup,
                  icon: const Icon(Icons.restore_rounded, size: 16),
                  label: Text(_busy ? '解密导入中…' : '解密并导入本机'),
                ),
              ),
              if (_importResultText != null) ...<Widget>[
                const SizedBox(height: 10),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: AppColors.accentSoft,
                    borderRadius: BorderRadius.circular(10),
                  ),
                  child: Text(
                    _importResultText!,
                    style: TextStyle(color: AppColors.textPrimary, fontSize: 12),
                  ),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 12),

        AdminSectionCard(
          title: '局域网共享（Web 播放器 & OpenSubsonic）',
          subtitle: AppPlatform.isDesktop
              ? '默认关闭（纯 127.0.0.1 回环）。开启后局域网内其他设备可通过 Subsonic（音流 / Feishin）接入本机听歌，且本地管理后台接口永不对局域网暴露。'
              : '移动端建议保持关闭以节省电量；如需局域网共享建议在 Windows / macOS 桌面端开启。',
          trailing: Switch.adaptive(
            value: _lanStatus.enabled,
            onChanged: _busy ? null : _toggleLanShare,
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  SizedBox(
                    width: 140,
                    child: TextField(
                      controller: _lanPortCtrl,
                      keyboardType: TextInputType.number,
                      enabled: !_lanStatus.enabled,
                      decoration: const InputDecoration(labelText: '局域网端口'),
                    ),
                  ),
                  const SizedBox(width: 12),
                  AdminBadge(
                    label: _lanStatus.enabled
                        ? '已开启 · 0.0.0.0:${_lanStatus.port}'
                        : '已关闭（仅 127.0.0.1）',
                    color: _lanStatus.enabled
                        ? AppColors.accentStrong
                        : AppColors.textMuted,
                  ),
                ],
              ),
              if (_lanStatus.enabled && _lanStatus.subsonicUrls.isNotEmpty) ...<Widget>[
                const SizedBox(height: 12),
                for (var i = 0; i < _lanStatus.subsonicUrls.length; i++)
                  ListTile(
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    title: Text(
                      'Subsonic：${_lanStatus.subsonicUrls[i]}',
                      style: TextStyle(color: AppColors.textPrimary, fontSize: 12),
                    ),
                    subtitle: Text(
                      'API / Web：${_lanStatus.addresses[i]}',
                      style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                    ),
                    trailing: IconButton(
                      icon: const Icon(Icons.copy_rounded, size: 16),
                      onPressed: () => copyAdminText(
                        context,
                        _lanStatus.subsonicUrls[i],
                        message: '局域网 Subsonic 地址已复制',
                      ),
                    ),
                  ),
              ],
            ],
          ),
        ),
      ],
    );
  }
}
