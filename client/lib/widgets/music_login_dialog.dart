import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api/music_api.dart';
import '../models/client_account.dart';
import '../models/music_source.dart';
import '../platform/app_platform.dart';
import '../services/mobile_qr_helper.dart';
import '../theme/app_theme.dart';
import 'suxin_network_image.dart';

/// 六平台音乐账号授权弹窗：
/// - QQ：二维码扫码 / Cookie 导入
/// - 网易云 / 酷狗：二维码扫码 / 短信验证码 / Cookie 导入（酷狗支持概念版 / 标准版切换）
/// - 汽水音乐：汽水音乐 App 扫码（含 2046 二次安全验证闭环）/ sessionid(Cookie) 导入
/// - 酷我 / 咪咕 v5：短信验证码 / 账号密码（风控时展示官方图形验证码）/ Cookie(pacmtoken) 导入
class MusicLoginDialog extends StatefulWidget {
  const MusicLoginDialog({super.key, required this.api, required this.source});

  final MusicApi api;
  final MusicSource source;

  static Future<ClientAccountSession?> show(
    BuildContext context, {
    required MusicApi api,
    required MusicSource source,
  }) {
    return showDialog<ClientAccountSession>(
      context: context,
      barrierDismissible: false,
      builder: (context) => MusicLoginDialog(api: api, source: source),
    );
  }

  @override
  State<MusicLoginDialog> createState() => _MusicLoginDialogState();
}

enum _LoginTab { qr, sms, password, cookie }

class _MusicLoginDialogState extends State<MusicLoginDialog> {
  static const Duration _pollInterval = Duration(milliseconds: 1800);

  late _LoginTab _tab;
  MusicLoginSession? _session;
  String? _sessionId;
  String? _error;
  Timer? _pollTimer;
  bool _starting = false;
  bool _polling = false;
  bool _completed = false;
  bool _submitting = false;
  bool _savingQr = false;
  String _kugouMode = 'lite'; // 'lite'（概念版，推荐）或 'standard'（标准版）
  String? _autoOpenedVerifySessionId;

  // Kuwo, Migu v5, Kugou, NetEase SMS & Cookie form controllers
  KuwoCaptchaInfo? _kuwoCaptcha;
  String _kuwoTm = '';
  String _miguSessionId = '';
  String _miguCaptchaImg = '';
  bool _miguShowCaptcha = false;
  bool _sendingSms = false;
  final _mobileCtrl = TextEditingController();
  final _captchaCtrl = TextEditingController();
  final _smsCtrl = TextEditingController();
  final _usernameCtrl = TextEditingController();
  final _passwordCtrl = TextEditingController();
  final _cookieCtrl = TextEditingController();
  final _accountIdCtrl = TextEditingController();
  final _tokenCtrl = TextEditingController();

  bool get _isMigu => widget.source == MusicSource.migu;
  bool get _isKuwo => widget.source == MusicSource.kuwo;
  bool get _isKugou => widget.source == MusicSource.kugou;
  bool get _isNetease => widget.source == MusicSource.netease;
  bool get _isSoda => widget.source == MusicSource.soda;

  @override
  void initState() {
    super.initState();
    if (widget.source.supportsQrLogin) {
      _tab = _LoginTab.qr;
      unawaited(_startSession());
    } else {
      _tab = _LoginTab.sms;
      if (_isKuwo) {
        unawaited(_loadCaptcha());
      }
    }
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    final sessionId = _sessionId;
    if (!_completed && sessionId != null) {
      unawaited(_cancelSession(sessionId));
    }
    _mobileCtrl.dispose();
    _captchaCtrl.dispose();
    _smsCtrl.dispose();
    _usernameCtrl.dispose();
    _passwordCtrl.dispose();
    _cookieCtrl.dispose();
    _accountIdCtrl.dispose();
    _tokenCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadCaptcha() async {
    setState(() => _error = null);
    try {
      if (_isMigu) {
        final mode = _tab == _LoginTab.password ? 'password' : 'sms';
        final info = await widget.api.getMiguCaptcha(
          sessionId: _miguSessionId,
          mode: mode,
        );
        if (!mounted) return;
        setState(() {
          _miguSessionId = info.sessionId;
          _miguCaptchaImg = info.imageUrl;
          _miguShowCaptcha = true;
        });
      } else if (_isKuwo) {
        final info = await widget.api.getKuwoCaptcha();
        if (!mounted) return;
        setState(() => _kuwoCaptcha = info);
      }
    } on Object catch (error) {
      if (!mounted) return;
      setState(
        () => _error = '获取${widget.source.shortLabel}图形验证码失败：${_messageFor(error)}',
      );
    }
  }

  bool _applyMiguCaptchaIfRequired(Object error) {
    if (_isMigu && error is MusicApiException && error.needCaptcha) {
      setState(() {
        if (error.captchaSessionId.isNotEmpty) {
          _miguSessionId = error.captchaSessionId;
        }
        if (error.captchaImageUrl.isNotEmpty) {
          _miguCaptchaImg = error.captchaImageUrl;
        }
        _miguShowCaptcha = true;
        _captchaCtrl.clear();
        _sendingSms = false;
        _submitting = false;
        _error = error.message;
      });
      return true;
    }
    return false;
  }

  Future<void> _sendSms() async {
    if (_sendingSms) return;
    final mobile = _mobileCtrl.text.trim();
    final code = _captchaCtrl.text.trim();
    if (mobile.isEmpty || (_isKuwo && code.isEmpty)) {
      setState(
        () => _error = _isKuwo ? '请先输入手机号和图形验证码' : '请先输入手机号',
      );
      return;
    }
    setState(() {
      _sendingSms = true;
      _error = null;
    });
    try {
      if (_isMigu) {
        final res = await widget.api.sendMiguSms(
          sessionId: _miguSessionId,
          mobile: mobile,
          captcha: code,
        );
        if (!mounted) return;
        setState(() {
          if (res.sessionId.isNotEmpty) _miguSessionId = res.sessionId;
          _sendingSms = false;
        });
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(res.message)));
      } else if (_isKuwo) {
        final tm = await widget.api.sendKuwoSms(
          mobile: mobile,
          verifyCodeToken: _kuwoCaptcha?.token ?? '',
          verifyCode: code,
        );
        if (!mounted) return;
        setState(() {
          _kuwoTm = tm;
          _sendingSms = false;
        });
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('酷我短信验证码已发送，请查收')));
      } else if (_isKugou) {
        final msg = await widget.api.sendKugouSms(
          mobile: mobile,
          mode: _kugouMode,
        );
        if (!mounted) return;
        setState(() => _sendingSms = false);
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(msg)));
      } else if (_isNetease) {
        final msg = await widget.api.sendNeteaseSms(mobile: mobile);
        if (!mounted) return;
        setState(() => _sendingSms = false);
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(msg)));
      }
    } on Object catch (error) {
      if (!mounted) return;
      if (_applyMiguCaptchaIfRequired(error)) return;
      setState(() {
        _sendingSms = false;
        _error = _messageFor(error);
      });
      if (_isKuwo) {
        unawaited(_loadCaptcha());
      }
    }
  }

  Future<void> _submitFormLogin() async {
    if (_submitting) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      ClientAccountSession acc;
      if (_isMigu) {
        if (_tab == _LoginTab.sms) {
          acc = await widget.api.loginMigu(
            mode: 'sms',
            sessionId: _miguSessionId,
            mobile: _mobileCtrl.text,
            smsCode: _smsCtrl.text,
            captcha: _captchaCtrl.text,
          );
        } else if (_tab == _LoginTab.password) {
          acc = await widget.api.loginMigu(
            mode: 'password',
            sessionId: _miguSessionId,
            username: _usernameCtrl.text,
            password: _passwordCtrl.text,
            captcha: _captchaCtrl.text,
          );
        } else {
          acc = await widget.api.loginMigu(
            mode: 'cookie',
            cookie: _cookieCtrl.text,
            token: _tokenCtrl.text,
            userId: _accountIdCtrl.text,
          );
        }
      } else if (_isKuwo && _tab == _LoginTab.sms) {
        acc = await widget.api.loginKuwo(
          mode: 'sms',
          mobile: _mobileCtrl.text,
          smsCode: _smsCtrl.text,
          tm: _kuwoTm,
        );
      } else if (_isKuwo && _tab == _LoginTab.password) {
        acc = await widget.api.loginKuwo(
          mode: 'password',
          username: _usernameCtrl.text,
          password: _passwordCtrl.text,
          verifyCodeToken: _kuwoCaptcha?.token ?? '',
          verifyCode: _captchaCtrl.text,
        );
      } else if (_isKugou && _tab == _LoginTab.sms) {
        acc = await widget.api.loginKugouSms(
          mobile: _mobileCtrl.text,
          smsCode: _smsCtrl.text,
          mode: _kugouMode,
        );
      } else if (_isNetease && _tab == _LoginTab.sms) {
        acc = await widget.api.loginNeteaseSms(
          mobile: _mobileCtrl.text,
          smsCode: _smsCtrl.text,
        );
      } else {
        acc = await widget.api.loginWithCookie(
          source: widget.source,
          cookie: _cookieCtrl.text,
          accountId: _accountIdCtrl.text,
          token: _tokenCtrl.text,
        );
      }
      if (!mounted) return;
      _completed = true;
      Navigator.of(context).pop(acc);
    } on Object catch (error) {
      if (!mounted) return;
      if (_applyMiguCaptchaIfRequired(error)) return;
      setState(() {
        _submitting = false;
        _error = _messageFor(error);
      });
    }
  }

  Future<void> _saveQrToGallery() async {
    final imageUrl = _session?.imageUrl ?? '';
    if (imageUrl.isEmpty || _savingQr) return;
    setState(() => _savingQr = true);
    try {
      final bytes = await widget.api.fetchQrBytes(imageUrl);
      final ok = await MobileQrHelper.saveQrImageToGallery(
        bytes,
        filename: 'suxin_qr_${widget.source.storageValue}_${DateTime.now().millisecondsSinceEpoch}.png',
      );
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            ok
                ? '二维码已保存到系统相册，请在${widget.source.qrAppName}中打开扫一扫从相册选取'
                : '保存二维码失败，请直接截屏后在${widget.source.qrAppName}中扫码',
          ),
        ),
      );
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('保存二维码失败：${_messageFor(error)}')),
      );
    } finally {
      if (mounted) {
        setState(() => _savingQr = false);
      }
    }
  }

  Future<void> _launchTargetApp() async {
    final opened = await MobileQrHelper.launchExternalApp(
      uris: widget.source.appLaunchSchemes,
      androidPackages: widget.source.androidLaunchPackages,
    );
    if (!mounted) return;
    if (!opened) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('未检测到已安装的${widget.source.qrAppName}，请先保存二维码后手动扫码'),
        ),
      );
    }
  }

  Future<void> _openSecondVerifyPage(String rawVerifyUrl) async {
    final fullUrl = widget.api.resolveUrl(rawVerifyUrl);
    if (fullUrl.isEmpty) return;
    final opened = await MobileQrHelper.launchExternalApp(
      uris: <String>[fullUrl],
    );
    if (!mounted) return;
    if (!opened) {
      await Clipboard.setData(ClipboardData(text: fullUrl));
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('已复制安全验证链接，请在系统浏览器中粘贴打开并完成短信验证，完成后将自动登录'),
        ),
      );
    }
  }

  Future<void> _copySecondVerifyUrl(String rawVerifyUrl) async {
    final fullUrl = widget.api.resolveUrl(rawVerifyUrl);
    if (fullUrl.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: fullUrl));
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(
      const SnackBar(content: Text('安全验证链接已复制，可在浏览器打开完成验证')),
    );
  }

  Future<void> _switchKugouMode(String mode) async {
    if (_kugouMode == mode) return;
    setState(() {
      _kugouMode = mode;
      _error = null;
    });
    if (_tab == _LoginTab.qr) {
      await _startSession();
    }
  }

  Future<void> _startSession() async {
    _pollTimer?.cancel();
    final previousSessionId = _sessionId;
    _sessionId = null;
    _autoOpenedVerifySessionId = null;
    if (mounted) {
      setState(() {
        _starting = true;
        _error = null;
        _session = null;
        _completed = false;
      });
    }
    if (previousSessionId != null) {
      unawaited(_cancelSession(previousSessionId));
    }

    try {
      final session = await widget.api.startLogin(
        widget.source,
        mode: _isKugou ? _kugouMode : null,
      );
      if (!mounted) {
        if (session.sessionId.isNotEmpty) {
          unawaited(_cancelSession(session.sessionId));
        }
        return;
      }
      if (session.sessionId.isEmpty) {
        throw const MusicApiException('后端没有返回扫码会话 ID');
      }
      setState(() {
        _session = session;
        _sessionId = session.sessionId;
        _starting = false;
      });
      if (_isTerminal(session.status)) return;
      _schedulePoll();
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _starting = false;
        _error = _messageFor(error);
      });
    }
  }

  void _schedulePoll({Duration delay = _pollInterval}) {
    _pollTimer?.cancel();
    if (!mounted || _completed || _tab != _LoginTab.qr) return;
    _pollTimer = Timer(delay, () => unawaited(_poll()));
  }

  Future<void> _poll() async {
    final sessionId = _sessionId;
    if (!mounted || _completed || _polling || sessionId == null) return;
    _polling = true;
    try {
      final session = await widget.api.pollLogin(widget.source, sessionId);
      if (!mounted || _completed) return;
      if (session.status == 'completed') {
        final account = session.account;
        if (account == null) {
          throw const MusicApiException('扫码成功，但后端没有返回完整授权信息');
        }
        _completed = true;
        _pollTimer?.cancel();
        Navigator.of(context).pop(account);
        return;
      }
      final previousImageUrl = _session?.imageUrl ?? '';
      final previousQrUrl = _session?.qrUrl ?? '';
      final previousVerifyUrl = _session?.verifyUrl ?? '';
      final mergedSession = session.copyWith(
        imageUrl: session.imageUrl.isEmpty
            ? previousImageUrl
            : session.imageUrl,
        qrUrl: session.qrUrl.isEmpty ? previousQrUrl : session.qrUrl,
        verifyUrl: session.verifyUrl.isEmpty
            ? previousVerifyUrl
            : session.verifyUrl,
      );
      setState(() {
        _session = mergedSession;
        _error = null;
      });
      if (mergedSession.status == 'second_verify' &&
          mergedSession.verifyUrl.isNotEmpty &&
          _autoOpenedVerifySessionId != mergedSession.sessionId) {
        _autoOpenedVerifySessionId = mergedSession.sessionId;
        if (AppPlatform.isMobile) {
          unawaited(_openSecondVerifyPage(mergedSession.verifyUrl));
        }
      }
      if (_isTerminal(mergedSession.status)) {
        _pollTimer?.cancel();
        return;
      }
      _schedulePoll();
    } on Object catch (error) {
      if (!mounted || _completed) return;
      final statusCode = error is MusicApiException ? error.statusCode : null;
      if (statusCode == 404) {
        _pollTimer?.cancel();
        setState(() {
          _session = MusicLoginSession(
            sessionId: sessionId,
            status: 'expired',
            message: '二维码会话已失效，请重新获取',
            source: widget.source,
            expiresAt: _session?.expiresAt,
          );
          _error = null;
        });
      } else {
        setState(() => _error = '网络异常，正在重试：${_messageFor(error)}');
        _schedulePoll(delay: const Duration(seconds: 2));
      }
    } finally {
      _polling = false;
    }
  }

  Future<void> _cancelSession(String sessionId) async {
    try {
      await widget.api.cancelLogin(widget.source, sessionId);
    } on Object {
      // ignore
    }
  }

  bool _isTerminal(String status) =>
      status == 'completed' ||
      status == 'expired' ||
      status == 'rejected' ||
      status == 'canceled' ||
      status == 'error' ||
      status == 'failed';

  bool get _canRetry => _session == null || _isTerminal(_session!.status);

  String _messageFor(Object error) =>
      error is MusicApiException ? error.message : error.toString();

  Uint8List? _decodeDataUri(String raw) {
    final idx = raw.indexOf(',');
    final b64 = idx > 0 ? raw.substring(idx + 1) : raw;
    try {
      return base64Decode(b64.trim());
    } on Object {
      return null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final availableHeight = (MediaQuery.sizeOf(context).height - 40).clamp(
      360.0,
      780.0,
    );
    return Dialog(
      backgroundColor: Colors.transparent,
      elevation: 0,
      insetPadding: const EdgeInsets.all(20),
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: 440, maxHeight: availableHeight),
        child: DecoratedBox(
          decoration: appDialogDecoration(),
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(22, 20, 22, 22),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Container(
                      width: 42,
                      height: 42,
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topLeft,
                          end: Alignment.bottomRight,
                          colors: <Color>[
                            AppColors.accentStrong,
                            AppColors.accentDeep,
                          ],
                        ),
                        borderRadius: BorderRadius.circular(13),
                      ),
                      child: Icon(
                        widget.source.supportsQrLogin
                            ? Icons.qr_code_2_rounded
                            : Icons.login_rounded,
                        color: Colors.white,
                        size: 24,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            '${widget.source.label}登录授权',
                            style: TextStyle(
                              color: AppColors.textPrimary,
                              fontSize: 18,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            '纯 Go 官方协议 · 自动后台续签保活',
                            style: TextStyle(
                              color: AppColors.textMuted,
                              fontSize: 11,
                            ),
                          ),
                        ],
                      ),
                    ),
                    IconButton(
                      key: const ValueKey<String>('close-login-dialog'),
                      tooltip: '关闭',
                      onPressed: () => Navigator.of(context).pop(),
                      icon: const Icon(Icons.close_rounded),
                    ),
                  ],
                ),
                const SizedBox(height: 14),
                _buildTabBar(),
                const SizedBox(height: 16),
                if (_tab == _LoginTab.qr)
                  _buildQrBody()
                else if (_tab == _LoginTab.sms)
                  _buildSmsBody()
                else if (_tab == _LoginTab.password)
                  _buildPasswordBody()
                else
                  _buildCookieBody(),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildTabBar() {
    final tabs = <(_LoginTab, String)>[
      if (widget.source.supportsQrLogin) (_LoginTab.qr, '扫码登录'),
      if (widget.source.supportsSmsLogin) (_LoginTab.sms, '短信登录'),
      if (widget.source.supportsPasswordLogin) (_LoginTab.password, '密码登录'),
      (_LoginTab.cookie, 'Cookie 导入'),
    ];
    return Wrap(
      spacing: 8,
      runSpacing: 6,
      children: <Widget>[
        for (final (tab, label) in tabs)
          ChoiceChip(
            key: ValueKey<String>('login-tab-${tab.name}'),
            label: Text(label),
            selected: _tab == tab,
            selectedColor: AppColors.accentSoft,
            labelStyle: TextStyle(
              color: _tab == tab
                  ? AppColors.accentStrong
                  : AppColors.textSecondary,
              fontWeight: FontWeight.w700,
              fontSize: 12,
            ),
            side: BorderSide(
              color: _tab == tab ? AppColors.accentBorder : AppColors.border,
            ),
            onSelected: (_) {
              if (_tab == tab) return;
              setState(() {
                _tab = tab;
                _error = null;
                if (_isMigu) {
                  _miguShowCaptcha = false;
                  _miguCaptchaImg = '';
                  _captchaCtrl.clear();
                }
              });
              if (tab == _LoginTab.qr) {
                if (_session == null || _canRetry) {
                  unawaited(_startSession());
                } else {
                  _schedulePoll();
                }
              } else if (_isKuwo &&
                  (tab == _LoginTab.sms || tab == _LoginTab.password) &&
                  _kuwoCaptcha == null) {
                unawaited(_loadCaptcha());
              }
            },
          ),
      ],
    );
  }

  Widget _buildKugouModeSelector() {
    if (!_isKugou) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Wrap(
        spacing: 8,
        runSpacing: 6,
        alignment: WrapAlignment.center,
        children: <Widget>[
          ChoiceChip(
            key: const ValueKey<String>('kugou-mode-lite'),
            label: const Text('概念版（推荐 · 每日领 VIP）'),
            selected: _kugouMode == 'lite',
            selectedColor: AppColors.accentSoft,
            labelStyle: TextStyle(
              color: _kugouMode == 'lite'
                  ? AppColors.accentStrong
                  : AppColors.textSecondary,
              fontWeight: FontWeight.w600,
              fontSize: 11.5,
            ),
            side: BorderSide(
              color: _kugouMode == 'lite'
                  ? AppColors.accentBorder
                  : AppColors.border,
            ),
            onSelected: (_) => unawaited(_switchKugouMode('lite')),
          ),
          ChoiceChip(
            key: const ValueKey<String>('kugou-mode-standard'),
            label: const Text('标准版'),
            selected: _kugouMode == 'standard',
            selectedColor: AppColors.accentSoft,
            labelStyle: TextStyle(
              color: _kugouMode == 'standard'
                  ? AppColors.accentStrong
                  : AppColors.textSecondary,
              fontWeight: FontWeight.w600,
              fontSize: 11.5,
            ),
            side: BorderSide(
              color: _kugouMode == 'standard'
                  ? AppColors.accentBorder
                  : AppColors.border,
            ),
            onSelected: (_) => unawaited(_switchKugouMode('standard')),
          ),
        ],
      ),
    );
  }

  Widget _buildQrBody() {
    final session = _session;
    final imageUrl = session?.imageUrl ?? '';
    if (_starting) {
      return SizedBox(
        height: 260,
        child: Center(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              const CircularProgressIndicator(strokeWidth: 2.5),
              const SizedBox(height: 14),
              Text(
                '正在获取${widget.source.label}二维码…',
                style: TextStyle(color: AppColors.textSecondary),
              ),
            ],
          ),
        ),
      );
    }
    if (session == null || (_canRetry && _isTerminal(session.status))) {
      return SizedBox(
        height: 240,
        child: Center(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Icon(
                Icons.qr_code_scanner_rounded,
                size: 48,
                color: AppColors.warning,
              ),
              const SizedBox(height: 12),
              Text(
                _error ?? session?.message ?? '二维码获取失败或已过期',
                textAlign: TextAlign.center,
                style: TextStyle(color: AppColors.textPrimary, fontSize: 13.5),
              ),
              const SizedBox(height: 18),
              FilledButton.icon(
                onPressed: () => unawaited(_startSession()),
                icon: const Icon(Icons.refresh_rounded, size: 18),
                label: const Text('重新获取二维码'),
              ),
            ],
          ),
        ),
      );
    }
    if (session.status == 'second_verify' && session.verifyUrl.isNotEmpty) {
      return Column(
        children: <Widget>[
          Container(
            width: double.infinity,
            padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 20),
            decoration: BoxDecoration(
              color: AppColors.accentSoft.withValues(alpha: 0.45),
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: AppColors.accentBorder),
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Icon(
                  Icons.verified_user_rounded,
                  size: 44,
                  color: AppColors.accentStrong,
                ),
                const SizedBox(height: 10),
                Text(
                  '需要完成字节安全二次验证',
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 15,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 6),
                Text(
                  session.message.isNotEmpty
                      ? session.message
                      : '请在浏览器中完成官方短信验证，验证通过后返回本页将自动完成登录',
                  textAlign: TextAlign.center,
                  style: TextStyle(
                    color: AppColors.textSecondary,
                    fontSize: 12.5,
                  ),
                ),
                const SizedBox(height: 16),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  alignment: WrapAlignment.center,
                  children: <Widget>[
                    FilledButton.icon(
                      key: const ValueKey<String>('qr-open-second-verify-btn'),
                      onPressed: () =>
                          unawaited(_openSecondVerifyPage(session.verifyUrl)),
                      icon: const Icon(Icons.open_in_browser_rounded, size: 18),
                      label: const Text('打开安全验证页面'),
                    ),
                    OutlinedButton.icon(
                      key: const ValueKey<String>('qr-copy-second-verify-btn'),
                      onPressed: () =>
                          unawaited(_copySecondVerifyUrl(session.verifyUrl)),
                      icon: const Icon(Icons.copy_rounded, size: 16),
                      label: const Text('复制验证链接'),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                TextButton.icon(
                  onPressed: () => unawaited(_startSession()),
                  icon: const Icon(Icons.refresh_rounded, size: 16),
                  label: const Text('重新获取二维码'),
                ),
              ],
            ),
          ),
          if (_error != null) ...<Widget>[
            const SizedBox(height: 10),
            Text(
              _error!,
              textAlign: TextAlign.center,
              style: TextStyle(color: AppColors.warning, fontSize: 12),
            ),
          ],
        ],
      );
    }
    return Column(
      children: <Widget>[
        _buildKugouModeSelector(),
        Container(
          width: 224,
          height: 224,
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: Colors.white,
            borderRadius: BorderRadius.circular(18),
          ),
          child: imageUrl.isEmpty
              ? Center(
                  child: Icon(
                    Icons.qr_code_2_rounded,
                    size: 56,
                    color: AppColors.textDisabled,
                  ),
                )
              : SuxinNetworkImage(
                  url: widget.api.resolveUrl(imageUrl),
                  imageKey: ValueKey<String>('login-image-${session.sessionId}'),
                  fallbackUrlResolver: widget.api.fallbackMediaUrl,
                  width: 204,
                  height: 204,
                  fit: BoxFit.contain,
                  filterQuality: FilterQuality.none,
                  gaplessPlayback: true,
                ),
        ),
        const SizedBox(height: 12),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
          decoration: BoxDecoration(
            color: AppColors.accentSoft,
            borderRadius: BorderRadius.circular(999),
            border: Border.all(color: AppColors.accentBorder),
          ),
          child: Text(
            session.message.isNotEmpty
                ? session.message
                : '请使用${widget.source.qrAppName}扫码确认',
            textAlign: TextAlign.center,
            style: TextStyle(
              color: AppColors.accentStrong,
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        if (AppPlatform.isMobile && imageUrl.isNotEmpty) ...<Widget>[
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            alignment: WrapAlignment.center,
            children: <Widget>[
              OutlinedButton.icon(
                key: const ValueKey<String>('qr-save-gallery-btn'),
                onPressed: _savingQr ? null : () => unawaited(_saveQrToGallery()),
                icon: _savingQr
                    ? const SizedBox.square(
                        dimension: 14,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.save_alt_rounded, size: 16),
                label: Text(_savingQr ? '保存中…' : '保存二维码到相册'),
              ),
              FilledButton.tonalIcon(
                key: const ValueKey<String>('qr-open-app-btn'),
                onPressed: () => unawaited(_launchTargetApp()),
                style: FilledButton.styleFrom(
                  backgroundColor: AppColors.accentSoft,
                  foregroundColor: AppColors.accentStrong,
                ),
                icon: const Icon(Icons.open_in_new_rounded, size: 16),
                label: Text('打开${widget.source.qrAppName}'),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            '单台手机登录技巧：点击「保存二维码到相册」后，点击「打开${widget.source.qrAppName}」使用扫一扫（相册选图）即可授权。',
            textAlign: TextAlign.center,
            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
          ),
        ],
        if (_error != null) ...<Widget>[
          const SizedBox(height: 10),
          Text(
            _error!,
            textAlign: TextAlign.center,
            style: TextStyle(color: AppColors.warning, fontSize: 12),
          ),
        ],
      ],
    );
  }

  Widget _buildCaptchaRow() {
    final rawUrl = _isMigu ? _miguCaptchaImg : (_kuwoCaptcha?.imageUrl ?? '');
    final imgBytes = rawUrl.isNotEmpty ? _decodeDataUri(rawUrl) : null;
    return Row(
      children: <Widget>[
        Expanded(
          child: TextField(
            controller: _captchaCtrl,
            decoration: const InputDecoration(
              labelText: '官方图形验证码',
              hintText: '输入右侧字符',
            ),
          ),
        ),
        const SizedBox(width: 10),
        InkWell(
          onTap: () => unawaited(_loadCaptcha()),
          borderRadius: BorderRadius.circular(10),
          child: Container(
            width: 108,
            height: 44,
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: AppColors.border),
            ),
            alignment: Alignment.center,
            child: imgBytes != null
                ? ClipRRect(
                    borderRadius: BorderRadius.circular(9),
                    child: Image.memory(imgBytes, fit: BoxFit.contain),
                  )
                : Text(
                    '点击刷新',
                    style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                  ),
          ),
        ),
      ],
    );
  }

  Widget _buildSmsBody() {
    final label = widget.source.shortLabel;
    final showCaptcha =
        _isKuwo || (_isMigu && (_miguShowCaptcha || _miguCaptchaImg.isNotEmpty));
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        _buildKugouModeSelector(),
        TextField(
          key: const ValueKey<String>('sms-mobile-field'),
          controller: _mobileCtrl,
          keyboardType: TextInputType.phone,
          decoration: InputDecoration(
            labelText: '$label手机号',
            hintText: '输入 11 位手机号',
          ),
        ),
        if (showCaptcha) ...<Widget>[
          const SizedBox(height: 12),
          _buildCaptchaRow(),
        ],
        const SizedBox(height: 12),
        Row(
          children: <Widget>[
            Expanded(
              child: TextField(
                key: const ValueKey<String>('sms-code-field'),
                controller: _smsCtrl,
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(
                  labelText: '短信验证码',
                  hintText: '输入手机收到的验证码',
                ),
              ),
            ),
            const SizedBox(width: 10),
            OutlinedButton(
              key: const ValueKey<String>('sms-send-btn'),
              onPressed: _sendingSms ? null : () => unawaited(_sendSms()),
              child: Text(_sendingSms ? '发送中' : '发短信'),
            ),
          ],
        ),
        if (_isNetease) ...<Widget>[
          const SizedBox(height: 8),
          Text(
            '提示：若网易云接口触发易盾风控，可切换到「扫码登录」快速授权。',
            style: TextStyle(color: AppColors.textMuted, fontSize: 11),
          ),
        ],
        if (_error != null) ...<Widget>[
          const SizedBox(height: 10),
          Text(_error!, style: TextStyle(color: AppColors.error, fontSize: 12)),
        ],
        const SizedBox(height: 16),
        FilledButton(
          key: const ValueKey<String>('sms-submit-btn'),
          onPressed: _submitting ? null : () => unawaited(_submitFormLogin()),
          child: Text(_submitting ? '登录中…' : '登录$label账号'),
        ),
      ],
    );
  }

  Widget _buildPasswordBody() {
    final label = widget.source.shortLabel;
    final showCaptcha =
        _isKuwo || (_isMigu && (_miguShowCaptcha || _miguCaptchaImg.isNotEmpty));
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        TextField(
          controller: _usernameCtrl,
          decoration: InputDecoration(
            labelText: _isMigu ? '咪咕账号 / 手机号 / 邮箱' : '酷我账号 / 手机号',
          ),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: _passwordCtrl,
          obscureText: true,
          decoration: const InputDecoration(labelText: '密码'),
        ),
        if (showCaptcha) ...<Widget>[
          const SizedBox(height: 12),
          _buildCaptchaRow(),
        ],
        if (_error != null) ...<Widget>[
          const SizedBox(height: 10),
          Text(_error!, style: TextStyle(color: AppColors.error, fontSize: 12)),
        ],
        const SizedBox(height: 16),
        FilledButton(
          onPressed: _submitting ? null : () => unawaited(_submitFormLogin()),
          child: Text(_submitting ? '登录中…' : '登录$label账号'),
        ),
      ],
    );
  }

  Widget _buildCookieBody() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        TextField(
          controller: _accountIdCtrl,
          decoration: const InputDecoration(
            labelText: '账号 ID（可选，自动识别）',
          ),
        ),
        if (_isKugou || _isMigu) ...<Widget>[
          const SizedBox(height: 10),
          TextField(
            controller: _tokenCtrl,
            decoration: InputDecoration(
              labelText: _isMigu ? 'pacmtoken（推荐，直接填写即可）' : 'Token（可选）',
            ),
          ),
        ],
        const SizedBox(height: 10),
        TextField(
          controller: _cookieCtrl,
          maxLines: 3,
          decoration: InputDecoration(
            labelText: _isMigu
                ? '咪咕 v5 Cookie（含 pacmtoken，可选）'
                : _isSoda
                ? '汽水音乐 sessionid 或完整 Cookie'
                : '${widget.source.label} Cookie',
            hintText: _isMigu
                ? '从 music.migu.cn/v5 浏览器复制 Cookie 或 pacmtoken'
                : _isSoda
                ? '从 music.douyin.com 浏览器复制 Cookie（含 sessionid）'
                : '从浏览器复制对应平台完整 Cookie',
          ),
        ),
        if (_error != null) ...<Widget>[
          const SizedBox(height: 10),
          Text(_error!, style: TextStyle(color: AppColors.error, fontSize: 12)),
        ],
        const SizedBox(height: 16),
        FilledButton(
          onPressed: _submitting ? null : () => unawaited(_submitFormLogin()),
          child: Text(_submitting ? '验证中…' : '验证并绑定账号'),
        ),
      ],
    );
  }
}
