import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import '../models/app_update.dart';
import '../models/client_account.dart';
import '../models/lyric.dart';
import '../models/mv.dart';
import '../models/music_source.dart';
import '../models/playback.dart';
import '../models/playlist.dart';
import '../models/song.dart';
import '../platform/app_platform.dart';
import 'origin_pool.dart';

export 'origin_pool.dart';

/// 酷我图形验证码信息。
class KuwoCaptchaInfo {
  const KuwoCaptchaInfo({required this.token, required this.imageUrl});
  final String token;
  final String imageUrl;
}

/// 咪咕 v5 官方风控图形验证码信息（绑定后端 passport sessionId）。
class MiguCaptchaInfo {
  const MiguCaptchaInfo({
    required this.sessionId,
    required this.imageUrl,
    this.graphType = '',
  });
  final String sessionId;
  final String imageUrl;
  final String graphType;
}

/// 咪咕 v5 发送短信结果。
class MiguSmsResult {
  const MiguSmsResult({
    required this.sessionId,
    required this.sent,
    required this.message,
  });
  final String sessionId;
  final bool sent;
  final String message;
}

/// 公开链接 / 酷狗码歌单导入结果。
class LinkImportedPlaylist {
  const LinkImportedPlaylist({
    required this.source,
    required this.name,
    required this.songs,
  });

  final MusicSource source;
  final String name;
  final List<Song> songs;
}

/// 发现页实时榜单条目。
class DiscoverLeaderboard {
  const DiscoverLeaderboard({
    required this.source,
    required this.id,
    required this.bangId,
    required this.name,
    required this.coverUrl,
    required this.updateFrequency,
  });

  final String source;
  final String id;
  final String bangId;
  final String name;
  final String coverUrl;
  final String updateFrequency;

  factory DiscoverLeaderboard.fromJson(Map<String, dynamic> json) {
    return DiscoverLeaderboard(
      source: json['source']?.toString() ?? 'wy',
      id: json['id']?.toString() ?? '',
      bangId: json['bangId']?.toString() ?? json['id']?.toString() ?? '',
      name: json['name']?.toString() ?? '',
      coverUrl: json['coverUrl']?.toString() ?? '',
      updateFrequency: json['updateFrequency']?.toString() ?? '',
    );
  }
}

/// 发现页跨平台推荐歌单条目。
class DiscoverSongList {
  const DiscoverSongList({
    required this.source,
    required this.id,
    required this.name,
    required this.author,
    required this.coverUrl,
    required this.playCount,
  });

  final String source;
  final String id;
  final String name;
  final String author;
  final String coverUrl;
  final String playCount;

  factory DiscoverSongList.fromJson(Map<String, dynamic> json) {
    return DiscoverSongList(
      source: json['source']?.toString() ?? 'wy',
      id: json['id']?.toString() ?? '',
      name: json['name']?.toString() ?? '',
      author: json['author']?.toString() ?? '',
      coverUrl: json['coverUrl']?.toString() ?? '',
      playCount: json['playCount']?.toString() ?? '',
    );
  }
}

/// 个人中心会员资料（对应后端 gf_member）。
class MemberProfile {
  const MemberProfile({
    required this.id,
    required this.username,
    required this.nickname,
    required this.email,
    required this.avatar,
    required this.level,
    required this.status,
  });

  final int id;
  final String username;
  final String nickname;
  final String email;
  final String avatar;
  final int level;
  final int status;

  String get displayName =>
      nickname.trim().isNotEmpty ? nickname.trim() : username;

  String get avatarFallbackText {
    final text = displayName.trim();
    if (text.isEmpty) return '我';
    return text.substring(0, 1).toUpperCase();
  }

  factory MemberProfile.fromJson(Map<String, dynamic> json) {
    return MemberProfile(
      id: int.tryParse(json['id']?.toString() ?? '') ?? 0,
      username: json['username']?.toString().trim() ?? '',
      nickname: json['nickname']?.toString().trim() ?? '',
      email: json['email']?.toString().trim() ?? '',
      avatar: json['avatar']?.toString().trim() ?? '',
      level: int.tryParse(json['level']?.toString() ?? '') ?? 0,
      status: int.tryParse(json['status']?.toString() ?? '') ?? 1,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
    'id': id,
    'username': username,
    'nickname': nickname,
    'email': email,
    'avatar': avatar,
    'level': level,
    'status': status,
  };
}

/// 个人账号登录 / 注册结果。
class MemberAuthResult {
  const MemberAuthResult({required this.member, required this.token});

  final MemberProfile member;
  final String token;
}

/// 服务端播放器公共配置（含 Web/发现页访问模式与口令锁定状态）。
class PlayerServerConfig {
  const PlayerServerConfig({
    this.title = '小柒音乐',
    this.version = '2.0.0',
    this.playerAuthMode = 'open',
    this.passcodeRequired = false,
    this.memberRequired = false,
    this.accessUnlocked = true,
    this.allowMemberRegister = true,
  });

  final String title;
  final String version;
  final String playerAuthMode;
  final bool passcodeRequired;
  final bool memberRequired;
  final bool accessUnlocked;
  final bool allowMemberRegister;

  factory PlayerServerConfig.fromJson(Map<String, dynamic> json) {
    final mode = json['playerAuthMode']?.toString().trim() ?? 'open';
    final passcodeRequired = json['passcodeRequired'] == true || mode == 'passcode';
    final memberRequired = json['memberRequired'] == true || mode == 'member';
    final unlocked = json.containsKey('accessUnlocked')
        ? json['accessUnlocked'] == true
        : (!passcodeRequired && !memberRequired);
    return PlayerServerConfig(
      title: json['title']?.toString().trim().isNotEmpty == true
          ? json['title'].toString().trim()
          : '小柒音乐',
      version: json['version']?.toString().trim() ?? '2.0.0',
      playerAuthMode: mode,
      passcodeRequired: passcodeRequired,
      memberRequired: memberRequired,
      accessUnlocked: unlocked,
      allowMemberRegister: json['allowMemberRegister'] != false,
    );
  }
}

/// 访问小柒音乐后端服务的跨平台客户端（支持官方双路主备容灾与只读对冲加速）。
class MusicApi {
  /// 客户端版本标识（与 pubspec.yaml 保持同步）。
  static const String appVersionName = '1.0.0';
  static const int appVersionCode = 1;

  /// 默认生产主节点服务地址（20M 主机）；自定义服务器版可通过 SQLite 动态覆盖。
  static const String defaultProductionBaseUrl = defaultPrimaryMusicBaseUrl;

  /// 默认生产备用节点服务地址（5M 备机）。
  static const String defaultBackupBaseUrl = defaultBackupMusicBaseUrl;

  /// 编译期标志：是否为「小柒音乐·自定义」版本。
  static const bool isCustomServerBuild = bool.fromEnvironment(
    'CUSTOM_SERVER',
    defaultValue: false,
  );

  /// 面向用户的应用名称。
  static const String appDisplayName = '小柒音乐·本地版';

  MusicApi({String? baseUrl, OriginPool? pool, http.Client? client})
    : pool =
          pool ??
          OriginPool(
            initialOrigin: baseUrl == null
                ? _defaultBaseUrl()
                : _normalizeBaseUrl(baseUrl),
          ),
      _client = client ?? http.Client(),
      _ownsClient = client == null;

  static String _defaultBaseUrl() {
    const configured = String.fromEnvironment('API_BASE_URL');
    if (configured.isNotEmpty) return _normalizeBaseUrl(configured);
    return defaultProductionBaseUrl;
  }

  static String _normalizeBaseUrl(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return defaultProductionBaseUrl;
    return OriginPool.normalizeOrigin(trimmed);
  }

  final OriginPool pool;
  void Function(String standbyOrigin)? onFailoverToStandby;
  http.Client _client;
  final bool _ownsClient;
  MusicSource _activeSource = MusicSource.qq;
  final Map<MusicSource, ClientAccountSession?> _accounts =
      <MusicSource, ClientAccountSession?>{};
  String _memberToken = '';
  String _passcode = '';

  /// 当前生效的后端地址。
  String get baseUrl => pool.activeOrigin;

  /// 当前双路路由策略。
  OriginRoutingMode get routingMode => pool.routingMode;
  set routingMode(OriginRoutingMode mode) => pool.routingMode = mode;

  /// 获取官方主/备媒体代理地址（/media/stream、/media/cover 等）的对端回退地址。
  String? fallbackMediaUrl(String rawUrl) => pool.fallbackUrlFor(rawUrl);

  /// 当前保存的访问口令。
  String get passcode => _passcode;

  /// 设置当前个人会员会话令牌（用于 X-Music-Token）。
  void setMemberToken(String? token) {
    _memberToken = token?.trim() ?? '';
  }

  /// 设置服务端访问口令（用于 X-Music-Passcode）。
  void setPasscode(String? code) {
    _passcode = code?.trim() ?? '';
  }

  /// 将第三方平台图片地址包装为后端防盗链封面代理（/media/cover），解决网易云/酷狗/酷我/QQ/汽水防盗链与 HTTP 混用裂图。
  String coverProxyUrl(String rawUrl, {int size = 300}) {
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty) return '';
    if (trimmed.startsWith('data:')) return trimmed;
    if (trimmed.contains('/media/cover?')) {
      return resolveUrl(trimmed);
    }
    var target = trimmed;
    if (target.startsWith('//')) {
      target = 'https:$target';
    } else if (!target.startsWith('http://') && !target.startsWith('https://')) {
      return resolveUrl(target);
    }
    return '${pool.activeOrigin}/media/cover?url=${Uri.encodeQueryComponent(target)}&size=$size';
  }

  /// 下载二维码图片原始字节（用于移动端保存到系统相册，失败时自动对端重试一次）。
  Future<Uint8List> fetchQrBytes(String imageUrl) async {
    final resolved = resolveUrl(imageUrl);
    if (resolved.isEmpty) {
      throw const MusicApiException('二维码图片地址为空');
    }
    if (resolved.startsWith('data:')) {
      final idx = resolved.indexOf(',');
      final b64 = idx > 0 ? resolved.substring(idx + 1) : resolved;
      return base64Decode(b64.trim());
    }
    final fallback = fallbackMediaUrl(resolved);
    final candidates = <String>[
      resolved,
      if (fallback != null && fallback.isNotEmpty && fallback != resolved)
        fallback,
    ];
    MusicApiException? lastError;
    for (final candidate in candidates) {
      try {
        final resp = await _client
            .get(Uri.parse(candidate))
            .timeout(const Duration(seconds: 15));
        if (resp.statusCode >= 200 &&
            resp.statusCode < 300 &&
            resp.bodyBytes.isNotEmpty) {
          return resp.bodyBytes;
        }
        lastError = MusicApiException('二维码图片下载失败（HTTP ${resp.statusCode}）');
      } on Object catch (err) {
        lastError = err is MusicApiException
            ? err
            : const MusicApiException('二维码图片下载失败');
      }
    }
    throw lastError ?? const MusicApiException('二维码图片下载失败');
  }

  /// 读取后端公共配置与访问门控状态。
  Future<PlayerServerConfig?> fetchConfig() async {
    try {
      final data = await _getV1Data('/api/v1/config');
      if (data is Map<String, dynamic>) {
        return PlayerServerConfig.fromJson(data);
      }
    } on Object {
      // Ignore config errors on offline launch or minimal mock servers.
    }
    return null;
  }

  /// 校验后端访问口令，成功后自动保存至请求头。
  Future<bool> verifyPasscode(String passcode) async {
    final trimmed = passcode.trim();
    if (trimmed.isEmpty) {
      throw const MusicApiException('请输入访问口令');
    }
    final data = await _postV1Data(
      '/api/v1/auth/passcode',
      body: <String, dynamic>{'passcode': trimmed},
    );
    if (data is Map<String, dynamic> && data['valid'] == true) {
      final token = data['passcodeToken']?.toString().trim() ?? '';
      _passcode = token.isNotEmpty ? token : trimmed;
      return true;
    }
    return false;
  }

  /// 运行时切换后端地址（支持官方主/备/次切节点及局域网如 `10.10.1.11:5320` 或自定义服务器配置）。
  void setBaseUrl(String newBaseUrl) {
    final trimmed = newBaseUrl.trim();
    final lower = trimmed.toLowerCase();
    if (trimmed.contains('://') &&
        !lower.startsWith('http://') &&
        !lower.startsWith('https://')) {
      throw const MusicApiException('请输入合法的 http:// 或 https:// 服务器地址');
    }
    final normalized = _normalizeBaseUrl(trimmed);
    final parsed = Uri.tryParse(normalized);
    if (parsed == null ||
        !parsed.hasScheme ||
        (parsed.scheme != 'http' && parsed.scheme != 'https') ||
        parsed.host.isEmpty ||
        parsed.host.contains(' ')) {
      throw const MusicApiException('请输入合法的 http:// 或 https:// 服务器地址');
    }
    pool.setOrigin(normalized);
  }

  /// 拉取小柒音乐后端公开的 `/music/api/v1/client/routing` 动态路由配置。
  Future<MusicRoutingConfig?> fetchClientRoutingConfig({
    String? preferredHostOrigin,
    List<String> extraHostOrigins = const <String>[],
  }) async {
    final seen = <String>{};
    final seeds = <String>[];
    void addSeed(String? raw) {
      final host = OriginPool.hostOriginOf(raw ?? '');
      if (host.isNotEmpty && seen.add(host)) {
        seeds.add(host);
      }
    }

    if (preferredHostOrigin != null && preferredHostOrigin.trim().isNotEmpty) {
      addSeed(preferredHostOrigin);
    }
    addSeed(pool.activeOrigin);
    for (final s in pool.standbyCandidates) {
      addSeed(s);
    }
    for (final s in extraHostOrigins) {
      addSeed(s);
    }
    addSeed(defaultPrimaryMusicBaseUrl);
    addSeed(defaultBackupMusicBaseUrl);
    addSeed(defaultTertiaryMusicBaseUrl);

    MusicRoutingConfig? best;
    for (final hostOrigin in seeds) {
      try {
        final resp = await _client
            .get(
              Uri.parse('$hostOrigin/music/api/v1/client/routing'),
              headers: const <String, String>{'Accept': 'application/json'},
            )
            .timeout(const Duration(seconds: 4));
        if (resp.statusCode >= 200 && resp.statusCode < 300) {
          final decoded = jsonDecode(utf8.decode(resp.bodyBytes));
          if (decoded is Map) {
            final parsed = MusicRoutingConfig.tryParse(
              Map<String, dynamic>.from(decoded),
            );
            if (parsed != null &&
                (best == null || parsed.revision > best.revision)) {
              best = parsed;
              if (hostOrigin == seeds.first) break;
            }
          }
        }
      } on Object {
        // Continue to next reachable seed.
      }
    }
    return best;
  }

  /// 检测目标地址 /healthz 连通性。
  Future<bool> checkHealth([String? overrideBaseUrl]) async {
    final latency = await measureLatencyMs(overrideBaseUrl);
    return latency != null;
  }

  /// 实测 /healthz 节点延迟（毫秒）；连接失败时返回 null。
  Future<int?> measureLatencyMs([String? overrideBaseUrl]) async {
    final target = _normalizeBaseUrl(overrideBaseUrl ?? pool.activeOrigin);
    final uri = Uri.parse('$target/healthz');
    final sw = Stopwatch()..start();
    try {
      final resp = await _client
          .get(uri, headers: const <String, String>{'Accept': 'application/json'})
          .timeout(const Duration(seconds: 8));
      sw.stop();
      if (resp.statusCode >= 200 && resp.statusCode < 300) {
        return sw.elapsedMilliseconds.clamp(1, 99999);
      }
      return null;
    } on Object {
      return null;
    }
  }

  /// 并发探测官方主备节点延迟与可达状态。
  Future<List<ServerNodeStatus>> probeOfficialNodes() async {
    final nodes = pool.officialNodes;
    return Future.wait(
      nodes.map((node) async {
        final sw = Stopwatch()..start();
        try {
          final resp = await _client
              .get(
                Uri.parse('${node.origin}/healthz'),
                headers: const <String, String>{'Accept': 'application/json'},
              )
              .timeout(const Duration(seconds: 5));
          sw.stop();
          final ok = resp.statusCode >= 200 && resp.statusCode < 300;
          return ServerNodeStatus(
            origin: node.origin,
            label: node.label,
            isPrimary: node.isPrimary,
            reachable: ok,
            latencyMs: ok ? sw.elapsedMilliseconds.clamp(1, 99999) : 0,
            statusCode: resp.statusCode,
            error: ok ? '' : 'HTTP ${resp.statusCode}',
          );
        } on Object catch (err) {
          return ServerNodeStatus(
            origin: node.origin,
            label: node.label,
            isPrimary: node.isPrimary,
            reachable: false,
            error: err.toString(),
          );
        }
      }),
    );
  }

  /// 设置当前界面平台及其账号；账号为空时保持该平台的匿名模式。
  void setActiveAccount(MusicSource source, ClientAccountSession? account) {
    _activeSource = source;
    setAccount(source, account);
  }

  /// 更新一个平台的本机账号。
  void setAccount(MusicSource source, ClientAccountSession? account) {
    if (account != null && account.source != source) {
      throw ArgumentError.value(
        account.source,
        'account.source',
        '账号平台与目标平台不一致',
      );
    }
    _accounts[source] = account;
  }

  Map<String, String> get clientAuthorizationHeaders =>
      authorizationHeadersFor(_activeSource);

  ClientAccountSession? _fallbackConnectedAccount() {
    final active = _accounts[_activeSource];
    if (active != null && active.canSwitch) return active;
    for (final account in _accounts.values) {
      if (account != null && account.canSwitch) return account;
    }
    return null;
  }

  Map<String, String> authorizationHeadersFor(MusicSource source) {
    final account = _accounts[source];
    final headers = <String, String>{'X-XiaoQi-Music-Source': source.storageValue};
    if (account != null && account.source == source && account.canSwitch) {
      headers['X-XiaoQi-Music-Account-ID'] = account.accountId;
      headers['X-XiaoQi-Music-Access-Key'] = account.accessKey!.trim();
    } else {
      final fallback = _fallbackConnectedAccount();
      if (fallback != null) {
        headers['X-XiaoQi-Music-Auth-Source'] = fallback.source.storageValue;
        headers['X-XiaoQi-Music-Auth-Account-ID'] = fallback.accountId;
        headers['X-XiaoQi-Music-Auth-Access-Key'] = fallback.accessKey!.trim();
      }
    }
    return headers;
  }

  /// 校验后端客户端授权是否有效。
  Future<ClientAccountSession> validateClientAccount(
    ClientAccountSession account,
  ) async {
    final accountID = account.accountId.trim();
    final accessKey = account.accessKey?.trim() ?? '';
    if (accountID.isEmpty || accessKey.isEmpty) {
      throw const MusicApiException('该账号授权已过期，请重新授权', statusCode: 401);
    }
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/account',
      queryParameters: <String, String>{'source': account.source.storageValue},
      headers: <String, String>{
        'X-XiaoQi-Music-Source': account.source.storageValue,
        'X-XiaoQi-Music-Account-ID': accountID,
        'X-XiaoQi-Music-Access-Key': accessKey,
      },
    );
    final responseAccountID = json['accountId']?.toString().trim() ?? '';
    final responseNickname = json['nickname']?.toString().trim() ?? '';
    final responseAvatarUrl = json['avatarUrl']?.toString().trim() ?? '';
    return account.copyWith(
      accountId: responseAccountID.isEmpty ? accountID : responseAccountID,
      nickname: responseNickname.isEmpty ? account.nickname : responseNickname,
      avatarUrl: responseAvatarUrl.isEmpty
          ? account.avatarUrl
          : responseAvatarUrl,
    );
  }

  /// 创建扫码登录会话（支持 QQ / 网易云 / 酷狗 / 汽水）。
  /// 酷狗可通过 [mode] 指定 `lite`（概念版，默认）或 `standard`（标准版）。
  Future<MusicLoginSession> startLogin(
    MusicSource source, {
    String? mode,
  }) async {
    final query = <String, String>{'source': source.storageValue};
    final trimmedMode = mode?.trim() ?? '';
    if (trimmedMode.isNotEmpty) {
      query['mode'] = trimmedMode;
    }
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/sessions',
      queryParameters: query,
      headers: <String, String>{'X-XiaoQi-Music-Source': source.storageValue},
    );
    return MusicLoginSession.fromJson(json);
  }

  /// 轮询扫码状态。
  Future<MusicLoginSession> pollLogin(
    MusicSource source,
    String sessionId,
  ) async {
    final normalized = sessionId.trim();
    if (normalized.isEmpty) {
      throw const MusicApiException('扫码会话 ID 不能为空');
    }
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/login/sessions/${Uri.encodeComponent(normalized)}',
      queryParameters: <String, String>{'source': source.storageValue},
      headers: <String, String>{'X-XiaoQi-Music-Source': source.storageValue},
    );
    return MusicLoginSession.fromJson(json);
  }

  /// 取消扫码会话。
  Future<void> cancelLogin(MusicSource source, String sessionId) async {
    final normalized = sessionId.trim();
    if (normalized.isEmpty) return;
    await _requestJson(
      httpMethod: 'DELETE',
      path: '/api/client/login/sessions/${Uri.encodeComponent(normalized)}',
      queryParameters: <String, String>{'source': source.storageValue},
      headers: <String, String>{'X-XiaoQi-Music-Source': source.storageValue},
      allowEmpty: true,
    );
  }

  /// 酷我：获取图形验证码。
  Future<KuwoCaptchaInfo> getKuwoCaptcha() async {
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/login/kuwo/captcha',
    );
    return KuwoCaptchaInfo(
      token: json['token']?.toString() ?? '',
      imageUrl: json['imageUrl']?.toString() ?? '',
    );
  }

  /// 酷我：发送短信验证码。
  Future<String> sendKuwoSms({
    required String mobile,
    required String verifyCodeToken,
    required String verifyCode,
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/kuwo/sms',
      body: <String, dynamic>{
        'mobile': mobile.trim(),
        'verifyCodeToken': verifyCodeToken.trim(),
        'verifyCode': verifyCode.trim(),
      },
    );
    return json['tm']?.toString() ?? '';
  }

  /// 酷我：提交短信/密码/Cookie 登录。
  Future<ClientAccountSession> loginKuwo({
    required String mode,
    String mobile = '',
    String smsCode = '',
    String tm = '',
    String username = '',
    String password = '',
    String verifyCodeToken = '',
    String verifyCode = '',
    String cookie = '',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/kuwo/submit',
      body: <String, dynamic>{
        'mode': mode,
        'mobile': mobile.trim(),
        'smsCode': smsCode.trim(),
        'tm': tm.trim(),
        'username': username.trim(),
        'password': password,
        'verifyCodeToken': verifyCodeToken.trim(),
        'verifyCode': verifyCode.trim(),
        'cookie': cookie.trim(),
      },
    );
    return ClientAccountSession(
      source: MusicSource.kuwo,
      accountId: json['accountId']?.toString() ?? '',
      accessKey: json['accessKey']?.toString() ?? '',
      nickname: json['nickname']?.toString() ?? '',
      avatarUrl: json['avatarUrl']?.toString() ?? '',
    );
  }

  /// 咪咕 v5：获取官方风控图形验证码。
  Future<MiguCaptchaInfo> getMiguCaptcha({
    String sessionId = '',
    String mode = 'sms',
    int showType = 0,
  }) async {
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/login/migu/captcha',
      queryParameters: <String, String>{
        if (sessionId.trim().isNotEmpty) 'sessionId': sessionId.trim(),
        'mode': mode,
        'showType': '$showType',
      },
    );
    return MiguCaptchaInfo(
      sessionId: json['sessionId']?.toString() ?? sessionId,
      imageUrl: json['imageUrl']?.toString() ?? '',
      graphType: json['graphType']?.toString() ?? '',
    );
  }

  /// 咪咕 v5：发送短信登录验证码（sourceid=220029）。
  Future<MiguSmsResult> sendMiguSms({
    String sessionId = '',
    required String mobile,
    String captcha = '',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/migu/sms',
      body: <String, dynamic>{
        'sessionId': sessionId.trim(),
        'mobile': mobile.trim(),
        'captcha': captcha.trim(),
      },
    );
    return MiguSmsResult(
      sessionId: json['sessionId']?.toString() ?? sessionId,
      sent: json['sent'] == true,
      message: json['message']?.toString() ?? '短信验证码已发送，请查收',
    );
  }

  /// 咪咕 v5：提交短信 / 账号密码 / Cookie(pacmtoken) 登录。
  Future<ClientAccountSession> loginMigu({
    required String mode,
    String sessionId = '',
    String mobile = '',
    String smsCode = '',
    String username = '',
    String password = '',
    String captcha = '',
    String cookie = '',
    String token = '',
    String userId = '',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/migu/submit',
      body: <String, dynamic>{
        'mode': mode,
        'sessionId': sessionId.trim(),
        'mobile': mobile.trim(),
        'smsCode': smsCode.trim(),
        'username': username.trim(),
        'password': password,
        'captcha': captcha.trim(),
        'cookie': cookie.trim(),
        'token': token.trim(),
        'userId': userId.trim(),
      },
    );
    return ClientAccountSession(
      source: MusicSource.migu,
      accountId: json['accountId']?.toString() ?? '',
      accessKey: json['accessKey']?.toString() ?? '',
      nickname: json['nickname']?.toString() ?? '',
      avatarUrl: json['avatarUrl']?.toString() ?? '',
    );
  }

  /// 酷狗：发送短信登录验证码（纯 Go 官方 /v5/send_mobile_code，支持概念版 lite / 标准版 standard）。
  Future<String> sendKugouSms({
    required String mobile,
    String mode = 'lite',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/kugou/sms',
      body: <String, dynamic>{
        'mobile': mobile.trim(),
        'mode': mode.trim().isEmpty ? 'lite' : mode.trim(),
      },
    );
    return json['message']?.toString() ?? '酷狗短信验证码已发送，请查收';
  }

  /// 酷狗：短信验证码提交登录（纯 Go 官方 /v5/login_by_verifycode，支持概念版 lite / 标准版 standard）。
  Future<ClientAccountSession> loginKugouSms({
    required String mobile,
    required String smsCode,
    String mode = 'lite',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/kugou/submit',
      body: <String, dynamic>{
        'mobile': mobile.trim(),
        'smsCode': smsCode.trim(),
        'mode': mode.trim().isEmpty ? 'lite' : mode.trim(),
      },
    );
    return ClientAccountSession(
      source: MusicSource.kugou,
      accountId: json['accountId']?.toString() ?? '',
      accessKey: json['accessKey']?.toString() ?? '',
      nickname: json['nickname']?.toString() ?? '',
      avatarUrl: json['avatarUrl']?.toString() ?? '',
    );
  }

  /// 网易云：发送短信登录验证码（纯 Go 官方 /api/sms/captcha/sent）。
  Future<String> sendNeteaseSms({
    required String mobile,
    String ctcode = '86',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/netease/sms',
      body: <String, dynamic>{
        'mobile': mobile.trim(),
        'ctcode': ctcode.trim().isEmpty ? '86' : ctcode.trim(),
      },
    );
    return json['message']?.toString() ?? '网易云短信验证码已发送，请查收';
  }

  /// 网易云：短信验证码提交登录（纯 Go 官方 /api/login/cellphone）。
  Future<ClientAccountSession> loginNeteaseSms({
    required String mobile,
    required String smsCode,
    String ctcode = '86',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/netease/submit',
      body: <String, dynamic>{
        'mobile': mobile.trim(),
        'smsCode': smsCode.trim(),
        'ctcode': ctcode.trim().isEmpty ? '86' : ctcode.trim(),
      },
    );
    return ClientAccountSession(
      source: MusicSource.netease,
      accountId: json['accountId']?.toString() ?? '',
      accessKey: json['accessKey']?.toString() ?? '',
      nickname: json['nickname']?.toString() ?? '',
      avatarUrl: json['avatarUrl']?.toString() ?? '',
    );
  }

  /// 六平台通用 Cookie / Token 登录。
  Future<ClientAccountSession> loginWithCookie({
    required MusicSource source,
    required String cookie,
    String accountId = '',
    String token = '',
    String qmKeyst = '',
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/login/cookie',
      body: <String, dynamic>{
        'source': source.storageValue,
        'accountId': accountId.trim(),
        'cookie': cookie.trim(),
        'token': token.trim(),
        'qmKeyst': qmKeyst.trim(),
      },
    );
    return ClientAccountSession(
      source: source,
      accountId: json['accountId']?.toString() ?? '',
      accessKey: json['accessKey']?.toString() ?? '',
      nickname: json['nickname']?.toString() ?? '',
      avatarUrl: json['avatarUrl']?.toString() ?? '',
    );
  }

  /// 查询当前平台是否有新版本。
  Future<AppUpdateInfo> checkAppUpdate({
    required String platform,
    required int buildNumber,
  }) async {
    final json = await _getJson(
      '/api/client/app-update',
      queryParameters: <String, String>{
        'platform': platform,
        'build': '$buildNumber',
      },
    );
    return AppUpdateInfo.fromJson(json);
  }

  /// 把后端返回的相对路径解析为完整地址（智能处理 /music 前缀避免重复拼接，并自动改写已退役/迁移域名）。
  String resolveUrl(String value, {String? originOverride}) {
    final trimmed = value.trim();
    if (trimmed.isEmpty) return '';
    final uri = Uri.tryParse(trimmed);
    if (uri != null && uri.hasScheme) {
      return pool.rewritePreviousOriginUrl(uri.toString());
    }
    final base = Uri.parse(originOverride ?? pool.activeOrigin);
    final basePath = base.path.endsWith('/')
        ? base.path.substring(0, base.path.length - 1)
        : base.path;
    final relativePath = uri == null
        ? (trimmed.startsWith('/') ? trimmed : '/$trimmed')
        : (uri.path.startsWith('/') ? uri.path : '/${uri.path}');
    final fullPath = (basePath.isNotEmpty && relativePath.startsWith(basePath))
        ? relativePath
        : '$basePath$relativePath';
    return base
        .replace(
          path: fullPath,
          query: uri?.hasQuery == true ? uri!.query : null,
          fragment: uri?.hasFragment == true ? uri!.fragment : null,
        )
        .toString();
  }

  /// 搜索歌曲（支持全 5 平台）。
  Future<List<Song>> search(
    String query, {
    required MusicSource source,
    int page = 1,
    int pageSize = 30,
  }) async {
    final json = await _getJson(
      '/api/search',
      queryParameters: <String, String>{
        'source': source.storageValue,
        'q': query,
        'page': '$page',
        'page_size': '$pageSize',
      },
      headers: authorizationHeadersFor(source),
    );
    final items = json['items'];
    if (items is! List) return const <Song>[];
    return items
        .whereType<Map<String, dynamic>>()
        .map(Song.fromJson)
        .toList(growable: false);
  }

  /// 全网五平台聚合搜索（source=all）。
  Future<List<Song>> searchAll(
    String query, {
    int page = 1,
    int pageSize = 24,
  }) async {
    final json = await _getJson(
      '/api/search',
      queryParameters: <String, String>{
        'source': 'all',
        'q': query,
        'page': '$page',
        'page_size': '$pageSize',
      },
    );
    final items = json['items'];
    if (items is! List) return const <Song>[];
    return items
        .whereType<Map<String, dynamic>>()
        .map(Song.fromJson)
        .toList(growable: false);
  }

  /// 查询当前个人账号登录状态。
  Future<MemberProfile?> memberMe() async {
    if (_memberToken.isEmpty) return null;
    final data = await _getV1Data('/api/v1/auth/me');
    if (data is Map<String, dynamic> && data['loggedIn'] == true) {
      final raw = data['member'];
      if (raw is Map<String, dynamic>) {
        return MemberProfile.fromJson(raw);
      }
    }
    return null;
  }

  /// 个人账号登录。
  Future<MemberAuthResult> memberLogin({
    required String username,
    required String password,
  }) async {
    final data = await _postV1Data(
      '/api/v1/auth/login',
      body: <String, dynamic>{
        'username': username.trim(),
        'password': password,
      },
    );
    return _parseMemberAuthResult(data);
  }

  /// 个人账号注册。
  Future<MemberAuthResult> memberRegister({
    required String username,
    required String password,
    String nickname = '',
    String email = '',
  }) async {
    final data = await _postV1Data(
      '/api/v1/auth/register',
      body: <String, dynamic>{
        'username': username.trim(),
        'password': password,
        'nickname': nickname.trim(),
        'email': email.trim(),
      },
    );
    return _parseMemberAuthResult(data);
  }

  /// 个人账号退出登录。
  Future<void> memberLogout() async {
    try {
      await _postV1Data('/api/v1/auth/logout', body: const <String, dynamic>{});
    } on Object {
      // Ignore network failure during logout cleanup.
    } finally {
      _memberToken = '';
    }
  }

  /// 修改个人资料（昵称、邮箱）。
  Future<MemberProfile> memberUpdateProfile({
    required String nickname,
    String email = '',
  }) async {
    final data = await _patchV1Data(
      '/api/v1/auth/profile',
      body: <String, dynamic>{
        'nickname': nickname.trim(),
        'email': email.trim(),
      },
    );
    if (data is Map<String, dynamic>) {
      final raw = data['member'];
      if (raw is Map<String, dynamic>) {
        return MemberProfile.fromJson(raw);
      }
    }
    throw const MusicApiException('服务端未返回更新后的个人资料');
  }

  /// 修改个人密码。
  Future<void> memberChangePassword({
    required String oldPassword,
    required String newPassword,
  }) async {
    await _postV1Data(
      '/api/v1/auth/password',
      body: <String, dynamic>{
        'oldPassword': oldPassword,
        'newPassword': newPassword,
      },
    );
  }

  MemberAuthResult _parseMemberAuthResult(Object? data) {
    if (data is Map<String, dynamic>) {
      final rawMember = data['member'];
      final token = data['token']?.toString().trim() ?? '';
      if (rawMember is Map<String, dynamic> && token.isNotEmpty) {
        final member = MemberProfile.fromJson(rawMember);
        _memberToken = token;
        return MemberAuthResult(member: member, token: token);
      }
    }
    throw const MusicApiException('个人账号认证返回数据异常');
  }

  /// 拉取实时热搜关键词。
  Future<List<String>> fetchHotKeywords({String source = 'tx'}) async {
    try {
      final data = await _getV1Data(
        '/api/v1/discover/hot',
        queryParameters: <String, String>{'source': source},
      );
      if (data is List) {
        return data
            .map((e) => e is Map ? (e['word'] ?? e['k'] ?? '').toString() : e.toString())
            .map((s) => s.trim())
            .where((s) => s.isNotEmpty)
            .toList(growable: false);
      }
    } on Object {
      // Ignore discover failures cleanly.
    }
    return const <String>[];
  }

  /// 拉取发现页官方排行榜列表（默认 all 汇总五平台抖音/新歌/热歌/飙升榜）。
  Future<List<DiscoverLeaderboard>> fetchLeaderboards({
    String source = 'all',
  }) async {
    try {
      final data = await _getV1Data(
        '/api/v1/discover/leaderboards',
        queryParameters: <String, String>{'source': source},
      );
      if (data is List) {
        return data
            .whereType<Map<String, dynamic>>()
            .map(DiscoverLeaderboard.fromJson)
            .toList(growable: false);
      }
    } on Object {
      // Ignore discover failures cleanly.
    }
    return const <DiscoverLeaderboard>[];
  }

  /// 拉取排行榜曲目列表。
  Future<List<Song>> fetchLeaderboardTracks(
    String source,
    String bangId, {
    int page = 1,
  }) async {
    final data = await _getV1Data(
      '/api/v1/discover/leaderboards/${Uri.encodeComponent(source)}/${Uri.encodeComponent(bangId)}',
      queryParameters: <String, String>{'page': '$page'},
    );
    if (data is Map<String, dynamic>) {
      final raw = data['items'] ?? data['tracks'];
      if (raw is List) {
        return raw
            .whereType<Map<String, dynamic>>()
            .map(Song.fromJson)
            .toList(growable: false);
      }
    }
    return const <Song>[];
  }

  /// 拉取跨平台精选歌单广场（支持 6 平台与网易云场景分类标签）。
  Future<List<DiscoverSongList>> fetchSongLists({
    String source = 'all',
    String tagId = '',
    int page = 1,
  }) async {
    try {
      final data = await _getV1Data(
        '/api/v1/discover/songlists',
        queryParameters: <String, String>{
          'source': source,
          'page': '$page',
          if (tagId.trim().isNotEmpty && tagId.trim() != '全部')
            'tagId': tagId.trim(),
        },
      );
      if (data is List) {
        return data
            .whereType<Map<String, dynamic>>()
            .map(DiscoverSongList.fromJson)
            .toList(growable: false);
      }
    } on Object {
      // Ignore discover failures cleanly.
    }
    return const <DiscoverSongList>[];
  }

  /// 拉取单个精选歌单曲目列表。
  Future<List<Song>> fetchSongListTracks(
    String source,
    String listId, {
    int page = 1,
  }) async {
    final data = await _getV1Data(
      '/api/v1/discover/songlists/${Uri.encodeComponent(source)}/${Uri.encodeComponent(listId)}',
      queryParameters: <String, String>{'page': '$page'},
    );
    if (data is Map<String, dynamic>) {
      final raw = data['tracks'] ?? data['items'];
      if (raw is List) {
        return raw
            .whereType<Map<String, dynamic>>()
            .map(Song.fromJson)
            .toList(growable: false);
      }
    }
    return const <Song>[];
  }

  Map<String, String> _v1Headers() {
    final headers = <String, String>{'X-Music-Guest-ID': 'flutter-client'};
    if (_memberToken.isNotEmpty) {
      headers['X-Music-Token'] = _memberToken;
    }
    if (_passcode.isNotEmpty) {
      headers['X-Music-Passcode'] = _passcode;
    }
    return headers;
  }

  Future<Object?> _getV1Data(
    String path, {
    Map<String, String>? queryParameters,
  }) async {
    final json = await _requestJson(
      httpMethod: 'GET',
      path: path,
      queryParameters: queryParameters,
      headers: _v1Headers(),
    );
    if (json['code'] != null && json['code'] != 0) {
      throw MusicApiException(json['message']?.toString() ?? '请求失败');
    }
    return json['data'];
  }

  Future<Object?> _postV1Data(
    String path, {
    Map<String, dynamic>? body,
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: path,
      headers: _v1Headers(),
      body: body,
    );
    if (json['code'] != null && json['code'] != 0) {
      throw MusicApiException(json['message']?.toString() ?? '请求失败');
    }
    return json['data'];
  }

  Future<Object?> _patchV1Data(
    String path, {
    Map<String, dynamic>? body,
  }) async {
    final json = await _requestJson(
      httpMethod: 'PATCH',
      path: path,
      headers: _v1Headers(),
      body: body,
    );
    if (json['code'] != null && json['code'] != 0) {
      throw MusicApiException(json['message']?.toString() ?? '请求失败');
    }
    return json['data'];
  }

  /// 批量查询歌曲详情。
  Future<List<Song>> tracks(MusicSource source, Iterable<int> songIds) async {
    final ids = songIds.where((id) => id > 0).toSet().toList(growable: false);
    if (ids.isEmpty) return const <Song>[];
    final json = await _getJson(
      '/api/tracks',
      queryParameters: <String, String>{
        'source': source.storageValue,
        'ids': ids.join(','),
      },
      headers: authorizationHeadersFor(source),
    );
    final items = json['items'];
    if (items is! List) return const <Song>[];
    return items
        .whereType<Map<String, dynamic>>()
        .map(Song.fromJson)
        .toList(growable: false);
  }

  /// 读取五平台账号的远程歌单列表。
  Future<List<RemotePlaylistSnapshot>> remotePlaylists(
    ClientAccountSession account,
  ) async {
    final accessKey = account.accessKey?.trim() ?? '';
    if (!account.canSwitch || accessKey.isEmpty) {
      throw MusicApiException(
        '请先授权${account.source.label}账号',
        statusCode: 401,
      );
    }
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/playlists',
      queryParameters: <String, String>{'source': account.source.storageValue},
      headers: <String, String>{
        'X-XiaoQi-Music-Source': account.source.storageValue,
        'X-XiaoQi-Music-Account-ID': account.accountId,
        'X-XiaoQi-Music-Access-Key': accessKey,
      },
    );
    final items = json['playlists'];
    if (items is! List) return const <RemotePlaylistSnapshot>[];
    final playlists = <RemotePlaylistSnapshot>[];
    for (final item in items) {
      if (item is! Map<String, dynamic>) continue;
      final id = item['id']?.toString().trim() ?? '';
      if (id.isEmpty) continue;
      final rawSongIds = item['songIds'];
      final songIds = rawSongIds is List
          ? rawSongIds
                .map((value) => int.tryParse(value.toString()) ?? 0)
                .where((value) => value > 0)
                .toList(growable: false)
          : const <int>[];
      playlists.add(
        RemotePlaylistSnapshot(
          id: id,
          source: MusicSourceDetails.fromStorage(item['source']?.toString()),
          name: item['name']?.toString().trim() ?? '',
          coverUrl: item['coverUrl']?.toString().trim() ?? '',
          songCount: int.tryParse(item['songCount']?.toString() ?? '') ?? 0,
          trackIds: songIds,
        ),
      );
    }
    return playlists;
  }

  /// 读取单个远程歌单内的曲目列表（用于酷我 / 酷狗 / 咪咕个人歌单）。
  Future<List<Song>> remotePlaylistTracks(
    ClientAccountSession account,
    String playlistId,
  ) async {
    final accessKey = account.accessKey?.trim() ?? '';
    final json = await _requestJson(
      httpMethod: 'GET',
      path: '/api/client/playlists/${Uri.encodeComponent(playlistId)}/tracks',
      queryParameters: <String, String>{'source': account.source.storageValue},
      headers: <String, String>{
        'X-XiaoQi-Music-Source': account.source.storageValue,
        'X-XiaoQi-Music-Account-ID': account.accountId,
        'X-XiaoQi-Music-Access-Key': accessKey,
      },
    );
    final items = json['items'];
    if (items is! List) return const <Song>[];
    return items
        .whereType<Map<String, dynamic>>()
        .map(Song.fromJson)
        .toList(growable: false);
  }

  /// 通过公开歌单链接 / 数字 ID / 酷狗码一键解析导入歌单。
  Future<LinkImportedPlaylist> importPlaylistLink({
    String source = '',
    required String input,
  }) async {
    final json = await _requestJson(
      httpMethod: 'POST',
      path: '/api/client/playlists/import-link',
      body: <String, dynamic>{'source': source, 'input': input.trim()},
    );
    final items = json['items'];
    final songs = items is List
        ? items
              .whereType<Map<String, dynamic>>()
              .map(Song.fromJson)
              .toList(growable: false)
        : const <Song>[];
    return LinkImportedPlaylist(
      source: MusicSourceDetails.fromStorage(json['source']?.toString()),
      name: json['name']?.toString().trim() ?? '导入歌单',
      songs: songs,
    );
  }

  /// 查询歌曲播放地址（附带 name/artist/mid 支持服务端多源与跨平台无损补救）。
  Future<PlaybackResult> playback(
    Song song, {
    String quality = 'flac',
    bool allowFallback = true,
  }) async {
    final result = await _requestJsonWithOrigin(
      httpMethod: 'GET',
      path: '/api/playback',
      queryParameters: <String, String>{
        'source': song.source.storageValue,
        'song_id': song.trackId,
        if (song.mid.trim().isNotEmpty) 'mid': song.mid,
        if (song.name.trim().isNotEmpty) 'name': song.name,
        if (song.artists.isNotEmpty) 'artist': song.artistText,
        'quality': quality,
        'allow_fallback': '$allowFallback',
      },
      headers: <String, String>{
        ...?authorizationHeadersFor(song.source),
        'X-Client-Platform': AppPlatform.current.name.toLowerCase(),
      },
    );
    final parsed = PlaybackResult.fromJson(result.json);
    final origin = result.origin;
    final resolvedUrl =
        parsed.url.isNotEmpty && !parsed.url.startsWith('http')
        ? resolveUrl(parsed.url, originOverride: origin)
        : parsed.url;
    final resolvedProxy =
        parsed.proxyUrl.isNotEmpty && !parsed.proxyUrl.startsWith('http')
        ? resolveUrl(parsed.proxyUrl, originOverride: origin)
        : parsed.proxyUrl;
    final resolvedDirect =
        parsed.directUrl.isNotEmpty && !parsed.directUrl.startsWith('http')
        ? resolveUrl(parsed.directUrl, originOverride: origin)
        : parsed.directUrl;
    return parsed.copyWith(
      url: resolvedUrl,
      proxyUrl: resolvedProxy,
      directUrl: resolvedDirect,
    );
  }

  /// 查询歌曲歌词、翻译和罗马音（同时透传歌名与歌手，便于后端在原平台无歌词时跨源兜底）。
  Future<LyricData> lyrics(Song song) async {
    final json = await _getJson(
      '/api/lyrics',
      queryParameters: <String, String>{
        'source': song.source.storageValue,
        'song_id': song.trackId,
        'mid': song.mid,
        if (song.name.trim().isNotEmpty) 'name': song.name.trim(),
        if (song.artistText.trim().isNotEmpty) 'artist': song.artistText.trim(),
      },
      headers: <String, String>{
        ...?authorizationHeadersFor(song.source),
        'X-Client-Platform': AppPlatform.current.name.toLowerCase(),
      },
    );
    return LyricData.fromJson(json);
  }

  /// 查询歌曲关联 MV 的元数据和播放地址。
  Future<MvData> mv(Song song) async {
    final json = await _getJson(
      '/api/mv',
      queryParameters: <String, String>{
        'source': song.source.storageValue,
        'song_id': song.trackId,
        if (song.mvVid.trim().isNotEmpty) 'vid': song.mvVid,
      },
      headers: <String, String>{
        ...?authorizationHeadersFor(song.source),
        'X-Client-Platform': AppPlatform.current.name.toLowerCase(),
      },
    );
    return MvData.fromJson(json);
  }

  Future<Map<String, dynamic>> _getJson(
    String path, {
    Map<String, String>? queryParameters,
    Map<String, String>? headers,
  }) => _requestJson(
    httpMethod: 'GET',
    path: path,
    queryParameters: queryParameters,
    headers: headers,
  );

  Future<Map<String, dynamic>> _requestJson({
    required String httpMethod,
    required String path,
    Map<String, String>? queryParameters,
    Map<String, String>? headers,
    Map<String, dynamic>? body,
    bool allowEmpty = false,
  }) async {
    final res = await _requestJsonWithOrigin(
      httpMethod: httpMethod,
      path: path,
      queryParameters: queryParameters,
      headers: headers,
      body: body,
      allowEmpty: allowEmpty,
    );
    return res.json;
  }

  Future<({Map<String, dynamic> json, String origin})> _requestJsonWithOrigin({
    required String httpMethod,
    required String path,
    Map<String, String>? queryParameters,
    Map<String, String>? headers,
    Map<String, dynamic>? body,
    bool allowEmpty = false,
  }) async {
    final requestHeaders = <String, String>{
      'Accept': 'application/json',
      ...clientAuthorizationHeaders,
    };
    if (_memberToken.isNotEmpty) {
      requestHeaders['X-Music-Token'] = _memberToken;
    }
    if (_passcode.isNotEmpty) {
      requestHeaders['X-Music-Passcode'] = _passcode;
    }
    if (body != null) {
      requestHeaders['Content-Type'] = 'application/json; charset=utf-8';
    }
    if (headers != null) {
      if (headers.containsKey('X-XiaoQi-Music-Source')) {
        requestHeaders.remove('X-XiaoQi-Music-Account-ID');
        requestHeaders.remove('X-XiaoQi-Music-Access-Key');
        requestHeaders.remove('X-XiaoQi-Music-Auth-Source');
        requestHeaders.remove('X-XiaoQi-Music-Auth-Account-ID');
        requestHeaders.remove('X-XiaoQi-Music-Auth-Access-Key');
      }
      requestHeaders.addAll(headers);
    }
    final encodedBody = body == null ? null : jsonEncode(body);

    final executed = await _executeWithRouting(
      httpMethod: httpMethod,
      path: path,
      queryParameters: queryParameters,
      headers: requestHeaders,
      encodedBody: encodedBody,
      timeout: const Duration(seconds: 35),
    );
    final response = executed.response;

    Map<String, dynamic>? parsedBody;
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      if (decoded is Map<String, dynamic>) {
        parsedBody = decoded;
      }
    } on FormatException {
      parsedBody = null;
    }

    if (response.statusCode < 200 || response.statusCode >= 300) {
      final error = parsedBody?['error'];
      final message = error is Map<String, dynamic>
          ? error['message']?.toString()
          : parsedBody?['message']?.toString();
      throw MusicApiException(
        message?.isNotEmpty == true
            ? message!
            : '请求失败（HTTP ${response.statusCode}）',
        statusCode: response.statusCode,
        details: parsedBody,
      );
    }
    if (allowEmpty && response.bodyBytes.isEmpty) {
      return (json: <String, dynamic>{}, origin: executed.origin);
    }
    if (parsedBody == null) {
      throw const MusicApiException('后端返回了无法解析的数据');
    }
    return (json: parsedBody, origin: executed.origin);
  }

  void _resetOwnedHttpClient() {
    if (!_ownsClient) return;
    final old = _client;
    _client = http.Client();
    try {
      old.close();
    } on Object {
      // Ignore close errors on stale socket pools.
    }
  }

  Future<http.Response> _dispatchRequest(
    http.Client client,
    Uri uri, {
    required String httpMethod,
    required Map<String, String> headers,
    String? encodedBody,
    required Duration timeout,
  }) {
    final future = switch (httpMethod) {
      'POST' => client.post(uri, headers: headers, body: encodedBody),
      'PATCH' => client.patch(uri, headers: headers, body: encodedBody),
      'DELETE' => client.delete(uri, headers: headers),
      _ => client.get(uri, headers: headers),
    };
    return future.timeout(timeout);
  }

  Future<http.Response> _sendHttpRequest(
    String targetOrigin, {
    required String httpMethod,
    required String path,
    Map<String, String>? queryParameters,
    required Map<String, String> headers,
    String? encodedBody,
    required Duration timeout,
  }) async {
    final base = Uri.parse(targetOrigin);
    final basePath = base.path.endsWith('/')
        ? base.path.substring(0, base.path.length - 1)
        : base.path;
    final uri = base.replace(
      path: '$basePath$path',
      queryParameters: queryParameters,
    );
    try {
      return await _dispatchRequest(
        _client,
        uri,
        httpMethod: httpMethod,
        headers: headers,
        encodedBody: encodedBody,
        timeout: timeout,
      );
    } on TimeoutException {
      rethrow;
    } on Object {
      // Under screen-off / VPN / mobile network handover, Dart's pooled TCP
      // sockets can go stale and immediately fail. Recover once with a brand-new
      // unpooled socket (Connection: close) and recycle the shared pool.
      if (!_ownsClient) rethrow;
      _resetOwnedHttpClient();
      final freshClient = http.Client();
      try {
        final freshHeaders = <String, String>{
          ...headers,
          'Connection': 'close',
        };
        return await _dispatchRequest(
          freshClient,
          uri,
          httpMethod: httpMethod,
          headers: freshHeaders,
          encodedBody: encodedBody,
          timeout: timeout,
        );
      } finally {
        freshClient.close();
      }
    }
  }

  MusicApiException _wrapTransportError(Object error, String targetOrigin) {
    if (error is MusicApiException) return error;
    if (error is TimeoutException) {
      return const MusicApiException('请求超时，请检查后端服务和网络连接');
    }
    if (error is http.ClientException) {
      return MusicApiException('无法连接后端服务：$targetOrigin');
    }
    return MusicApiException('无法连接后端服务：$targetOrigin');
  }

  Future<({http.Response response, String origin})> _executeWithRouting({
    required String httpMethod,
    required String path,
    Map<String, String>? queryParameters,
    required Map<String, String> headers,
    String? encodedBody,
    required Duration timeout,
  }) async {
    final firstOrigin = pool.activeOrigin;
    final standby = pool.standbyOrigin;

    if (httpMethod == 'GET' &&
        pool.routingMode == OriginRoutingMode.dualAccelerate &&
        standby != null) {
      return _executeHedgedGet(
        firstOrigin,
        standby,
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        timeout: timeout,
      );
    }

    try {
      final response = await _sendHttpRequest(
        firstOrigin,
        httpMethod: httpMethod,
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        encodedBody: encodedBody,
        timeout: timeout,
      );
      if (OriginPool.isFailoverStatusCode(response.statusCode) &&
          standby != null) {
        final candidates = pool.standbyCandidates;
        pool.markFailure(firstOrigin);
        http.Response lastResp = response;
        String lastOrigin = firstOrigin;
        Object? lastErr;
        for (final candidate in candidates) {
          try {
            final fallbackResp = await _sendHttpRequest(
              candidate,
              httpMethod: httpMethod,
              path: path,
              queryParameters: queryParameters,
              headers: headers,
              encodedBody: encodedBody,
              timeout: timeout,
            );
            if (!OriginPool.isFailoverStatusCode(fallbackResp.statusCode)) {
              pool.markSuccess(candidate);
              onFailoverToStandby?.call(candidate);
              return (response: fallbackResp, origin: candidate);
            }
            pool.markFailure(candidate);
            lastResp = fallbackResp;
            lastOrigin = candidate;
          } on Object catch (err) {
            pool.markFailure(candidate);
            lastErr = err;
          }
        }
        if (lastErr != null && lastOrigin == firstOrigin) {
          throw _wrapTransportError(lastErr, standby);
        }
        return (response: lastResp, origin: lastOrigin);
      }
      pool.markSuccess(firstOrigin);
      _maybeSchedulePrimaryProbe();
      return (response: response, origin: firstOrigin);
    } on TimeoutException catch (err) {
      if (standby == null) {
        throw _wrapTransportError(err, firstOrigin);
      }
      final candidates = pool.standbyCandidates;
      pool.markFailure(firstOrigin);
      return _fallbackAcrossStandbys(
        candidates,
        httpMethod: httpMethod,
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        encodedBody: encodedBody,
        timeout: timeout,
      );
    } on http.ClientException catch (err) {
      if (standby == null) {
        throw _wrapTransportError(err, firstOrigin);
      }
      final candidates = pool.standbyCandidates;
      pool.markFailure(firstOrigin);
      return _fallbackAcrossStandbys(
        candidates,
        httpMethod: httpMethod,
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        encodedBody: encodedBody,
        timeout: timeout,
      );
    } on Object {
      if (standby == null) rethrow;
      final candidates = pool.standbyCandidates;
      pool.markFailure(firstOrigin);
      return _fallbackAcrossStandbys(
        candidates,
        httpMethod: httpMethod,
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        encodedBody: encodedBody,
        timeout: timeout,
      );
    }
  }

  Future<({http.Response response, String origin})> _fallbackAcrossStandbys(
    List<String> candidates, {
    required String httpMethod,
    required String path,
    Map<String, String>? queryParameters,
    required Map<String, String> headers,
    String? encodedBody,
    required Duration timeout,
  }) async {
    final tried = <String>{};
    Object? lastErr;
    String lastOrigin = candidates.isNotEmpty ? candidates.first : pool.activeOrigin;
    for (final candidate in candidates) {
      if (!tried.add(candidate)) continue;
      lastOrigin = candidate;
      try {
        final fallbackResp = await _sendHttpRequest(
          candidate,
          httpMethod: httpMethod,
          path: path,
          queryParameters: queryParameters,
          headers: headers,
          encodedBody: encodedBody,
          timeout: timeout,
        );
        if (!OriginPool.isFailoverStatusCode(fallbackResp.statusCode)) {
          pool.markSuccess(candidate);
          onFailoverToStandby?.call(candidate);
          return (response: fallbackResp, origin: candidate);
        }
        pool.markFailure(candidate);
        if (tried.length >= candidates.length) {
          return (response: fallbackResp, origin: candidate);
        }
      } on Object catch (err) {
        pool.markFailure(candidate);
        lastErr = err;
      }
    }
    throw _wrapTransportError(
      lastErr ?? const MusicApiException('所有节点均不可达'),
      lastOrigin,
    );
  }

  Future<({http.Response response, String origin})> _executeHedgedGet(
    String primaryAttempt,
    String backupAttempt, {
    required String path,
    Map<String, String>? queryParameters,
    required Map<String, String> headers,
    required Duration timeout,
  }) async {
    final completer =
        Completer<({http.Response response, String origin})>();
    Object? primaryError;
    Object? backupError;
    bool primaryDone = false;
    bool backupLaunched = false;
    bool backupDone = false;
    Timer? hedgeTimer;

    void finishIfBothFailed() {
      if (completer.isCompleted) return;
      if (primaryDone && backupLaunched && backupDone) {
        completer.completeError(
          backupError ??
              primaryError ??
              const MusicApiException('所有节点均连接失败'),
        );
      }
    }

    void launchBackup() {
      if (backupLaunched || completer.isCompleted) return;
      backupLaunched = true;
      _sendHttpRequest(
        backupAttempt,
        httpMethod: 'GET',
        path: path,
        queryParameters: queryParameters,
        headers: headers,
        encodedBody: null,
        timeout: timeout,
      ).then(
        (resp) {
          backupDone = true;
          if (completer.isCompleted) return;
          if (OriginPool.isFailoverStatusCode(resp.statusCode)) {
            pool.markFailure(backupAttempt);
            backupError = MusicApiException(
              '备用节点网关异常（HTTP ${resp.statusCode}）',
              statusCode: resp.statusCode,
            );
            finishIfBothFailed();
            return;
          }
          hedgeTimer?.cancel();
          pool.markSuccess(backupAttempt);
          completer.complete((response: resp, origin: backupAttempt));
        },
        onError: (Object err) {
          backupDone = true;
          if (completer.isCompleted) return;
          pool.markFailure(backupAttempt);
          backupError = _wrapTransportError(err, backupAttempt);
          finishIfBothFailed();
        },
      );
    }

    hedgeTimer = Timer(pool.hedgeDelay, launchBackup);

    _sendHttpRequest(
      primaryAttempt,
      httpMethod: 'GET',
      path: path,
      queryParameters: queryParameters,
      headers: headers,
      encodedBody: null,
      timeout: timeout,
    ).then(
      (resp) {
        primaryDone = true;
        if (completer.isCompleted) return;
        if (OriginPool.isFailoverStatusCode(resp.statusCode)) {
          pool.markFailure(primaryAttempt);
          primaryError = MusicApiException(
            '主节点网关异常（HTTP ${resp.statusCode}）',
            statusCode: resp.statusCode,
          );
          hedgeTimer?.cancel();
          launchBackup();
          finishIfBothFailed();
          return;
        }
        hedgeTimer?.cancel();
        pool.markSuccess(primaryAttempt);
        _maybeSchedulePrimaryProbe();
        completer.complete((response: resp, origin: primaryAttempt));
      },
      onError: (Object err) {
        primaryDone = true;
        if (completer.isCompleted) return;
        pool.markFailure(primaryAttempt);
        primaryError = _wrapTransportError(err, primaryAttempt);
        hedgeTimer?.cancel();
        launchBackup();
        finishIfBothFailed();
      },
    );

    return completer.future.whenComplete(() => hedgeTimer?.cancel());
  }

  void _maybeSchedulePrimaryProbe() {
    if (!pool.shouldProbePrimaryNow()) return;
    unawaited(pool.runPrimaryRecoveryProbe(_probeOriginReachable));
  }

  Future<bool> _probeOriginReachable(String targetOrigin) async {
    try {
      final resp = await _client
          .get(
            Uri.parse('$targetOrigin/healthz'),
            headers: const <String, String>{'Accept': 'application/json'},
          )
          .timeout(const Duration(seconds: 4));
      return resp.statusCode >= 200 && resp.statusCode < 300;
    } on Object {
      return false;
    }
  }

  void close() {
    if (_ownsClient) _client.close();
  }
}

/// 后端音乐服务调用失败。
class MusicApiException implements Exception {
  const MusicApiException(this.message, {this.statusCode, this.details});

  final String message;
  final int? statusCode;
  final Map<String, dynamic>? details;

  bool get needCaptcha => details?['needCaptcha'] == true;
  String get captchaSessionId => details?['sessionId']?.toString() ?? '';
  String get captchaImageUrl => details?['captchaImageUrl']?.toString() ?? '';

  @override
  String toString() => message;
}
