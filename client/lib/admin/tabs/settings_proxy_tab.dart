import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// 播放解析策略、本地缓存管理、汽水可选签名头与三分类独立出站代理配置页。
class AdminSettingsProxyTab extends StatefulWidget {
  const AdminSettingsProxyTab({super.key, required this.api});

  final LocalAdminApi api;

  @override
  State<AdminSettingsProxyTab> createState() => _AdminSettingsProxyTabState();
}

class _AdminSettingsProxyTabState extends State<AdminSettingsProxyTab> {
  bool _loading = true;
  bool _saving = false;
  Map<String, dynamic>? _settings;
  Map<String, dynamic>? _cacheStats;

  final _resolveBudgetCtrl = TextEditingController();
  final _probeTimeoutCtrl = TextEditingController();
  final _cacheMaxCtrl = TextEditingController();
  final _heliosCtrl = TextEditingController();
  final _medusaCtrl = TextEditingController();
  final _proxyMusicCtrl = TextEditingController();
  final _proxySourceCtrl = TextEditingController();
  final _proxyAppCtrl = TextEditingController();
  final _proxyFallbackCtrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _resolveBudgetCtrl.dispose();
    _probeTimeoutCtrl.dispose();
    _cacheMaxCtrl.dispose();
    _heliosCtrl.dispose();
    _medusaCtrl.dispose();
    _proxyMusicCtrl.dispose();
    _proxySourceCtrl.dispose();
    _proxyAppCtrl.dispose();
    _proxyFallbackCtrl.dispose();
    super.dispose();
  }

  Map<String, dynamic> _proxyProfile(String key) {
    final s = _settings!;
    final proxies = s['proxies'] is Map
        ? Map<String, dynamic>.from(s['proxies'] as Map)
        : <String, dynamic>{};
    s['proxies'] = proxies;
    final prof = proxies[key] is Map
        ? Map<String, dynamic>.from(proxies[key] as Map)
        : <String, dynamic>{'enabled': false, 'direct': false, 'url': ''};
    proxies[key] = prof;
    return prof;
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final results = await Future.wait<Map<String, dynamic>>(<Future<Map<String, dynamic>>>[
        widget.api.getSettings(),
        widget.api.getCacheStats(),
      ]);
      if (!mounted) return;
      final s = results[0]['settings'] is Map
          ? Map<String, dynamic>.from(results[0]['settings'] as Map)
          : <String, dynamic>{};
      setState(() {
        _settings = s;
        _cacheStats = results[1];
        _resolveBudgetCtrl.text = (s['resolveBudgetMs'] ?? 8000).toString();
        _probeTimeoutCtrl.text = (s['probeTimeoutMs'] ?? 2500).toString();
        _cacheMaxCtrl.text = (s['cacheMaxSizeMb'] ?? 2048).toString();
        _heliosCtrl.text = s['qishuiXHelios']?.toString() ?? '';
        _medusaCtrl.text = s['qishuiXMedusa']?.toString() ?? '';
        _proxyMusicCtrl.text = _proxyProfile('music')['url']?.toString() ?? '';
        _proxySourceCtrl.text = _proxyProfile('source')['url']?.toString() ?? '';
        _proxyAppCtrl.text = _proxyProfile('app')['url']?.toString() ?? '';
        _proxyFallbackCtrl.text = _proxyProfile('fallback')['url']?.toString() ?? '';
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _loading = false);
      showAdminSnack(context, '加载设置失败：$e', isError: true);
    }
  }

  Future<void> _save() async {
    final s = _settings;
    if (s == null) return;
    setState(() => _saving = true);
    try {
      s['resolveBudgetMs'] = int.tryParse(_resolveBudgetCtrl.text.trim()) ?? 8000;
      s['probeTimeoutMs'] = int.tryParse(_probeTimeoutCtrl.text.trim()) ?? 2500;
      s['cacheMaxSizeMb'] = int.tryParse(_cacheMaxCtrl.text.trim()) ?? 2048;
      s['qishuiXHelios'] = _heliosCtrl.text.trim();
      s['qishuiXMedusa'] = _medusaCtrl.text.trim();
      _proxyProfile('music')['url'] = _proxyMusicCtrl.text.trim();
      _proxyProfile('source')['url'] = _proxySourceCtrl.text.trim();
      _proxyProfile('app')['url'] = _proxyAppCtrl.text.trim();
      _proxyProfile('fallback')['url'] = _proxyFallbackCtrl.text.trim();

      await widget.api.saveSettings(s);
      if (mounted) showAdminSnack(context, '全局策略与代理设置已保存并热生效');
      await _load();
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '保存失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _clearCache(String target) async {
    try {
      final res = await widget.api.clearCache(target);
      if (!mounted) return;
      setState(() {
        if (res['stats'] is Map) {
          _cacheStats = Map<String, dynamic>.from(res['stats'] as Map);
        }
      });
      showAdminSnack(context, '已清理 ${res['removed'] ?? 0} 个缓存文件');
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '清理缓存失败：$e', isError: true);
    }
  }

  Future<void> _testProxy(String category) async {
    try {
      final res = await widget.api.testProxy(category);
      if (!mounted) return;
      showAdminSnack(
        context,
        '$category 通道连通正常：HTTP ${res['statusCode']} (${res['latencyMs']}ms)',
      );
    } on Object catch (e) {
      if (mounted) showAdminSnack(context, '$category 通道测速失败：$e', isError: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading || _settings == null) {
      return const Center(child: CircularProgressIndicator());
    }
    final s = _settings!;
    final policy = s['playbackPriorityPolicy']?.toString() ?? 'zero_js_first';
    final quality = s['defaultQuality']?.toString() ?? 'flac';

    return ListView(
      padding: const EdgeInsets.all(16),
      children: <Widget>[
        AdminSectionCard(
          title: '播放解析优先级与容错策略',
          subtitle: '统一控制 QQ / 网易云 / 酷狗 / 酷我 / 咪咕 / 汽水 六平台调度顺序。',
          trailing: FilledButton.icon(
            onPressed: _saving ? null : _save,
            icon: const Icon(Icons.save_rounded, size: 16),
            label: Text(_saving ? '保存中…' : '保存设置'),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              DropdownButtonFormField<String>(
                initialValue: const <String>{
                  'zero_js_first',
                  'http_first',
                  'pool_first',
                }.contains(policy)
                    ? policy
                    : 'zero_js_first',
                decoration: const InputDecoration(labelText: '六平台播放源优先级策略'),
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(
                    value: 'zero_js_first',
                    child: Text('lxserver 优先 → HTTP 模板 → 六平台号池 → LX沙箱'),
                  ),
                  DropdownMenuItem(
                    value: 'http_first',
                    child: Text('HTTP 模板优先 → lxserver → 六平台号池 → LX沙箱'),
                  ),
                  DropdownMenuItem(
                    value: 'pool_first',
                    child: Text('六平台号池优先 → lxserver → HTTP 模板 → LX沙箱'),
                  ),
                ],
                onChanged: (v) =>
                    setState(() => s['playbackPriorityPolicy'] = v ?? 'zero_js_first'),
              ),
              const SizedBox(height: 10),
              DropdownButtonFormField<String>(
                initialValue: const <String>{
                  'master',
                  'flac',
                  '320k',
                  '128k',
                }.contains(quality)
                    ? quality
                    : 'flac',
                decoration: const InputDecoration(labelText: '引擎默认播放音质'),
                items: const <DropdownMenuItem<String>>[
                  DropdownMenuItem(value: 'master', child: Text('master（臻品母带）')),
                  DropdownMenuItem(value: 'flac', child: Text('flac（无损）')),
                  DropdownMenuItem(value: '320k', child: Text('320k（高品）')),
                  DropdownMenuItem(value: '128k', child: Text('128k（标准）')),
                ],
                onChanged: (v) => setState(() => s['defaultQuality'] = v ?? 'flac'),
              ),
              const SizedBox(height: 10),
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      controller: _resolveBudgetCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: '解析总预算(ms)'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _probeTimeoutCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: 'CDN 探活超时(ms)'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _cacheMaxCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: '缓存上限(MB)'),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('跨平台智能打分换源', style: TextStyle(fontSize: 13.5)),
                subtitle: const Text('主源无版权或解析失败时自动在其他平台匹配同曲', style: TextStyle(fontSize: 11.5)),
                value: s['allowCrossSourceMatch'] == true,
                onChanged: (v) => setState(() => s['allowCrossSourceMatch'] = v),
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('启用音质自动降级', style: TextStyle(fontSize: 13.5)),
                value: s['allowQualityFallback'] == true,
                onChanged: (v) => setState(() => s['allowQualityFallback'] = v),
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('启用本地流媒体代理（支持 FLAC-in-MP4 / Spade 解密）', style: TextStyle(fontSize: 13.5)),
                value: s['enableStreamProxy'] == true,
                onChanged: (v) => setState(() => s['enableStreamProxy'] = v),
              ),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('边播边缓存（Cache-on-Play）', style: TextStyle(fontSize: 13.5)),
                value: s['enableCacheOnPlay'] == true,
                onChanged: (v) => setState(() => s['enableCacheOnPlay'] = v),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: <Widget>[
                  OutlinedButton(
                    onPressed: () => _clearCache('all'),
                    child: const Text('清空全部缓存'),
                  ),
                  OutlinedButton(
                    onPressed: () => _clearCache('audio'),
                    child: const Text('仅清音频'),
                  ),
                  OutlinedButton(
                    onPressed: () => _clearCache('cover'),
                    child: const Text('仅清封面'),
                  ),
                  Text(
                    '当前缓存：${formatBytesCompact(_cacheStats?['totalBytes'])}',
                    style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),

        AdminSectionCard(
          title: '汽水音乐可选搜索签名头（风控时选填）',
          child: Column(
            children: <Widget>[
              TextField(
                controller: _heliosCtrl,
                decoration: const InputDecoration(labelText: 'X-Helios（留空默认）'),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _medusaCtrl,
                decoration: const InputDecoration(labelText: 'X-Medusa（留空默认）'),
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),

        AdminSectionCard(
          title: '三分类独立出站代理',
          subtitle: '支持 http:// / https:// / socks5://，修改后点击右上角「保存设置」热生效。',
          child: Column(
            children: <Widget>[
              _buildProxyRow('music', '官方协议通道 (QQ/网易云/六平台)', _proxyMusicCtrl),
              _buildProxyRow('source', '外部音源通道 (HTTP模板/lxserver/LX沙箱)', _proxySourceCtrl),
              _buildProxyRow('app', '应用媒体通道 (封面/流代理/下载)', _proxyAppCtrl),
              _buildProxyRow('fallback', '全局兜底代理', _proxyFallbackCtrl),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildProxyRow(
    String key,
    String label,
    TextEditingController ctrl,
  ) {
    final prof = _proxyProfile(key);
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: Text(
                  label,
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 12.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              TextButton(
                onPressed: () => _testProxy(key),
                child: const Text('测速连通'),
              ),
              Switch.adaptive(
                value: prof['enabled'] == true,
                onChanged: (v) => setState(() => prof['enabled'] = v),
              ),
            ],
          ),
          TextField(
            controller: ctrl,
            decoration: const InputDecoration(
              isDense: true,
              hintText: 'http://127.0.0.1:7890 或 socks5://127.0.0.1:7891',
            ),
          ),
        ],
      ),
    );
  }
}
