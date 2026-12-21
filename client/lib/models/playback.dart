import 'music_source.dart';

/// 播放与音质菜单使用的稳定音质展示顺序。
const List<String> supportedQualityOrder = <String>[
  'master',
  'flac',
  '320mp3',
  '192mp3',
  '128mp3',
  '96aac',
];

/// 将后端音质标识转换为界面文案。
String formatQualityLabel(String quality) {
  return switch (quality) {
    'master' => '臻品母带',
    'flac' => 'FLAC 无损',
    '320mp3' || '320k' => '320 kbps',
    '192mp3' || '192k' => '192 kbps',
    '128mp3' || '128k' => '128 kbps',
    '96aac' => 'AAC 96 kbps',
    _ => quality.isEmpty ? '未知音质' : quality,
  };
}

/// 一次音质尝试的结果。
class PlaybackAttempt {
  const PlaybackAttempt({required this.quality, required this.reason});

  final String quality;
  final String reason;

  factory PlaybackAttempt.fromJson(Map<String, dynamic> json) {
    return PlaybackAttempt(
      quality: json['quality']?.toString() ?? '',
      reason: json['reason']?.toString() ?? '',
    );
  }
}

/// 后端返回的歌曲播放信息。
class PlaybackResult {
  const PlaybackResult({
    required this.songId,
    required this.source,
    required this.available,
    required this.url,
    required this.quality,
    required this.reason,
    required this.attempts,
    this.proxyUrl = '',
    this.directUrl = '',
    this.resolvedProvider = '',
  });

  final int songId;
  final MusicSource source;
  final bool available;
  final String url;
  final String proxyUrl;
  final String directUrl;
  final String quality;
  final String resolvedProvider;
  final String reason;
  final List<PlaybackAttempt> attempts;

  /// Primary proxy failsafe: fallback to direct upstream URL if distinct.
  String get fallbackUrl =>
      (directUrl.isNotEmpty && directUrl != url) ? directUrl : '';

  factory PlaybackResult.fromJson(Map<String, dynamic> json) {
    final rawAttempts = json['attempts'];
    final directUrl = json['url']?.toString().trim() ?? '';
    final proxy = json['proxyUrl']?.toString().trim() ?? '';
    // Prefer proxyUrl when present for consistent TLS/Referer/Range playback across iOS & Android.
    final effectiveUrl = proxy.isNotEmpty ? proxy : directUrl;
    return PlaybackResult(
      songId: _asInt(json['songId']),
      source: MusicSourceDetails.fromStorage(json['source']?.toString()),
      available: json['available'] == true,
      url: effectiveUrl,
      proxyUrl: proxy,
      directUrl: directUrl,
      quality: json['quality']?.toString() ?? '',
      resolvedProvider: json['resolvedProvider']?.toString() ?? '',
      reason: json['reason']?.toString() ?? '',
      attempts: rawAttempts is List
          ? rawAttempts
                .whereType<Map<String, dynamic>>()
                .map(PlaybackAttempt.fromJson)
                .toList(growable: false)
          : const <PlaybackAttempt>[],
    );
  }

  PlaybackResult copyWith({
    String? url,
    String? proxyUrl,
    String? directUrl,
  }) => PlaybackResult(
    songId: songId,
    source: source,
    available: available,
    url: url ?? this.url,
    proxyUrl: proxyUrl ?? this.proxyUrl,
    directUrl: directUrl ?? this.directUrl,
    quality: quality,
    resolvedProvider: resolvedProvider,
    reason: reason,
    attempts: attempts,
  );

  String get qualityLabel => formatQualityLabel(quality);

  String get reasonLabel {
    switch (reason) {
      case 'NO_VS':
        return '歌曲缺少播放文件标识';
      case 'NO_PLAYABLE_QUALITY':
        return '当前账号没有可用音质';
      case 'NO_VALID_AUDIO_SOURCE':
        return '当前平台源文件不存在或已下架，请尝试其他版本';
      case 'REQUEST_FAILED':
        return '播放地址请求失败';
      case '':
        return '当前歌曲不可播放';
      default:
        return reason;
    }
  }
}

int _asInt(Object? value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  return int.tryParse(value?.toString() ?? '') ?? 0;
}
