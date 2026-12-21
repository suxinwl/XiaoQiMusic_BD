import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../models/music_source.dart';
import '../../platform/app_platform.dart';
import '../../services/mobile_qr_helper.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

Uint8List? _decodeDataUriImage(String raw) {
  final trimmed = raw.trim();
  if (!trimmed.startsWith('data:')) return null;
  final comma = trimmed.indexOf(',');
  if (comma < 0) return null;
  try {
    return base64Decode(trimmed.substring(comma + 1).trim());
  } on Object {
    return null;
  }
}

MusicSource _musicSourceFromCode(String code) {
  return switch (code.toLowerCase()) {
    'tx' => MusicSource.qq,
    'wy' => MusicSource.netease,
    'kg' => MusicSource.kugou,
    'kw' => MusicSource.kuwo,
    'mg' => MusicSource.migu,
    'qs' => MusicSource.soda,
    _ => MusicSource.qq,
  };
}

/// 六平台扫码登录弹窗（支持 QQ / 网易云 / 酷狗概念版与标准版 / 汽水）。
Future<bool> showAdminQrLoginDialog(
  BuildContext context, {
  required LocalAdminApi api,
  required String source,
}) async {
  final result = await showDialog<bool>(
    context: context,
    barrierDismissible: false,
    builder: (ctx) => _AdminQrLoginDialog(api: api, source: source),
  );
  return result == true;
}

class _AdminQrLoginDialog extends StatefulWidget {
  const _AdminQrLoginDialog({required this.api, required this.source});

  final LocalAdminApi api;
  final String source;

  @override
  State<_AdminQrLoginDialog> createState() => _AdminQrLoginDialogState();
}

class _AdminQrLoginDialogState extends State<_AdminQrLoginDialog> {
  String _kgMode = 'lite';
  bool _poolEnabled = true;
  bool _loading = true;
  String? _error;
  String _sessionId = '';
  String _status = 'pending';
  String _message = '';
  String _verifyUrl = '';
  Uint8List? _qrBytes;
  Timer? _pollTimer;

  @override
  void initState() {
    super.initState();
    unawaited(_startSession());
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    if (_sessionId.isNotEmpty) {
      unawaited(widget.api.cancelQrSession(widget.source, _sessionId));
    }
    super.dispose();
  }

  Future<void> _startSession() async {
    _pollTimer?.cancel();
    if (_sessionId.isNotEmpty) {
      unawaited(widget.api.cancelQrSession(widget.source, _sessionId));
      _sessionId = '';
    }
    setState(() {
      _loading = true;
      _error = null;
      _status = 'pending';
      _message = '';
      _verifyUrl = '';
      _qrBytes = null;
    });
    try {
      final res = await widget.api.startQrSession(
        widget.source,
        mode: widget.source == 'kg' ? _kgMode : null,
      );
      if (!mounted) return;
      final sid = res['sessionId']?.toString() ?? '';
      final imageUrl = res['imageUrl']?.toString() ?? '';
      setState(() {
        _sessionId = sid;
        _status = res['status']?.toString() ?? 'pending';
        _message = res['message']?.toString() ?? '';
        _qrBytes = _decodeDataUriImage(imageUrl);
        _loading = false;
      });
      _pollTimer = Timer.periodic(
        const Duration(seconds: 2),
        (_) => unawaited(_pollOnce()),
      );
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e.toString();
      });
    }
  }

  Future<void> _pollOnce() async {
    if (_sessionId.isEmpty || !mounted) return;
    try {
      final res = await widget.api.pollQrSession(
        widget.source,
        _sessionId,
        poolEnabled: _poolEnabled,
      );
      if (!mounted) return;
      final nextStatus = res['status']?.toString() ?? _status;
      final nextMessage = res['message']?.toString() ?? _message;
      final nextVerify = res['verifyUrl']?.toString() ?? '';
      setState(() {
        _status = nextStatus;
        _message = nextMessage;
        _verifyUrl = nextVerify.isNotEmpty
            ? widget.api.resolvePublicUrl(nextVerify)
            : '';
      });
      if (nextStatus == 'completed' || nextStatus == 'authorized') {
        _pollTimer?.cancel();
        _sessionId = '';
        Navigator.of(context).pop(true);
      } else if (const <String>{
        'expired',
        'failed',
        'error',
        'rejected',
        'canceled',
      }.contains(nextStatus)) {
        _pollTimer?.cancel();
      }
    } on Object {
      // Transient poll failure; keep polling.
    }
  }

  Future<void> _saveAndLaunchApp() async {
    final bytes = _qrBytes;
    if (bytes == null) return;
    final src = _musicSourceFromCode(widget.source);
    final saved = await MobileQrHelper.saveQrImageToGallery(bytes);
    if (!mounted) return;
    showAdminSnack(
      context,
      saved ? '二维码已保存到系统相册，正在尝试跳转对应 App…' : '未能写入相册，请手动截图扫码',
    );
    await MobileQrHelper.launchExternalApp(
      uris: src.appLaunchSchemes,
      androidPackages: src.androidLaunchPackages,
    );
  }

  @override
  Widget build(BuildContext context) {
    final label = adminSourceLabel(widget.source);
    return AlertDialog(
      backgroundColor: AppColors.surface,
      title: Text('$label 扫码授权'),
      content: SizedBox(
        width: 360,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              if (widget.source == 'kg') ...<Widget>[
                SegmentedButton<String>(
                  segments: const <ButtonSegment<String>>[
                    ButtonSegment<String>(value: 'lite', label: Text('概念版(每日VIP)')),
                    ButtonSegment<String>(value: 'standard', label: Text('标准版')),
                  ],
                  selected: <String>{_kgMode},
                  onSelectionChanged: (set) {
                    setState(() => _kgMode = set.first);
                    unawaited(_startSession());
                  },
                ),
                const SizedBox(height: 12),
              ],
              if (_loading)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 40),
                  child: CircularProgressIndicator(),
                )
              else if (_error != null)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 16),
                  child: Text(
                    _error!,
                    style: TextStyle(color: AppColors.error, fontSize: 12.5),
                    textAlign: TextAlign.center,
                  ),
                )
              else if (_qrBytes != null) ...<Widget>[
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: Colors.white,
                    borderRadius: BorderRadius.circular(14),
                  ),
                  child: Image.memory(_qrBytes!, width: 210, height: 210),
                ),
                const SizedBox(height: 10),
                AdminBadge(label: '状态：$_status', color: AppColors.accentStrong),
                if (_message.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 6),
                  Text(
                    _message,
                    textAlign: TextAlign.center,
                    style: TextStyle(color: AppColors.textSecondary, fontSize: 12),
                  ),
                ],
                if (_status == 'second_verify' && _verifyUrl.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 8),
                  SelectableText(
                    _verifyUrl,
                    style: TextStyle(color: AppColors.info, fontSize: 11),
                  ),
                  TextButton.icon(
                    onPressed: () => copyAdminText(
                      context,
                      _verifyUrl,
                      message: '二次验证链接已复制，请在浏览器打开完成验证',
                    ),
                    icon: const Icon(Icons.copy_rounded, size: 15),
                    label: const Text('复制安全验证链接'),
                  ),
                ],
                if (AppPlatform.isMobile) ...<Widget>[
                  const SizedBox(height: 10),
                  FilledButton.tonalIcon(
                    onPressed: _saveAndLaunchApp,
                    icon: const Icon(Icons.save_alt_rounded, size: 16),
                    label: const Text('保存二维码并打开对应 App'),
                  ),
                ],
              ],
              const SizedBox(height: 8),
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                dense: true,
                title: const Text('扫码成功后立即加入本地号池', style: TextStyle(fontSize: 12.5)),
                value: _poolEnabled,
                onChanged: (v) => setState(() => _poolEnabled = v ?? true),
              ),
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton.icon(
          onPressed: _startSession,
          icon: const Icon(Icons.refresh_rounded, size: 16),
          label: const Text('刷新二维码'),
        ),
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('关闭'),
        ),
      ],
    );
  }
}

/// 网易云 / 酷狗短信验证码登录弹窗。
Future<bool> showAdminSmsLoginDialog(
  BuildContext context, {
  required LocalAdminApi api,
  required String source,
}) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (ctx) => _AdminSmsLoginDialog(api: api, source: source),
  );
  return result == true;
}

class _AdminSmsLoginDialog extends StatefulWidget {
  const _AdminSmsLoginDialog({required this.api, required this.source});

  final LocalAdminApi api;
  final String source;

  @override
  State<_AdminSmsLoginDialog> createState() => _AdminSmsLoginDialogState();
}

class _AdminSmsLoginDialogState extends State<_AdminSmsLoginDialog> {
  final _mobileCtrl = TextEditingController();
  final _codeCtrl = TextEditingController();
  bool _kgLite = true;
  bool _poolEnabled = true;
  bool _sending = false;
  bool _submitting = false;
  String? _statusMsg;

  @override
  void dispose() {
    _mobileCtrl.dispose();
    _codeCtrl.dispose();
    super.dispose();
  }

  Future<void> _sendSms() async {
    final mobile = _mobileCtrl.text.trim();
    if (mobile.isEmpty) {
      setState(() => _statusMsg = '请先输入手机号');
      return;
    }
    setState(() {
      _sending = true;
      _statusMsg = null;
    });
    try {
      if (widget.source == 'kg') {
        await widget.api.sendKugouSms(mobile: mobile, lite: _kgLite);
      } else {
        await widget.api.sendNetEaseSms(mobile: mobile);
      }
      if (!mounted) return;
      setState(() => _statusMsg = '短信验证码已发送，请注意查收');
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _statusMsg = '发送失败：$e');
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _submit() async {
    final mobile = _mobileCtrl.text.trim();
    final code = _codeCtrl.text.trim();
    if (mobile.isEmpty || code.isEmpty) {
      setState(() => _statusMsg = '请输入手机号和验证码');
      return;
    }
    setState(() {
      _submitting = true;
      _statusMsg = null;
    });
    try {
      if (widget.source == 'kg') {
        await widget.api.submitKugouLogin(
          mobile: mobile,
          smsCode: code,
          lite: _kgLite,
          poolEnabled: _poolEnabled,
        );
      } else {
        await widget.api.submitNetEaseLogin(
          mobile: mobile,
          smsCode: code,
          poolEnabled: _poolEnabled,
        );
      }
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _statusMsg = '登录失败：$e');
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final label = adminSourceLabel(widget.source);
    return AlertDialog(
      backgroundColor: AppColors.surface,
      title: Text('$label 短信验证码登录'),
      content: SizedBox(
        width: 380,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            TextField(
              controller: _mobileCtrl,
              keyboardType: TextInputType.phone,
              decoration: const InputDecoration(labelText: '11 位手机号'),
            ),
            const SizedBox(height: 10),
            Row(
              children: <Widget>[
                Expanded(
                  child: TextField(
                    controller: _codeCtrl,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(labelText: '短信验证码'),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton.tonal(
                  onPressed: _sending ? null : _sendSms,
                  child: Text(_sending ? '发送中…' : '发送验证码'),
                ),
              ],
            ),
            if (widget.source == 'kg') ...<Widget>[
              const SizedBox(height: 8),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                dense: true,
                title: const Text('登录酷狗概念版 (appid=3116)', style: TextStyle(fontSize: 12.5)),
                subtitle: const Text('推荐开启，支持每日领 1 天畅听 VIP', style: TextStyle(fontSize: 11)),
                value: _kgLite,
                onChanged: (v) => setState(() => _kgLite = v),
              ),
            ],
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              dense: true,
              title: const Text('绑定后立即加入本地号池', style: TextStyle(fontSize: 12.5)),
              value: _poolEnabled,
              onChanged: (v) => setState(() => _poolEnabled = v ?? true),
            ),
            if (_statusMsg != null) ...<Widget>[
              const SizedBox(height: 6),
              Text(_statusMsg!, style: TextStyle(color: AppColors.warning, fontSize: 12)),
            ],
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _submitting ? null : _submit,
          child: Text(_submitting ? '登录中…' : '确认绑定'),
        ),
      ],
    );
  }
}

/// 酷我 / 咪咕官方多模式登录弹窗（短信+图形验证码 / 账号密码 / Cookie）。
Future<bool> showAdminKuwoMiguLoginDialog(
  BuildContext context, {
  required LocalAdminApi api,
  required String source, // kw | mg
}) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (ctx) => _AdminKuwoMiguDialog(api: api, source: source),
  );
  return result == true;
}

class _AdminKuwoMiguDialog extends StatefulWidget {
  const _AdminKuwoMiguDialog({required this.api, required this.source});

  final LocalAdminApi api;
  final String source;

  @override
  State<_AdminKuwoMiguDialog> createState() => _AdminKuwoMiguDialogState();
}

class _AdminKuwoMiguDialogState extends State<_AdminKuwoMiguDialog> {
  String _mode = 'sms';
  final _mobileCtrl = TextEditingController();
  final _passwordCtrl = TextEditingController();
  final _captchaCtrl = TextEditingController();
  final _smsCtrl = TextEditingController();
  final _cookieCtrl = TextEditingController();
  bool _poolEnabled = true;
  bool _busy = false;
  String _captchaToken = '';
  String _tm = '';
  Uint8List? _captchaBytes;
  String? _statusMsg;

  @override
  void initState() {
    super.initState();
    unawaited(_loadCaptcha());
  }

  @override
  void dispose() {
    _mobileCtrl.dispose();
    _passwordCtrl.dispose();
    _captchaCtrl.dispose();
    _smsCtrl.dispose();
    _cookieCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadCaptcha() async {
    if (_mode == 'cookie') return;
    try {
      if (widget.source == 'kw') {
        final info = await widget.api.getKuwoCaptcha();
        if (!mounted) return;
        setState(() {
          _captchaToken = info['token']?.toString() ?? '';
          _captchaBytes = _decodeDataUriImage(info['imageUrl']?.toString() ?? '');
        });
      } else {
        final info = await widget.api.getMiguCaptcha(
          sessionId: _captchaToken,
          mode: _mode,
        );
        if (!mounted) return;
        setState(() {
          _captchaToken = info['sessionId']?.toString() ?? _captchaToken;
          _captchaBytes = _decodeDataUriImage(info['imageUrl']?.toString() ?? '');
        });
      }
    } on Object {
      // Optional on migu until required.
    }
  }

  Future<void> _sendSms() async {
    setState(() {
      _busy = true;
      _statusMsg = null;
    });
    try {
      if (widget.source == 'kw') {
        final res = await widget.api.sendKuwoSms(
          mobile: _mobileCtrl.text.trim(),
          verifyCodeToken: _captchaToken,
          verifyCode: _captchaCtrl.text.trim(),
        );
        _tm = res['tm']?.toString() ?? '';
      } else {
        final res = await widget.api.sendMiguSms(
          mobile: _mobileCtrl.text.trim(),
          sessionId: _captchaToken,
          captcha: _captchaCtrl.text.trim(),
        );
        _captchaToken = res['sessionId']?.toString() ?? _captchaToken;
      }
      if (!mounted) return;
      setState(() => _statusMsg = '短信验证码已发送');
    } on LocalAdminApiException catch (e) {
      if (!mounted) return;
      final data = e.data;
      if (data is Map && data['needCaptcha'] == true) {
        _captchaToken = data['sessionId']?.toString() ?? _captchaToken;
        _captchaBytes = _decodeDataUriImage(
          data['captchaImageUrl']?.toString() ?? '',
        );
      }
      setState(() => _statusMsg = e.message);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _statusMsg = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _submit() async {
    setState(() {
      _busy = true;
      _statusMsg = null;
    });
    try {
      if (widget.source == 'kw') {
        await widget.api.submitKuwoLogin(<String, dynamic>{
          'mode': _mode,
          'mobile': _mobileCtrl.text.trim(),
          'account': _mobileCtrl.text.trim(),
          'password': _passwordCtrl.text,
          'verifyCodeToken': _captchaToken,
          'verifyCode': _captchaCtrl.text.trim(),
          'smsCode': _smsCtrl.text.trim(),
          'tm': _tm,
          'cookie': _cookieCtrl.text.trim(),
          'poolEnabled': _poolEnabled,
        });
      } else {
        await widget.api.submitMiguLogin(<String, dynamic>{
          'mode': _mode,
          'sessionId': _captchaToken,
          'mobile': _mobileCtrl.text.trim(),
          'account': _mobileCtrl.text.trim(),
          'password': _passwordCtrl.text,
          'captcha': _captchaCtrl.text.trim(),
          'smsCode': _smsCtrl.text.trim(),
          'cookie': _cookieCtrl.text.trim(),
          'poolEnabled': _poolEnabled,
        });
      }
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } on LocalAdminApiException catch (e) {
      if (!mounted) return;
      final data = e.data;
      if (data is Map && data['needCaptcha'] == true) {
        _captchaToken = data['sessionId']?.toString() ?? _captchaToken;
        _captchaBytes = _decodeDataUriImage(
          data['captchaImageUrl']?.toString() ?? '',
        );
      }
      setState(() => _statusMsg = e.message);
    } on Object catch (e) {
      if (!mounted) return;
      setState(() => _statusMsg = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final label = adminSourceLabel(widget.source);
    return AlertDialog(
      backgroundColor: AppColors.surface,
      title: Text('$label 登录授权'),
      content: SizedBox(
        width: 400,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              SegmentedButton<String>(
                segments: const <ButtonSegment<String>>[
                  ButtonSegment<String>(value: 'sms', label: Text('短信')),
                  ButtonSegment<String>(value: 'password', label: Text('账密')),
                  ButtonSegment<String>(value: 'cookie', label: Text('Cookie')),
                ],
                selected: <String>{_mode},
                onSelectionChanged: (set) {
                  setState(() {
                    _mode = set.first;
                    _statusMsg = null;
                  });
                  unawaited(_loadCaptcha());
                },
              ),
              const SizedBox(height: 12),
              if (_mode == 'cookie')
                TextField(
                  controller: _cookieCtrl,
                  maxLines: 4,
                  decoration: const InputDecoration(
                    labelText: '粘贴完整 Cookie 字符串',
                    hintText: '从浏览器或官方客户端复制 Cookie',
                  ),
                )
              else ...<Widget>[
                TextField(
                  controller: _mobileCtrl,
                  decoration: InputDecoration(
                    labelText: _mode == 'sms' ? '手机号' : '手机号 / 账号',
                  ),
                ),
                if (_mode == 'password') ...<Widget>[
                  const SizedBox(height: 10),
                  TextField(
                    controller: _passwordCtrl,
                    obscureText: true,
                    decoration: const InputDecoration(labelText: '密码'),
                  ),
                ],
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        controller: _captchaCtrl,
                        decoration: const InputDecoration(labelText: '图形验证码(如需)'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    InkWell(
                      onTap: _loadCaptcha,
                      child: _captchaBytes != null
                          ? ClipRRect(
                              borderRadius: BorderRadius.circular(6),
                              child: Image.memory(
                                _captchaBytes!,
                                height: 38,
                                fit: BoxFit.contain,
                              ),
                            )
                          : const Padding(
                              padding: EdgeInsets.all(8),
                              child: Text('刷新图形码', style: TextStyle(fontSize: 12)),
                            ),
                    ),
                  ],
                ),
                if (_mode == 'sms') ...<Widget>[
                  const SizedBox(height: 10),
                  Row(
                    children: <Widget>[
                      Expanded(
                        child: TextField(
                          controller: _smsCtrl,
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(labelText: '短信验证码'),
                        ),
                      ),
                      const SizedBox(width: 8),
                      FilledButton.tonal(
                        onPressed: _busy ? null : _sendSms,
                        child: const Text('发送短信'),
                      ),
                    ],
                  ),
                ],
              ],
              const SizedBox(height: 8),
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                dense: true,
                title: const Text('绑定后立即加入本地号池', style: TextStyle(fontSize: 12.5)),
                value: _poolEnabled,
                onChanged: (v) => setState(() => _poolEnabled = v ?? true),
              ),
              if (_statusMsg != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(_statusMsg!, style: TextStyle(color: AppColors.warning, fontSize: 12)),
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
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '提交中…' : '确认绑定'),
        ),
      ],
    );
  }
}

/// 全平台手动凭据 / Cookie / SessionID 绑定弹窗。
Future<bool> showAdminManualAccountDialog(
  BuildContext context, {
  required LocalAdminApi api,
  String initialSource = 'tx',
}) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (ctx) =>
        _AdminManualAccountDialog(api: api, initialSource: initialSource),
  );
  return result == true;
}

class _AdminManualAccountDialog extends StatefulWidget {
  const _AdminManualAccountDialog({
    required this.api,
    required this.initialSource,
  });

  final LocalAdminApi api;
  final String initialSource;

  @override
  State<_AdminManualAccountDialog> createState() =>
      _AdminManualAccountDialogState();
}

class _AdminManualAccountDialogState extends State<_AdminManualAccountDialog> {
  late String _source = widget.initialSource;
  final _accountIdCtrl = TextEditingController();
  final _nicknameCtrl = TextEditingController();
  final _qmKeystCtrl = TextEditingController();
  final _refreshTokenCtrl = TextEditingController();
  final _cookieCtrl = TextEditingController();
  final _tokenCtrl = TextEditingController();
  bool _poolEnabled = true;
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _accountIdCtrl.dispose();
    _nicknameCtrl.dispose();
    _qmKeystCtrl.dispose();
    _refreshTokenCtrl.dispose();
    _cookieCtrl.dispose();
    _tokenCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await widget.api.upsertAccount(<String, dynamic>{
        'source': _source,
        'accountId': _accountIdCtrl.text.trim(),
        'nickname': _nicknameCtrl.text.trim(),
        'qmKeyst': _qmKeystCtrl.text.trim(),
        'refreshToken': _refreshTokenCtrl.text.trim(),
        'cookie': _cookieCtrl.text.trim(),
        'token': _tokenCtrl.text.trim(),
        'poolEnabled': _poolEnabled,
      });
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
    return AlertDialog(
      backgroundColor: AppColors.surface,
      title: const Text('手动绑定平台凭据'),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              DropdownButtonFormField<String>(
                initialValue: _source,
                decoration: const InputDecoration(labelText: '音乐平台'),
                items: <DropdownMenuItem<String>>[
                  for (final p in kMusicPlatforms)
                    DropdownMenuItem<String>(value: p.id, child: Text('${p.label} (${p.id})')),
                ],
                onChanged: (v) => setState(() => _source = v ?? 'tx'),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _accountIdCtrl,
                decoration: const InputDecoration(
                  labelText: '账号 ID / UIN（汽水/酷我/咪咕粘贴 Cookie 时可留空自动识别）',
                ),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _nicknameCtrl,
                decoration: const InputDecoration(labelText: '显示昵称（可选）'),
              ),
              if (_source == 'tx') ...<Widget>[
                const SizedBox(height: 10),
                TextField(
                  controller: _qmKeystCtrl,
                  decoration: const InputDecoration(labelText: 'QQ qm_keyst'),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _refreshTokenCtrl,
                  decoration: const InputDecoration(labelText: 'QQ refresh_token（可选，用于自动续签）'),
                ),
              ] else ...<Widget>[
                const SizedBox(height: 10),
                TextField(
                  controller: _cookieCtrl,
                  maxLines: 3,
                  decoration: InputDecoration(
                    labelText: _source == 'qs'
                        ? '汽水 Cookie 或 sessionid'
                        : 'Cookie 字符串',
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _tokenCtrl,
                  decoration: const InputDecoration(labelText: 'Token / sessionid（可选）'),
                ),
              ],
              const SizedBox(height: 8),
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                dense: true,
                title: const Text('加入本地公共号池', style: TextStyle(fontSize: 12.5)),
                value: _poolEnabled,
                onChanged: (v) => setState(() => _poolEnabled = v ?? true),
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
          onPressed: _saving ? null : _submit,
          child: Text(_saving ? '保存中…' : '保存凭据'),
        ),
      ],
    );
  }
}
