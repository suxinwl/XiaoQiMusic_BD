import 'dart:async';
import 'dart:convert';

const String defaultMusicApiPrefix = '/music';

/// 本地版默认回环音乐接口地址（实际运行时由进程内嵌 Go 核心动态分配 127.0.0.1 随机端口覆盖）。
const String defaultPrimaryMusicBaseUrl = String.fromEnvironment(
  'API_BASE_URL',
  defaultValue: 'http://127.0.0.1:5321/music',
);

/// 官方备用服务器小柒音乐接口地址（默认留空，可通过云端动态路由或编译参数注入）。
const String defaultBackupMusicBaseUrl = String.fromEnvironment(
  'API_BACKUP_URL',
  defaultValue: '',
);

/// 官方次备服务器小柒音乐接口地址（默认留空，可通过云端动态路由或编译参数注入）。
const String defaultTertiaryMusicBaseUrl = String.fromEnvironment(
  'API_TERTIARY_URL',
  defaultValue: '',
);

/// 官方多节点服务器路由策略。
enum OriginRoutingMode {
  /// 默认策略：优先连接主节点；遇断连/超时或 502-504 网关异常时自动切至备节点/次备节点，
  /// 冷却后后台探测主节点恢复情况并自动回切。
  failover(
    'failover',
    '智能主备（主线路优先）',
    '优先连接主线路，断连/超时或 502-504 自动切备线路/次备线路，冷却后后台探测自动回切',
  ),

  /// 双路对冲加速：只读 GET 请求超过 1.2 秒未响应时，向备用节点发起并发竞速并采用最先返回的成功响应。
  dualAccelerate(
    'dual_accelerate',
    '双路对冲加速',
    '只读 GET 请求超过 1.2 秒自动向备用节点发起并发竞速取最快响应，写操作与切歌仍优先当前主节点',
  );

  const OriginRoutingMode(this.id, this.label, this.description);

  final String id;
  final String label;
  final String description;

  static OriginRoutingMode fromId(String? raw) {
    final normalized = (raw ?? '').trim().toLowerCase();
    for (final mode in OriginRoutingMode.values) {
      if (mode.id == normalized) return mode;
    }
    return OriginRoutingMode.failover;
  }
}

/// 单个官方节点的实时健康探测结果。
class ServerNodeStatus {
  const ServerNodeStatus({
    required this.origin,
    required this.label,
    required this.isPrimary,
    required this.reachable,
    this.latencyMs = 0,
    this.statusCode = 0,
    this.error = '',
  });

  final String origin;
  final String label;
  final bool isPrimary;
  final bool reachable;
  final int latencyMs;
  final int statusCode;
  final String error;
}

/// GoSuxin 小柒音乐 `/music/api/v1/client/routing` 中的单个节点定义。
class MusicRoutingNodeEntry {
  const MusicRoutingNodeEntry({
    required this.origin,
    required this.enabled,
    required this.label,
  });

  /// 完整小柒音乐 Base URL（例如 `https://xq.suxinwl.com/music`）。
  final String origin;
  final bool enabled;
  final String label;

  factory MusicRoutingNodeEntry.fromHostJson(
    Map<String, dynamic>? json, {
    required String apiPrefix,
    required String fallbackOrigin,
    required bool fallbackEnabled,
    required String fallbackLabel,
  }) {
    if (json == null) {
      return MusicRoutingNodeEntry(
        origin: fallbackOrigin,
        enabled: fallbackEnabled,
        label: fallbackLabel,
      );
    }
    final raw = (json['origin'] ?? '').toString().trim();
    final norm = raw.isEmpty
        ? ''
        : OriginPool.normalizeOrigin(
            raw,
            defaultPathPrefix: apiPrefix,
            appendDefaultPathIfRoot: true,
          );
    final enabled = json['enabled'] == true && norm.isNotEmpty;
    final label = (json['label'] ?? '').toString().trim();
    return MusicRoutingNodeEntry(
      origin: norm,
      enabled: enabled,
      label: label.isEmpty ? fallbackLabel : label,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'origin': origin,
        'enabled': enabled,
        'label': label,
      };
}

/// 从小柒音乐后端 `GET /music/api/v1/client/routing` 拉取的动态路由配置。
class MusicRoutingConfig {
  const MusicRoutingConfig({
    required this.revision,
    required this.updatedAt,
    required this.primary,
    required this.backup,
    required this.tertiary,
    this.musicApiPrefix = defaultMusicApiPrefix,
    this.previousOrigins = const <String>[],
    this.defaultRoutingMode = OriginRoutingMode.failover,
    this.hedgeDelayMs = 1200,
    this.allowClientOverride = true,
    this.syncToClients = true,
  });

  final int revision;
  final String updatedAt;
  final MusicRoutingNodeEntry primary;
  final MusicRoutingNodeEntry backup;
  final MusicRoutingNodeEntry tertiary;
  final String musicApiPrefix;
  final List<String> previousOrigins;
  final OriginRoutingMode defaultRoutingMode;
  final int hedgeDelayMs;
  final bool allowClientOverride;
  final bool syncToClients;

  bool get hasAnyEnabledNode =>
      (primary.enabled && primary.origin.isNotEmpty) ||
      (backup.enabled && backup.origin.isNotEmpty) ||
      (tertiary.enabled && tertiary.origin.isNotEmpty);

  static MusicRoutingConfig? tryParse(Map<String, dynamic>? json) {
    if (json == null || json.isEmpty) return null;
    final revRaw = json['revision'];
    final revision =
        revRaw is int ? revRaw : int.tryParse(revRaw?.toString() ?? '') ?? 0;

    var apiPrefix = defaultMusicApiPrefix;
    final services = json['services'];
    if (services is Map && services['music'] is Map) {
      final rawPrefix =
          (services['music']['apiPrefix'] ?? '').toString().trim();
      if (rawPrefix.isNotEmpty && rawPrefix.startsWith('/')) {
        apiPrefix = rawPrefix.replaceAll(RegExp(r'/+$'), '');
      }
    } else if (json['musicApiPrefix'] != null) {
      final rawPrefix = json['musicApiPrefix'].toString().trim();
      if (rawPrefix.isNotEmpty && rawPrefix.startsWith('/')) {
        apiPrefix = rawPrefix.replaceAll(RegExp(r'/+$'), '');
      }
    }
    if (apiPrefix == '/plugins/suxin-music' ||
        apiPrefix == '/plugins/xiaoqi-music') {
      apiPrefix = defaultMusicApiPrefix;
    }

    final primaryMap = json['primary'] is Map
        ? Map<String, dynamic>.from(json['primary'] as Map)
        : null;
    final backupMap = json['backup'] is Map
        ? Map<String, dynamic>.from(json['backup'] as Map)
        : null;
    final tertiaryMap = json['tertiary'] is Map
        ? Map<String, dynamic>.from(json['tertiary'] as Map)
        : null;
    if (primaryMap == null && backupMap == null && tertiaryMap == null) {
      return null;
    }

    final prevList = <String>[];
    final rawPrev = json['previousOrigins'];
    if (rawPrev is List) {
      for (final item in rawPrev) {
        final s = item?.toString().trim() ?? '';
        if (s.isNotEmpty) {
          prevList.add(
            OriginPool.normalizeOrigin(
              s,
              defaultPathPrefix: apiPrefix,
              appendDefaultPathIfRoot: true,
            ),
          );
        }
      }
    }

    final hedgeRaw = json['hedgeDelayMs'];
    final hedgeMs = (hedgeRaw is int
            ? hedgeRaw
            : int.tryParse(hedgeRaw?.toString() ?? '') ?? 1200)
        .clamp(300, 10000);

    final cfg = MusicRoutingConfig(
      revision: revision,
      updatedAt: (json['updatedAt'] ?? '').toString(),
      musicApiPrefix: apiPrefix,
      primary: MusicRoutingNodeEntry.fromHostJson(
        primaryMap,
        apiPrefix: apiPrefix,
        fallbackOrigin: '',
        fallbackEnabled: false,
        fallbackLabel: '主线路 · 20M云',
      ),
      backup: MusicRoutingNodeEntry.fromHostJson(
        backupMap,
        apiPrefix: apiPrefix,
        fallbackOrigin: '',
        fallbackEnabled: false,
        fallbackLabel: '备线路',
      ),
      tertiary: MusicRoutingNodeEntry.fromHostJson(
        tertiaryMap,
        apiPrefix: apiPrefix,
        fallbackOrigin: '',
        fallbackEnabled: false,
        fallbackLabel: '次备线路',
      ),
      previousOrigins: prevList,
      defaultRoutingMode:
          OriginRoutingMode.fromId(json['defaultRoutingMode']?.toString()),
      hedgeDelayMs: hedgeMs,
      allowClientOverride: json['allowClientOverride'] != false,
      syncToClients: json['syncToClients'] != false,
    );
    if (!cfg.hasAnyEnabledNode) return null;
    return cfg;
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'revision': revision,
        'updatedAt': updatedAt,
        'musicApiPrefix': musicApiPrefix,
        'primary': primary.toJson(),
        'backup': backup.toJson(),
        'tertiary': tertiary.toJson(),
        'previousOrigins': previousOrigins,
        'defaultRoutingMode': defaultRoutingMode.id,
        'hedgeDelayMs': hedgeDelayMs,
        'allowClientOverride': allowClientOverride,
        'syncToClients': syncToClients,
      };

  String encode() => jsonEncode(toJson());

  static MusicRoutingConfig? tryDecode(String? raw) {
    if (raw == null || raw.trim().isEmpty) return null;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is Map) {
        return tryParse(Map<String, dynamic>.from(decoded));
      }
    } on Object {
      // Ignore corrupt cache.
    }
    return null;
  }
}

/// 管理官方三级动态主/备/次节点状态、指数退避冷却与恢复探测、URL 对端回退映射、
/// 局域网 IP 智能规范化及退役旧域名识别。
class OriginPool {
  OriginPool({
    String primaryOrigin = defaultPrimaryMusicBaseUrl,
    String backupOrigin = defaultBackupMusicBaseUrl,
    String tertiaryOrigin = defaultTertiaryMusicBaseUrl,
    this._primaryEnabled = true,
    bool backupEnabled = true,
    bool tertiaryEnabled = true,
    this._primaryLabel = '主线路 · 20M云',
    this._backupLabel = '备线路',
    this._tertiaryLabel = '次备线路',
    String? initialOrigin,
    this._routingMode = OriginRoutingMode.failover,
    DateTime Function()? clock,
    this.baseCooldown = const Duration(seconds: 60),
    this.maxCooldown = const Duration(seconds: 300),
    this._hedgeDelay = const Duration(milliseconds: 1200),
    this.onChanged,
  }) : _primaryOrigin = normalizeOrigin(primaryOrigin),
       _backupOrigin =
           backupOrigin.trim().isEmpty ? '' : normalizeOrigin(backupOrigin),
       _tertiaryOrigin =
           tertiaryOrigin.trim().isEmpty ? '' : normalizeOrigin(tertiaryOrigin),
       _backupEnabled = backupEnabled && backupOrigin.trim().isNotEmpty,
       _tertiaryEnabled = tertiaryEnabled && tertiaryOrigin.trim().isNotEmpty,
       _clock = clock ?? DateTime.now {
    _activeOrigin = initialOrigin != null && initialOrigin.trim().isNotEmpty
        ? normalizeOrigin(initialOrigin)
        : _firstEnabledOrigin();
    _latestPool = this;
  }

  static const int _retiredLegacyRegistrableHash = 0x92b1b918;
  static const int _retiredLegacyMusicHostHash = 0x2c667aad;
  static OriginPool? _latestPool;

  final Duration baseCooldown;
  final Duration maxCooldown;
  final DateTime Function() _clock;
  void Function()? onChanged;

  String _primaryOrigin;
  String _backupOrigin;
  String _tertiaryOrigin;
  bool _primaryEnabled;
  bool _backupEnabled;
  bool _tertiaryEnabled;
  String _primaryLabel;
  String _backupLabel;
  String _tertiaryLabel;
  Duration _hedgeDelay;
  int _routingRevision = 0;
  String _routingUpdatedAt = '';
  bool _allowClientOverride = true;
  bool _manualOverride = false;
  List<String> _previousOrigins = const <String>[];

  late String _activeOrigin;
  OriginRoutingMode _routingMode;
  int _primaryFailureCount = 0;
  DateTime? _primaryCooldownUntil;
  bool _probingPrimary = false;

  String get primaryOrigin => _primaryOrigin;
  String get backupOrigin => _backupOrigin;
  String get tertiaryOrigin => _tertiaryOrigin;
  bool get primaryEnabled => _primaryEnabled;
  bool get backupEnabled => _backupEnabled;
  bool get tertiaryEnabled => _tertiaryEnabled;
  String get primaryLabel => _primaryLabel;
  String get backupLabel => _backupLabel;
  String get tertiaryLabel => _tertiaryLabel;
  Duration get hedgeDelay => _hedgeDelay;
  int get routingRevision => _routingRevision;
  String get routingUpdatedAt => _routingUpdatedAt;
  bool get allowClientOverride => _allowClientOverride;
  bool get manualOverride => _manualOverride;
  List<String> get previousOrigins =>
      List<String>.unmodifiable(_previousOrigins);

  static bool _isPrivateOrLocalHost(String host) {
    final h = host.toLowerCase();
    if (h == 'localhost' ||
        h == '127.0.0.1' ||
        h == '::1' ||
        h.endsWith('.local') ||
        h.endsWith('.lan')) {
      return true;
    }
    if (h.startsWith('10.') ||
        h.startsWith('192.168.') ||
        h.startsWith('127.')) {
      return true;
    }
    final m = RegExp(r'^172\.(\d{1,2})\.').firstMatch(h);
    if (m != null) {
      final second = int.tryParse(m.group(1) ?? '') ?? 0;
      if (second >= 16 && second <= 31) return true;
    }
    return false;
  }

  /// 提取音乐插件地址所属的 GoSuxin 宿主 Origin（`scheme://host[:port]`）。
  static String hostOriginOf(String rawUrl) {
    final norm = normalizeOrigin(rawUrl, appendDefaultPathIfRoot: false);
    final uri = Uri.tryParse(norm);
    if (uri == null || uri.host.isEmpty) return '';
    final scheme = uri.scheme.toLowerCase();
    final host = uri.host.toLowerCase().replaceAll(RegExp(r'\.+$'), '');
    final includePort = uri.hasPort &&
        !((scheme == 'http' && uri.port == 80) ||
            (scheme == 'https' && uri.port == 443));
    final hostPart = host.contains(':') ? '[$host]' : host;
    return includePort ? '$scheme://$hostPart:${uri.port}' : '$scheme://$hostPart';
  }

  static bool _isOfficialGoSuxinHost(String host) {
    final h = host.toLowerCase();
    return h == 'qq.suxinwl.com' ||
        h == 'xq.suxinwl.com' ||
        h == 'xq.fz86.cn' ||
        h == 'xq22.suxinwl.com';
  }

  /// 判断是否为旧版 3for1 集群默认域名（用于自动升级迁移非手动配置的旧客户端默认线路）。
  static bool isLegacyClusterHost(String? value) {
    final trimmed = (value ?? '').trim();
    if (trimmed.isEmpty) return false;
    final uri = Uri.tryParse(normalizeOrigin(trimmed));
    final h = (uri?.host ?? '').toLowerCase();
    return h == 'xq.suxinwl.com' ||
        h == 'xq.fz86.cn' ||
        h == 'xq22.suxinwl.com';
  }

  /// 规范化音乐服务基地址：
  /// - 省略协议时，私网/局域网 IP（如 `10.10.1.11:5320`）或本机地址自动补 `http://`，公网域名默认补 `https://`；
  /// - 自动去除主机名末尾意外点号（如 `xq.suxinwl.com.`）与末尾斜杠；
  /// - 将历史持久化遗留的 `/plugins/suxin-music` 或 `/plugins/xiaoqi-music` 静默升级为 `/music`；
  /// - 当显式开启 [appendDefaultPathIfRoot]，或输入省略协议 / 目标为 GoSuxin 默认端口（5320 / 8600 / 8601）或官方域名且无路径时，自动补齐 `/music`；
  ///   显式带协议的独立音乐测试/自定义根地址（如 `http://127.0.0.1:18080`）保留原始路径不变。
  static String normalizeOrigin(
    String value, {
    String defaultPathPrefix = defaultMusicApiPrefix,
    bool? appendDefaultPathIfRoot,
  }) {
    var trimmed = value.trim();
    if (trimmed.isEmpty) return defaultPrimaryMusicBaseUrl;
    final lower = trimmed.toLowerCase();
    final hadExplicitScheme =
        lower.startsWith('http://') || lower.startsWith('https://');
    if (!hadExplicitScheme) {
      final candidate = Uri.tryParse('http://$trimmed');
      final host = (candidate?.host ?? '').replaceAll(RegExp(r'\.+$'), '');
      final useHttp = _isPrivateOrLocalHost(host);
      trimmed = '${useHttp ? 'http' : 'https'}://$trimmed';
    }
    final parsed = Uri.tryParse(trimmed);
    if (parsed == null || parsed.host.isEmpty) {
      return trimmed.replaceAll(RegExp(r'/+$'), '');
    }
    final scheme = parsed.scheme.toLowerCase();
    final cleanHost = parsed.host.toLowerCase().replaceAll(RegExp(r'\.+$'), '');
    final includePort = parsed.hasPort &&
        !((scheme == 'http' && parsed.port == 80) ||
            (scheme == 'https' && parsed.port == 443));
    final hostPart = cleanHost.contains(':') ? '[$cleanHost]' : cleanHost;
    final origin =
        includePort ? '$scheme://$hostPart:${parsed.port}' : '$scheme://$hostPart';

    var path = parsed.path.replaceAll(RegExp(r'/+$'), '');
    final normalizedDefaultPrefix = defaultPathPrefix.isEmpty
        ? ''
        : (defaultPathPrefix.startsWith('/')
            ? defaultPathPrefix
            : '/$defaultPathPrefix');
    if ((path == '/plugins/suxin-music' || path == '/plugins/xiaoqi-music') &&
        normalizedDefaultPrefix.isNotEmpty) {
      path = normalizedDefaultPrefix;
    }
    final shouldAppendPrefix = appendDefaultPathIfRoot ??
        (!hadExplicitScheme ||
            (parsed.hasPort &&
                (parsed.port == 5320 ||
                    parsed.port == 8600 ||
                    parsed.port == 8601)) ||
            _isOfficialGoSuxinHost(cleanHost));
    if (shouldAppendPrefix &&
        path.isEmpty &&
        normalizedDefaultPrefix.isNotEmpty) {
      path = normalizedDefaultPrefix;
    }
    return '$origin$path';
  }

  /// 检测已退役的旧生产域名（通过 FNV-1a 32 位哈希匹配，不保留退役域名字面量）。
  static bool isRetiredOrigin(String? value) {
    final trimmed = (value ?? '').trim();
    if (trimmed.isEmpty) return false;
    final uri = Uri.tryParse(normalizeOrigin(trimmed));
    final host = (uri?.host ?? '').toLowerCase();
    if (host.isEmpty) return false;
    if (_fnv1a32(host) == _retiredLegacyMusicHostHash) {
      return true;
    }
    final parts = host.split('.');
    final registrable =
        parts.length >= 2 ? '${parts[parts.length - 2]}.${parts.last}' : host;
    return _fnv1a32(registrable) == _retiredLegacyRegistrableHash;
  }

  static int _fnv1a32(String input) {
    var hash = 0x811c9dc5;
    for (final code in input.codeUnits) {
      hash ^= code;
      hash = (hash * 0x01000193) & 0xffffffff;
    }
    return hash;
  }

  /// 判断 HTTP 状态码是否属于网关/上游故障（触发主备切换，401/404 等业务错误不切换）。
  static bool isFailoverStatusCode(int statusCode) {
    return statusCode == 502 ||
        statusCode == 503 ||
        statusCode == 504 ||
        (statusCode >= 520 && statusCode <= 524);
  }

  /// 基于当前活跃集群（或默认官方节点）计算对端媒体代理地址（用于独立图片组件回退）。
  static String? defaultFallbackUrlFor(String rawUrl) {
    final activePool = _latestPool;
    if (activePool != null) {
      final mapped = activePool.fallbackUrlFor(rawUrl);
      if (mapped != null) return mapped;
    }
    final defaults = <String>[
      normalizeOrigin(defaultPrimaryMusicBaseUrl),
      if (defaultBackupMusicBaseUrl.trim().isNotEmpty)
        normalizeOrigin(defaultBackupMusicBaseUrl),
      if (defaultTertiaryMusicBaseUrl.trim().isNotEmpty)
        normalizeOrigin(defaultTertiaryMusicBaseUrl),
    ];
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty) return null;
    for (var i = 0; i < defaults.length; i++) {
      final node = defaults[i];
      if (trimmed.startsWith('$node/')) {
        final next = defaults[(i + 1) % defaults.length];
        if (next != node) {
          return '$next${trimmed.substring(node.length)}';
        }
      }
    }
    return null;
  }

  String get activeOrigin => _activeOrigin;
  OriginRoutingMode get routingMode => _routingMode;

  set routingMode(OriginRoutingMode mode) {
    if (_routingMode == mode) return;
    _routingMode = mode;
    onChanged?.call();
  }

  String _firstEnabledOrigin() {
    if (_primaryEnabled && _primaryOrigin.isNotEmpty) return _primaryOrigin;
    if (_backupEnabled && _backupOrigin.isNotEmpty) return _backupOrigin;
    if (_tertiaryEnabled && _tertiaryOrigin.isNotEmpty) return _tertiaryOrigin;
    return defaultPrimaryMusicBaseUrl;
  }

  List<({String origin, String label, bool isPrimary})> get officialNodes {
    final seen = <String>{};
    final out = <({String origin, String label, bool isPrimary})>[];
    void addIfEnabled(String origin, String label, bool enabled, bool isPrimary) {
      if (!enabled || origin.isEmpty || !seen.add(origin)) return;
      out.add((origin: origin, label: label, isPrimary: isPrimary));
    }

    addIfEnabled(_primaryOrigin, _primaryLabel, _primaryEnabled, true);
    addIfEnabled(_backupOrigin, _backupLabel, _backupEnabled, false);
    addIfEnabled(_tertiaryOrigin, _tertiaryLabel, _tertiaryEnabled, false);
    if (out.isEmpty) {
      out.add((
        origin: defaultPrimaryMusicBaseUrl,
        label: '主线路',
        isPrimary: true,
      ));
    }
    return out;
  }

  String get preferredOrigin => officialNodes.first.origin;

  bool isOfficialOrigin(String value) {
    final norm = normalizeOrigin(value);
    for (final node in officialNodes) {
      if (node.origin == norm) return true;
    }
    return false;
  }

  bool get isClusterEnabled =>
      officialNodes.length > 1 && isOfficialOrigin(_activeOrigin);

  bool get isUsingBackup => isClusterEnabled && _activeOrigin != preferredOrigin;

  List<String> get standbyCandidates {
    if (!isClusterEnabled) return const <String>[];
    final nodes = officialNodes.map((n) => n.origin).toList();
    final idx = nodes.indexOf(_activeOrigin);
    if (idx < 0) return nodes;
    final ordered = <String>[];
    for (var offset = 1; offset < nodes.length; offset++) {
      ordered.add(nodes[(idx + offset) % nodes.length]);
    }
    return ordered;
  }

  String? get standbyOrigin {
    final candidates = standbyCandidates;
    return candidates.isEmpty ? null : candidates.first;
  }

  String get activeNodeLabel {
    for (final node in officialNodes) {
      if (node.origin == _activeOrigin) {
        return '${node.label} (${Uri.tryParse(node.origin)?.host ?? node.origin})';
      }
    }
    final parsed = Uri.tryParse(_activeOrigin);
    final hostDisplay = parsed != null && parsed.host.isNotEmpty
        ? (parsed.hasPort && parsed.port != 80 && parsed.port != 443
            ? '${parsed.host}:${parsed.port}'
            : parsed.host)
        : _activeOrigin;
    if (parsed != null &&
        (parsed.host == '127.0.0.1' || parsed.host == 'localhost')) {
      return '本地内置引擎 ($hostDisplay)';
    }
    return '自定义/局域网节点 ($hostDisplay)';
  }

  /// 手动切换当前节点（设置页或启动恢复时调用）。
  void setOrigin(String value, {bool? manual}) {
    final norm = normalizeOrigin(value);
    final changed =
        norm != _activeOrigin || (manual != null && manual != _manualOverride);
    _activeOrigin = norm;
    if (manual != null) {
      _manualOverride = manual;
    }
    _primaryFailureCount = 0;
    _primaryCooldownUntil = null;
    if (changed) onChanged?.call();
  }

  /// 应用 GoSuxin 宿主下发的动态路由配置（不注销会员登录态）。
  bool applyRoutingConfig(
    MusicRoutingConfig remote, {
    bool force = false,
    bool applyDefaultRoutingMode = false,
  }) {
    if (!remote.hasAnyEnabledNode) return false;
    if (!force && _manualOverride) return false;
    if (!force && !remote.syncToClients) return false;
    if (!force && _routingRevision > 0 && remote.revision < _routingRevision) {
      return false;
    }

    final oldPreferred = preferredOrigin;
    final wasOfficial = isOfficialOrigin(_activeOrigin) || force;

    _primaryOrigin = remote.primary.origin;
    _primaryEnabled = remote.primary.enabled && remote.primary.origin.isNotEmpty;
    _primaryLabel = remote.primary.label;

    _backupOrigin = remote.backup.origin;
    _backupEnabled = remote.backup.enabled && remote.backup.origin.isNotEmpty;
    _backupLabel = remote.backup.label;

    _tertiaryOrigin = remote.tertiary.origin;
    _tertiaryEnabled =
        remote.tertiary.enabled && remote.tertiary.origin.isNotEmpty;
    _tertiaryLabel = remote.tertiary.label;

    _previousOrigins = List<String>.from(remote.previousOrigins);
    _allowClientOverride = remote.allowClientOverride;
    _hedgeDelay = Duration(milliseconds: remote.hedgeDelayMs.clamp(300, 10000));
    _routingRevision = remote.revision;
    _routingUpdatedAt = remote.updatedAt;
    if (force) {
      _manualOverride = false;
    }
    if (applyDefaultRoutingMode) {
      _routingMode = remote.defaultRoutingMode;
    }

    final newPreferred = preferredOrigin;
    if (wasOfficial &&
        (!isOfficialOrigin(_activeOrigin) ||
            newPreferred != oldPreferred ||
            force)) {
      _activeOrigin = newPreferred;
      _primaryFailureCount = 0;
      _primaryCooldownUntil = null;
    }
    onChanged?.call();
    return true;
  }

  /// 用户手动设置自定义或局域网直连地址（如 `10.10.1.11:5320`）。
  void updateManualNodes({
    required String primaryOrigin,
    String backupOrigin = '',
    bool backupEnabled = false,
    String tertiaryOrigin = '',
    bool tertiaryEnabled = false,
  }) {
    final normPrimary = normalizeOrigin(primaryOrigin);
    final normBackup =
        backupOrigin.trim().isEmpty ? '' : normalizeOrigin(backupOrigin);
    final normTertiary =
        tertiaryOrigin.trim().isEmpty ? '' : normalizeOrigin(tertiaryOrigin);
    _primaryOrigin = normPrimary;
    _primaryEnabled = true;
    _primaryLabel = _isPrivateOrLocalHost(Uri.tryParse(normPrimary)?.host ?? '')
        ? '局域网直连'
        : '自定义主节点';
    _backupOrigin = normBackup;
    _backupEnabled = backupEnabled && normBackup.isNotEmpty;
    _backupLabel = '自定义备节点';
    _tertiaryOrigin = normTertiary;
    _tertiaryEnabled = tertiaryEnabled && normTertiary.isNotEmpty;
    _tertiaryLabel = '自定义次备节点';
    _manualOverride = true;
    _activeOrigin = normPrimary;
    _primaryFailureCount = 0;
    _primaryCooldownUntil = null;
    onChanged?.call();
  }

  /// 恢复编译期默认官方节点并重新启用云端下发同步。
  void resetToDefaults() {
    _primaryOrigin = normalizeOrigin(defaultPrimaryMusicBaseUrl);
    _primaryEnabled = true;
    _primaryLabel = '主线路 · 20M云';
    _backupOrigin = defaultBackupMusicBaseUrl.trim().isEmpty
        ? ''
        : normalizeOrigin(defaultBackupMusicBaseUrl);
    _backupEnabled = _backupOrigin.isNotEmpty;
    _backupLabel = '备线路';
    _tertiaryOrigin = defaultTertiaryMusicBaseUrl.trim().isEmpty
        ? ''
        : normalizeOrigin(defaultTertiaryMusicBaseUrl);
    _tertiaryEnabled = _tertiaryOrigin.isNotEmpty;
    _tertiaryLabel = '次备线路';
    _previousOrigins = const <String>[];
    _routingRevision = 0;
    _routingUpdatedAt = '';
    _manualOverride = false;
    _activeOrigin = _firstEnabledOrigin();
    _primaryFailureCount = 0;
    _primaryCooldownUntil = null;
    onChanged?.call();
  }

  /// 将官方节点托管的媒体代理地址（/media/stream、/media/cover 等）映射到下一个官方备用节点。
  String? fallbackUrlFor(String rawUrl) {
    if (!isClusterEnabled) return null;
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty) return null;
    final nodes = officialNodes.map((n) => n.origin).toList();
    for (var i = 0; i < nodes.length; i++) {
      final node = nodes[i];
      if (trimmed.startsWith('$node/')) {
        final next = nodes[(i + 1) % nodes.length];
        if (next != node) {
          return '$next${trimmed.substring(node.length)}';
        }
      }
    }
    return null;
  }

  /// 重写指向历史下线域名的媒体代理 URL 至当前活跃节点。
  String rewritePreviousOriginUrl(String rawUrl) {
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty || _previousOrigins.isEmpty) return trimmed;
    for (final prev in _previousOrigins) {
      if (prev.isNotEmpty && trimmed.startsWith('$prev/')) {
        return '$_activeOrigin${trimmed.substring(prev.length)}';
      }
    }
    return trimmed;
  }

  /// 记录节点连接/网关故障；返回本次是否发生了主备切换。
  bool markFailure(String failedOrigin) {
    if (!isClusterEnabled) return false;
    final norm = normalizeOrigin(failedOrigin);
    final nodes = officialNodes.map((n) => n.origin).toList();
    final pref = nodes.first;
    final idx = nodes.indexOf(norm);
    if (idx < 0) return false;

    if (norm == pref) {
      _primaryFailureCount++;
      final shift = (_primaryFailureCount - 1).clamp(0, 4);
      final secs = (baseCooldown.inSeconds * (1 << shift)).clamp(
        baseCooldown.inSeconds,
        maxCooldown.inSeconds,
      );
      _primaryCooldownUntil = _clock().add(Duration(seconds: secs));
      final nextOrigin = nodes[1];
      final switched = _activeOrigin != nextOrigin;
      _activeOrigin = nextOrigin;
      if (switched) onChanged?.call();
      return switched;
    }

    if (_activeOrigin == norm) {
      final nextIdx = (idx + 1) % nodes.length;
      final nextOrigin = nodes[nextIdx];
      if (nextOrigin == pref) {
        _primaryCooldownUntil = null;
      }
      _activeOrigin = nextOrigin;
      onChanged?.call();
      return true;
    }
    return false;
  }

  /// 记录节点成功响应；若当前成功的是主节点则重置退避并回切主节点。
  void markSuccess(String okOrigin) {
    if (!isClusterEnabled) return;
    final norm = normalizeOrigin(okOrigin);
    final pref = preferredOrigin;
    if (norm == pref) {
      final switched = _activeOrigin != pref;
      _primaryFailureCount = 0;
      _primaryCooldownUntil = null;
      _activeOrigin = pref;
      if (switched) onChanged?.call();
    }
  }

  /// 当前处于备用节点且主节点冷却已到期时返回 true。
  bool shouldProbePrimaryNow() {
    if (!isClusterEnabled || _activeOrigin == preferredOrigin || _probingPrimary) {
      return false;
    }
    final until = _primaryCooldownUntil;
    if (until == null) return false;
    return !_clock().isBefore(until);
  }

  /// 防并发地执行一次主节点恢复探测。
  Future<void> runPrimaryRecoveryProbe(
    Future<bool> Function(String primary) probeFn,
  ) async {
    if (!shouldProbePrimaryNow()) return;
    _probingPrimary = true;
    final target = preferredOrigin;
    try {
      final ok = await probeFn(target);
      if (ok) {
        markSuccess(target);
      } else {
        markFailure(target);
      }
    } on Object {
      markFailure(target);
    } finally {
      _probingPrimary = false;
    }
  }
}
