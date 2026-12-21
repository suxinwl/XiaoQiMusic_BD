import 'dart:convert';

import 'package:http/http.dart' as http;

/// 本地后台管理 API 异常。
class LocalAdminApiException implements Exception {
  const LocalAdminApiException(this.message, {this.statusCode = 0, this.data});

  final String message;
  final int statusCode;
  final dynamic data;

  @override
  String toString() => message;
}

/// 强类型的本地后台管理 REST 客户端（直连 127.0.0.1:<port>/admin/xiaoqimusic/* 并自动附带运行期令牌）。
class LocalAdminApi {
  LocalAdminApi({
    required this.adminBaseUrlProvider,
    required this.adminTokenProvider,
    required this.publicBaseUrlProvider,
    http.Client? client,
  }) : _client = client ?? http.Client(),
       _ownsClient = client == null;

  final String Function() adminBaseUrlProvider;
  final String Function() adminTokenProvider;
  final String Function() publicBaseUrlProvider;
  final http.Client _client;
  final bool _ownsClient;

  String get adminBaseUrl => adminBaseUrlProvider().replaceAll(RegExp(r'/+$'), '');
  String get publicBaseUrl => publicBaseUrlProvider().replaceAll(RegExp(r'/+$'), '');

  String resolvePublicUrl(String raw) {
    final t = raw.trim();
    if (t.isEmpty) return '';
    if (t.startsWith('http://') || t.startsWith('https://') || t.startsWith('data:')) {
      return t;
    }
    final uri = Uri.tryParse(publicBaseUrl);
    if (uri == null || uri.host.isEmpty) return t;
    final origin = '${uri.scheme}://${uri.host}${uri.hasPort ? ':${uri.port}' : ''}';
    if (t.startsWith('/')) return '$origin$t';
    return '$publicBaseUrl/$t';
  }

  Future<dynamic> _request(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    Duration timeout = const Duration(seconds: 25),
  }) async {
    final base = adminBaseUrl;
    if (base.isEmpty) {
      throw const LocalAdminApiException('本地核心引擎尚未就绪');
    }
    final rawUri = Uri.parse('$base$path');
    final uri = query == null || query.isEmpty
        ? rawUri
        : rawUri.replace(
            queryParameters: <String, String>{
              ...rawUri.queryParameters,
              ...query,
            },
          );
    final headers = <String, String>{
      'X-Local-Admin-Token': adminTokenProvider(),
      'Accept': 'application/json',
    };
    String? encodedBody;
    if (body != null) {
      headers['Content-Type'] = 'application/json; charset=utf-8';
      encodedBody = jsonEncode(body);
    }

    final req = http.Request(method.toUpperCase(), uri)..headers.addAll(headers);
    if (encodedBody != null) {
      req.body = encodedBody;
    }

    http.StreamedResponse streamed;
    try {
      streamed = await _client.send(req).timeout(timeout);
    } on Object catch (e) {
      throw LocalAdminApiException('请求本地核心失败：$e');
    }
    final resp = await http.Response.fromStream(streamed);
    Map<String, dynamic>? envelope;
    try {
      final decoded = jsonDecode(resp.body);
      if (decoded is Map) {
        envelope = Map<String, dynamic>.from(decoded);
      }
    } on Object {
      // Non-JSON error body
    }

    if (envelope == null) {
      if (resp.statusCode >= 200 && resp.statusCode < 300) {
        return resp.body;
      }
      throw LocalAdminApiException(
        'HTTP ${resp.statusCode}: ${resp.body}',
        statusCode: resp.statusCode,
      );
    }

    final code = int.tryParse(envelope['code']?.toString() ?? '') ?? 0;
    if (resp.statusCode < 200 || resp.statusCode >= 300 || code != 0) {
      throw LocalAdminApiException(
        envelope['message']?.toString().trim().isNotEmpty == true
            ? envelope['message'].toString().trim()
            : 'HTTP ${resp.statusCode}',
        statusCode: resp.statusCode,
        data: envelope['data'],
      );
    }
    return envelope['data'];
  }

  Map<String, dynamic> _asMap(dynamic data) {
    if (data is Map) return Map<String, dynamic>.from(data);
    return <String, dynamic>{};
  }

  List<Map<String, dynamic>> _asMapList(dynamic data) {
    if (data is! List) return <Map<String, dynamic>>[];
    return data
        .whereType<Map>()
        .map((e) => Map<String, dynamic>.from(e))
        .toList();
  }

  // --- Overview & Local Status ---
  Future<Map<String, dynamic>> getOverview() async =>
      _asMap(await _request('GET', '/overview'));

  Future<Map<String, dynamic>> getLocalStatus() async =>
      _asMap(await _request('GET', '/local/status'));

  Future<Map<String, dynamic>> getLanShareStatus() async =>
      _asMap(await _request('GET', '/local/lan-share'));

  Future<Map<String, dynamic>> setLanShare({
    required bool enabled,
    int port = 5321,
  }) async => _asMap(
    await _request(
      'POST',
      '/local/lan-share',
      body: <String, dynamic>{'enabled': enabled, 'port': port},
    ),
  );

  // --- Settings & Proxies ---
  Future<Map<String, dynamic>> getSettings() async =>
      _asMap(await _request('GET', '/settings'));

  Future<Map<String, dynamic>> saveSettings(
    Map<String, dynamic> settings, {
    String? newPasscode,
    bool clearPasscode = false,
  }) async {
    final payload = Map<String, dynamic>.from(settings);
    if (newPasscode != null && newPasscode.trim().isNotEmpty) {
      payload['newPasscode'] = newPasscode.trim();
    }
    if (clearPasscode) {
      payload['clearPasscode'] = true;
    }
    return _asMap(await _request('PUT', '/settings', body: payload));
  }

  Future<Map<String, dynamic>> testProxy(
    String category, {
    String testUrl = 'https://u6.y.qq.com',
  }) async => _asMap(
    await _request(
      'POST',
      '/settings/test-proxy',
      body: <String, dynamic>{'category': category, 'testUrl': testUrl},
    ),
  );

  // --- Tier 1: Six-Platform Accounts ---
  Future<List<Map<String, dynamic>>> listAccounts({String source = ''}) async =>
      _asMapList(
        await _request(
          'GET',
          '/accounts',
          query: source.isNotEmpty ? <String, String>{'source': source} : null,
        ),
      );

  Future<Map<String, dynamic>> upsertAccount(Map<String, dynamic> body) async =>
      _asMap(await _request('POST', '/accounts', body: body));

  Future<Map<String, dynamic>> toggleAccountPool(
    int id,
    bool poolEnabled,
  ) async => _asMap(
    await _request(
      'PATCH',
      '/accounts/$id/pool',
      body: <String, dynamic>{'poolEnabled': poolEnabled},
    ),
  );

  Future<Map<String, dynamic>> refreshAccount(int id) async =>
      _asMap(await _request('POST', '/accounts/$id/refresh'));

  Future<List<Map<String, dynamic>>> checkAllAccounts() async => _asMapList(
    await _request(
      'POST',
      '/accounts/check-all',
      timeout: const Duration(seconds: 60),
    ),
  );

  Future<Map<String, dynamic>> shareAccountVip(
    int id, {
    bool forceCreate = false,
  }) async => _asMap(
    await _request(
      'POST',
      '/accounts/$id/share-vip',
      body: <String, dynamic>{'forceCreate': forceCreate},
    ),
  );

  Future<Map<String, dynamic>> claimKugouDailyVip(int id) async =>
      _asMap(await _request('POST', '/accounts/$id/kugou-daily-vip'));

  Future<void> deleteAccount(int id) async {
    await _request('DELETE', '/accounts/$id');
  }

  // --- QR Login (tx / wy / kg / qs) ---
  Future<Map<String, dynamic>> startQrSession(
    String source, {
    String? mode,
  }) async => _asMap(
    await _request(
      'POST',
      '/qr-sessions',
      query: <String, String>{
        'source': source,
        if (mode != null && mode.isNotEmpty) 'mode': mode,
      },
    ),
  );

  Future<Map<String, dynamic>> pollQrSession(
    String source,
    String sessionId, {
    bool poolEnabled = true,
  }) async => _asMap(
    await _request(
      'GET',
      '/qr-sessions/${Uri.encodeComponent(sessionId)}',
      query: <String, String>{
        'source': source,
        'poolEnabled': poolEnabled ? 'true' : 'false',
      },
    ),
  );

  Future<void> cancelQrSession(String source, String sessionId) async {
    await _request(
      'DELETE',
      '/qr-sessions/${Uri.encodeComponent(sessionId)}',
      query: <String, String>{'source': source},
    );
  }

  // --- SMS / Captcha / Password Login (kw / mg / kg / wy) ---
  Future<Map<String, dynamic>> getKuwoCaptcha() async =>
      _asMap(await _request('GET', '/login/kuwo/captcha'));

  Future<Map<String, dynamic>> sendKuwoSms({
    required String mobile,
    required String verifyCodeToken,
    required String verifyCode,
  }) async => _asMap(
    await _request(
      'POST',
      '/login/kuwo/sms',
      body: <String, dynamic>{
        'mobile': mobile,
        'verifyCodeToken': verifyCodeToken,
        'verifyCode': verifyCode,
      },
    ),
  );

  Future<Map<String, dynamic>> submitKuwoLogin(Map<String, dynamic> body) async =>
      _asMap(await _request('POST', '/login/kuwo/submit', body: body));

  Future<Map<String, dynamic>> getMiguCaptcha({
    String sessionId = '',
    String mode = 'sms',
  }) async => _asMap(
    await _request(
      'GET',
      '/login/migu/captcha',
      query: <String, String>{
        if (sessionId.isNotEmpty) 'sessionId': sessionId,
        'mode': mode,
      },
    ),
  );

  Future<Map<String, dynamic>> sendMiguSms({
    required String mobile,
    String sessionId = '',
    String captcha = '',
  }) async => _asMap(
    await _request(
      'POST',
      '/login/migu/sms',
      body: <String, dynamic>{
        'mobile': mobile,
        'sessionId': sessionId,
        'captcha': captcha,
      },
    ),
  );

  Future<Map<String, dynamic>> submitMiguLogin(Map<String, dynamic> body) async =>
      _asMap(await _request('POST', '/login/migu/submit', body: body));

  Future<Map<String, dynamic>> sendKugouSms({
    required String mobile,
    bool lite = true,
  }) async => _asMap(
    await _request(
      'POST',
      '/login/kugou/sms',
      body: <String, dynamic>{'mobile': mobile, 'lite': lite},
    ),
  );

  Future<Map<String, dynamic>> submitKugouLogin({
    required String mobile,
    required String smsCode,
    bool lite = true,
    bool poolEnabled = true,
  }) async => _asMap(
    await _request(
      'POST',
      '/login/kugou/submit',
      body: <String, dynamic>{
        'mobile': mobile,
        'smsCode': smsCode,
        'lite': lite,
        'poolEnabled': poolEnabled,
      },
    ),
  );

  Future<Map<String, dynamic>> sendNetEaseSms({
    required String mobile,
    String countryCode = '86',
  }) async => _asMap(
    await _request(
      'POST',
      '/login/netease/sms',
      body: <String, dynamic>{'mobile': mobile, 'countryCode': countryCode},
    ),
  );

  Future<Map<String, dynamic>> submitNetEaseLogin({
    required String mobile,
    required String smsCode,
    String countryCode = '86',
    bool poolEnabled = true,
  }) async => _asMap(
    await _request(
      'POST',
      '/login/netease/submit',
      body: <String, dynamic>{
        'mobile': mobile,
        'smsCode': smsCode,
        'countryCode': countryCode,
        'poolEnabled': poolEnabled,
      },
    ),
  );

  // --- VIP Experience Card Pool & Relay ---
  Future<Map<String, dynamic>> listExperienceCards({int limit = 40}) async =>
      _asMap(
        await _request(
          'GET',
          '/qq-experience-cards',
          query: <String, String>{'limit': '$limit'},
        ),
      );

  Future<Map<String, dynamic>> addExperienceCards({
    required String rawText,
    String source = '',
    bool checkNow = true,
  }) async => _asMap(
    await _request(
      'POST',
      '/qq-experience-cards',
      body: <String, dynamic>{
        'rawText': rawText,
        'source': source,
        'checkNow': checkNow,
      },
    ),
  );

  Future<Map<String, dynamic>> checkExperienceCard(int id) async =>
      _asMap(await _request('POST', '/qq-experience-cards/$id/check'));

  Future<Map<String, dynamic>> updateExperienceCard(
    int id, {
    bool? enabled,
    int? priority,
  }) async => _asMap(
    await _request(
      'PATCH',
      '/qq-experience-cards/$id',
      body: <String, dynamic>{
        if (enabled != null) 'enabled': enabled,
        if (priority != null) 'priority': priority,
      },
    ),
  );

  Future<void> deleteExperienceCard(int id) async {
    await _request('DELETE', '/qq-experience-cards/$id');
  }

  Future<Map<String, dynamic>> claimExperienceCard({
    required int accountId,
    int cardDbId = 0,
    String link = '',
  }) async => _asMap(
    await _request(
      'POST',
      '/qq-experience-cards/claim',
      body: <String, dynamic>{
        'accountId': accountId,
        'cardDbId': cardDbId,
        'link': link,
      },
    ),
  );

  Future<Map<String, dynamic>> relayExperienceCards({
    String source = '',
    bool force = false,
  }) async => _asMap(
    await _request(
      'POST',
      '/qq-experience-cards/relay',
      body: <String, dynamic>{'source': source, 'force': force},
      timeout: const Duration(seconds: 45),
    ),
  );

  Future<Map<String, dynamic>> autoIssueExperienceCards({
    String source = '',
  }) async => _asMap(
    await _request(
      'POST',
      '/qq-experience-cards/auto-issue',
      body: <String, dynamic>{'source': source},
      timeout: const Duration(seconds: 45),
    ),
  );

  // --- Tier 2 & Tier 4 Source Nodes ---
  Future<List<Map<String, dynamic>>> listSources() async =>
      _asMapList(await _request('GET', '/sources'));

  Future<Map<String, dynamic>> saveSource(
    Map<String, dynamic> body, {
    int? id,
  }) async {
    if (id != null && id > 0) {
      return _asMap(await _request('PUT', '/sources/$id', body: body));
    }
    return _asMap(await _request('POST', '/sources', body: body));
  }

  Future<void> deleteSource(int id) async {
    await _request('DELETE', '/sources/$id');
  }

  Future<void> reorderSources(List<int> ids) async {
    await _request('POST', '/sources/reorder', body: <String, dynamic>{'ids': ids});
  }

  Future<Map<String, dynamic>> testSource(int id) async => _asMap(
    await _request(
      'POST',
      '/sources/$id/test',
      timeout: const Duration(seconds: 30),
    ),
  );

  // --- Remote Zero-JS Sources Sync (GitHub / jsDelivr / Custom URL) ---
  Future<Map<String, dynamic>> getZeroJsSyncConfig() async =>
      _asMap(await _request('GET', '/sources/remote-sync/config'));

  Future<Map<String, dynamic>> saveZeroJsSyncConfig({
    required String url,
    bool? autoSyncOnStart,
  }) async => _asMap(
    await _request(
      'PUT',
      '/sources/remote-sync/config',
      body: <String, dynamic>{
        'url': url,
        if (autoSyncOnStart != null) 'autoSyncOnStart': autoSyncOnStart,
      },
    ),
  );

  Future<Map<String, dynamic>> pullZeroJsSources({
    String? url,
    String mode = 'merge',
    bool saveUrl = true,
    bool useBuiltin = false,
  }) async => _asMap(
    await _request(
      'POST',
      '/sources/remote-sync/pull',
      body: <String, dynamic>{
        if (url != null) 'url': url,
        'mode': mode,
        'saveUrl': saveUrl,
        'useBuiltin': useBuiltin,
      },
      timeout: const Duration(seconds: 30),
    ),
  );

  Future<Map<String, dynamic>> exportZeroJsSources() async =>
      _asMap(await _request('GET', '/sources/export-zerojs'));

  // --- Tier 3: Pure-Go goja LX Scripts ---
  Future<List<Map<String, dynamic>>> listLxScripts() async =>
      _asMapList(await _request('GET', '/lx-scripts'));

  Future<Map<String, dynamic>> auditLxScript(String code) async => _asMap(
    await _request(
      'POST',
      '/lx-scripts/audit',
      body: <String, dynamic>{'code': code},
    ),
  );

  Future<Map<String, dynamic>> importLxScript({
    required String filename,
    required String code,
    required List<String> allowedDomains,
    bool enableNow = false,
  }) async => _asMap(
    await _request(
      'POST',
      '/lx-scripts/import',
      body: <String, dynamic>{
        'filename': filename,
        'code': code,
        'allowedDomains': allowedDomains,
        'enableNow': enableNow,
      },
    ),
  );

  Future<Map<String, dynamic>> updateLxScript(
    int id, {
    bool? enabled,
    int? priority,
    List<String>? allowedDomains,
  }) async => _asMap(
    await _request(
      'PUT',
      '/lx-scripts/$id',
      body: <String, dynamic>{
        if (enabled != null) 'enabled': enabled,
        if (priority != null) 'priority': priority,
        if (allowedDomains != null) 'allowedDomains': allowedDomains,
      },
    ),
  );

  Future<void> deleteLxScript(int id) async {
    await _request('DELETE', '/lx-scripts/$id');
  }

  // --- Diagnostic Playground, Cache & Resolve Logs ---
  Future<Map<String, dynamic>> runDiagnosticResolve({
    required String source,
    required String trackId,
    String mid = '',
    String name = '',
    String artist = '',
    String quality = 'flac',
    bool allowFallback = true,
    bool allowCrossSource = true,
  }) async => _asMap(
    await _request(
      'POST',
      '/diagnostic/resolve',
      body: <String, dynamic>{
        'source': source,
        'trackId': trackId,
        'mid': mid,
        'name': name,
        'artist': artist,
        'quality': quality,
        'allowFallback': allowFallback,
        'allowCrossSource': allowCrossSource,
      },
      timeout: const Duration(seconds: 30),
    ),
  );

  Future<List<Map<String, dynamic>>> listResolveLogs({int limit = 50}) async =>
      _asMapList(
        await _request(
          'GET',
          '/resolve-logs',
          query: <String, String>{'limit': '$limit'},
        ),
      );

  Future<Map<String, dynamic>> getCacheStats() async =>
      _asMap(await _request('GET', '/cache/stats'));

  Future<Map<String, dynamic>> clearCache(String target) async => _asMap(
    await _request(
      'POST',
      '/cache/clear',
      body: <String, dynamic>{'target': target},
    ),
  );

  // --- Encrypted Cross-Device Backup & Restore ---
  Future<Map<String, dynamic>> exportBackup(String passphrase) async => _asMap(
    await _request(
      'POST',
      '/backup/export',
      body: <String, dynamic>{'passphrase': passphrase},
      timeout: const Duration(seconds: 30),
    ),
  );

  Future<Map<String, dynamic>> importBackup({
    required String content,
    required String passphrase,
    String mode = 'merge',
  }) async => _asMap(
    await _request(
      'POST',
      '/backup/import',
      body: <String, dynamic>{
        'content': content,
        'passphrase': passphrase,
        'mode': mode,
      },
      timeout: const Duration(seconds: 30),
    ),
  );

  void dispose() {
    if (_ownsClient) {
      _client.close();
    }
  }
}
