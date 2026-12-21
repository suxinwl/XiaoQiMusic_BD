import 'dart:convert';

import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// Tier 2（零 JS 声明式 HTTP 模板）与 Tier 4（外部 lxserver REST / Subsonic）音源节点编辑器。
Future<bool> showSourceEditorDialog(
  BuildContext context, {
  required LocalAdminApi api,
  Map<String, dynamic>? existing,
  String initialKind = 'http_template',
}) async {
  final res = await showDialog<bool>(
    context: context,
    builder: (ctx) => _SourceEditorDialog(
      api: api,
      existing: existing,
      initialKind: initialKind,
    ),
  );
  return res == true;
}

class _SourceEditorDialog extends StatefulWidget {
  const _SourceEditorDialog({
    required this.api,
    this.existing,
    required this.initialKind,
  });

  final LocalAdminApi api;
  final Map<String, dynamic>? existing;
  final String initialKind;

  @override
  State<_SourceEditorDialog> createState() => _SourceEditorDialogState();
}

class _SourceEditorDialogState extends State<_SourceEditorDialog> {
  late String _kind;
  late String _mode;
  late String _proxyGroup;
  late bool _enabled;
  late Set<String> _platforms;

  final _nameCtrl = TextEditingController();
  final _baseUrlCtrl = TextEditingController();
  final _usernameCtrl = TextEditingController();
  final _secretCtrl = TextEditingController();
  final _domainsCtrl = TextEditingController();
  final _priorityCtrl = TextEditingController(text: '100');
  final _timeoutCtrl = TextEditingController(text: '6000');

  // HTTP template fields
  String _tplMethod = 'GET';
  final _tplUrlCtrl = TextEditingController();
  final _tplRespPathCtrl = TextEditingController(text: 'data.url');
  final _tplCodePathCtrl = TextEditingController(text: 'code');
  final _tplSuccessCodeCtrl = TextEditingController(text: '0');
  final _tplHeadersCtrl = TextEditingController();
  final _tplBodyCtrl = TextEditingController();
  final _tplQualityMapCtrl = TextEditingController(
    text: '{"128k":"128k","320k":"320k","flac":"flac","master":"flac24bit"}',
  );
  final _tplSourceMapCtrl = TextEditingController(
    text: '{"tx":"tx","wy":"wy","kg":"kg","kw":"kw","mg":"mg"}',
  );

  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    final e = widget.existing;
    _kind = e?['kind']?.toString() ?? widget.initialKind;
    _mode = e?['mode']?.toString() ??
        (_kind == 'http_template' ? 'playback_only' : 'metadata_and_playback');
    _proxyGroup = e?['proxyGroup']?.toString() ?? 'source';
    _enabled = e == null ? true : e['enabled'] == true;
    final rawPlatforms = e?['platforms'];
    if (rawPlatforms is List && rawPlatforms.isNotEmpty) {
      _platforms = rawPlatforms.map((x) => x.toString()).toSet();
    } else {
      _platforms = <String>{'tx', 'wy', 'kg', 'kw', 'mg'};
    }
    _nameCtrl.text = e?['name']?.toString() ?? '';
    _baseUrlCtrl.text = e?['baseUrl']?.toString() ?? '';
    _usernameCtrl.text = e?['username']?.toString() ?? '';
    _priorityCtrl.text = (e?['priority'] ?? 100).toString();
    _timeoutCtrl.text = (e?['timeoutMs'] ?? 6000).toString();
    final rawDomains = e?['allowedDomains'];
    if (rawDomains is List) {
      _domainsCtrl.text = rawDomains.map((x) => x.toString()).join(', ');
    }
    final tpl = e?['template'];
    if (tpl is Map) {
      _tplMethod = tpl['method']?.toString().toUpperCase() ?? 'GET';
      _tplUrlCtrl.text = tpl['urlTemplate']?.toString() ?? '';
      _tplRespPathCtrl.text = tpl['responseUrlPath']?.toString() ?? 'data.url';
      _tplCodePathCtrl.text = tpl['responseCodePath']?.toString() ?? '';
      _tplSuccessCodeCtrl.text = tpl['successCode']?.toString() ?? '';
      _tplBodyCtrl.text = tpl['bodyTemplate']?.toString() ?? '';
      if (tpl['headers'] is Map && (tpl['headers'] as Map).isNotEmpty) {
        _tplHeadersCtrl.text = jsonEncode(tpl['headers']);
      }
      if (tpl['qualityMap'] is Map && (tpl['qualityMap'] as Map).isNotEmpty) {
        _tplQualityMapCtrl.text = jsonEncode(tpl['qualityMap']);
      }
      if (tpl['sourceMap'] is Map && (tpl['sourceMap'] as Map).isNotEmpty) {
        _tplSourceMapCtrl.text = jsonEncode(tpl['sourceMap']);
      }
    }
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _baseUrlCtrl.dispose();
    _usernameCtrl.dispose();
    _secretCtrl.dispose();
    _domainsCtrl.dispose();
    _priorityCtrl.dispose();
    _timeoutCtrl.dispose();
    _tplUrlCtrl.dispose();
    _tplRespPathCtrl.dispose();
    _tplCodePathCtrl.dispose();
    _tplSuccessCodeCtrl.dispose();
    _tplHeadersCtrl.dispose();
    _tplBodyCtrl.dispose();
    _tplQualityMapCtrl.dispose();
    _tplSourceMapCtrl.dispose();
    super.dispose();
  }

  Map<String, String>? _parseStringMap(String raw, String fieldLabel) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return null;
    try {
      final decoded = jsonDecode(trimmed);
      if (decoded is! Map) {
        throw FormatException('$fieldLabel 必须为 JSON 对象');
      }
      return decoded.map((k, v) => MapEntry(k.toString(), v.toString()));
    } on Object catch (e) {
      throw FormatException('$fieldLabel JSON 无效：$e');
    }
  }

  Future<void> _save() async {
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      final domains = _domainsCtrl.text
          .split(RegExp(r'[,;\n]+'))
          .map((e) => e.trim())
          .where((e) => e.isNotEmpty)
          .toList();

      Map<String, dynamic>? template;
      if (_kind == 'http_template') {
        template = <String, dynamic>{
          'method': _tplMethod,
          'urlTemplate': _tplUrlCtrl.text.trim(),
          'responseUrlPath': _tplRespPathCtrl.text.trim(),
          'responseCodePath': _tplCodePathCtrl.text.trim(),
          'successCode': _tplSuccessCodeCtrl.text.trim(),
          'bodyTemplate': _tplBodyCtrl.text.trim(),
          'headers': ?_parseStringMap(_tplHeadersCtrl.text, 'Headers'),
          'qualityMap': ?_parseStringMap(_tplQualityMapCtrl.text, '音质映射'),
          'sourceMap': ?_parseStringMap(_tplSourceMapCtrl.text, '平台映射'),
        };
      }

      final id = int.tryParse(widget.existing?['id']?.toString() ?? '');
      await widget.api.saveSource(
        <String, dynamic>{
          'name': _nameCtrl.text.trim(),
          'kind': _kind,
          'mode': _mode,
          'baseUrl': _baseUrlCtrl.text.trim(),
          'username': _usernameCtrl.text.trim(),
          'secret': _secretCtrl.text.trim(),
          'replaceSecret': _secretCtrl.text.trim().isNotEmpty,
          'platforms': _platforms.toList(),
          'allowedDomains': domains,
          'priority': int.tryParse(_priorityCtrl.text.trim()) ?? 100,
          'timeoutMs': int.tryParse(_timeoutCtrl.text.trim()) ?? 6000,
          'proxyGroup': _proxyGroup,
          'enabled': _enabled,
          'template': ?template,
        },
        id: id,
      );
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final isHttp = _kind == 'http_template';
    return AlertDialog(
      backgroundColor: AppColors.surface,
      title: Text(widget.existing == null ? '新增音源节点' : '编辑音源节点'),
      content: SizedBox(
        width: 520,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              TextField(
                controller: _nameCtrl,
                decoration: const InputDecoration(labelText: '节点名称'),
              ),
              const SizedBox(height: 10),
              DropdownButtonFormField<String>(
                initialValue: _kind,
                decoration: const InputDecoration(labelText: '节点类型'),
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(value: 'http_template', child: Text('Tier2 · 零 JS 声明式 HTTP 模板')),
                  DropdownMenuItem(value: 'lxserver_rest', child: Text('Tier4 · 外部 lxserver (REST)')),
                  DropdownMenuItem(value: 'lxserver_subsonic', child: Text('Tier4 · 外部 lxserver (Subsonic)')),
                ],
                onChanged: (v) => setState(() => _kind = v ?? 'http_template'),
              ),
              const SizedBox(height: 10),
              Row(
                children: <Widget>[
                  Expanded(
                    child: DropdownButtonFormField<String>(
                      initialValue: _mode,
                      decoration: const InputDecoration(labelText: '使用模式'),
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem(value: 'playback_only', child: Text('仅播放解析')),
                        DropdownMenuItem(value: 'metadata_and_playback', child: Text('搜索 + 播放')),
                        DropdownMenuItem(value: 'metadata_only', child: Text('仅元数据搜索')),
                      ],
                      onChanged: (v) => setState(() => _mode = v ?? 'playback_only'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _priorityCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: '优先级(小优先)'),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              Text(
                '覆盖平台',
                style: TextStyle(color: AppColors.textSecondary, fontSize: 12),
              ),
              const SizedBox(height: 6),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: <Widget>[
                  for (final p in kMusicPlatforms)
                    FilterChip(
                      label: Text(p.label),
                      selected: _platforms.contains(p.id),
                      onSelected: (sel) {
                        setState(() {
                          if (sel) {
                            _platforms.add(p.id);
                          } else {
                            _platforms.remove(p.id);
                          }
                        });
                      },
                    ),
                ],
              ),
              const SizedBox(height: 10),
              if (!isHttp) ...<Widget>[
                TextField(
                  controller: _baseUrlCtrl,
                  decoration: const InputDecoration(
                    labelText: '外部服务 Base URL',
                    hintText: 'https://your-lxserver.example.com',
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _usernameCtrl,
                  decoration: const InputDecoration(labelText: '用户名（Subsonic 选填）'),
                ),
                const SizedBox(height: 10),
              ],
              TextField(
                controller: _secretCtrl,
                decoration: InputDecoration(
                  labelText: isHttp
                      ? 'API Key（对应模板 {apiKey}，留空不修改）'
                      : '访问密钥 / x-user-token / 密码（留空不修改）',
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _domainsCtrl,
                decoration: InputDecoration(
                  labelText: isHttp
                      ? '允许访问的域名白名单（必填，防 SSRF，逗号分隔）'
                      : '域名白名单（可选，逗号分隔）',
                  hintText: 'api.example.com, *.music.example.com',
                ),
              ),
              if (isHttp) ...<Widget>[
                const SizedBox(height: 12),
                Row(
                  children: <Widget>[
                    SizedBox(
                      width: 100,
                      child: DropdownButtonFormField<String>(
                        initialValue: _tplMethod,
                        decoration: const InputDecoration(labelText: 'HTTP 方法'),
                        items: const <DropdownMenuItem<String>>[
                          DropdownMenuItem(value: 'GET', child: Text('GET')),
                          DropdownMenuItem(value: 'POST', child: Text('POST')),
                        ],
                        onChanged: (v) => setState(() => _tplMethod = v ?? 'GET'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _tplRespPathCtrl,
                        decoration: const InputDecoration(
                          labelText: '响应音频链接 JSON 路径',
                          hintText: 'data.url',
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _tplUrlCtrl,
                  decoration: const InputDecoration(
                    labelText: '请求 URL 模板',
                    hintText: 'https://api.example.com/url?source={source}&id={id}&quality={mappedQuality}',
                  ),
                ),
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _tplCodePathCtrl,
                        decoration: const InputDecoration(labelText: '状态码路径(选填)'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _tplSuccessCodeCtrl,
                        decoration: const InputDecoration(labelText: '成功状态码(选填)'),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _tplHeadersCtrl,
                  decoration: const InputDecoration(
                    labelText: '自定义 Headers JSON（选填）',
                    hintText: '{"X-Api-Key": "{apiKey}"}',
                  ),
                ),
                if (_tplMethod == 'POST') ...<Widget>[
                  const SizedBox(height: 10),
                  TextField(
                    controller: _tplBodyCtrl,
                    maxLines: 2,
                    decoration: const InputDecoration(labelText: 'POST Body 模板（选填）'),
                  ),
                ],
                const SizedBox(height: 10),
                TextField(
                  controller: _tplQualityMapCtrl,
                  decoration: const InputDecoration(labelText: '音质映射 JSON'),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _tplSourceMapCtrl,
                  decoration: const InputDecoration(labelText: '平台映射 JSON'),
                ),
              ],
              const SizedBox(height: 10),
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      controller: _timeoutCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: '超时毫秒'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: DropdownButtonFormField<String>(
                      initialValue: _proxyGroup,
                      decoration: const InputDecoration(labelText: '代理通道'),
                      items: const <DropdownMenuItem<String>>[
                        DropdownMenuItem(value: 'source', child: Text('source (外部音源)')),
                        DropdownMenuItem(value: 'music', child: Text('music (官方协议)')),
                        DropdownMenuItem(value: 'app', child: Text('app (应用媒体)')),
                        DropdownMenuItem(value: 'direct', child: Text('direct (直连)')),
                      ],
                      onChanged: (v) => setState(() => _proxyGroup = v ?? 'source'),
                    ),
                  ),
                ],
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('启用该音源节点', style: TextStyle(fontSize: 13)),
                value: _enabled,
                onChanged: (v) => setState(() => _enabled = v),
              ),
              if (_error != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(_error!, style: TextStyle(color: AppColors.error, fontSize: 12)),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _saving ? null : _save,
          child: Text(_saving ? '保存中…' : '保存节点'),
        ),
      ],
    );
  }
}
