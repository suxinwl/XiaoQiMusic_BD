import 'music_source.dart';

/// 搜索结果或歌曲详情中的一首歌曲（兼容 QQ/网易云数字 ID 及酷我/酷狗/咪咕字符串 ID/Hash）。
class Song {
  /// 创建歌曲模型。
  const Song({
    required this.id,
    required this.source,
    required this.mid,
    required this.name,
    required this.artists,
    required this.album,
    required this.albumMid,
    required this.coverUrl,
    required this.durationSeconds,
    required this.hasMv,
    this.rawId = '',
    this.mvVid = '',
    this.availableQualities = const <String>[],
  });

  /// 歌曲数字 ID（非纯数字平台如酷狗 Hash 时为稳定正整数哈希或 0）。
  final int id;

  /// 平台原始歌曲 ID（如数字 ID、酷我 RID、酷狗 Hash、咪咕 CopyrightID）。
  final String rawId;

  /// 歌曲所属平台。
  final MusicSource source;

  /// 歌曲 MID / Hash。
  final String mid;

  /// 歌曲名。
  final String name;

  /// 歌手名列表。
  final List<String> artists;

  /// 专辑名。
  final String album;

  /// 专辑 MID。
  final String albumMid;

  /// 专辑封面 URL。
  final String coverUrl;

  /// 歌曲时长，单位为秒。
  final int durationSeconds;

  /// 是否有关联 MV。
  final bool hasMv;

  /// 平台 MV 标识；为空表示没有关联 MV。
  final String mvVid;

  /// 歌曲详情接口返回的可用音质。
  final List<String> availableQualities;

  /// 规范化平台歌曲标识（用于 API 请求与本地持久化）。
  String get trackId {
    final r = rawId.trim();
    if (r.isNotEmpty) return r;
    if (mid.trim().isNotEmpty && id <= 0) return mid.trim();
    return '$id';
  }

  /// 从后端 JSON 创建歌曲模型。
  factory Song.fromJson(Map<String, dynamic> json) {
    final rawArtists = json['artists'];
    final rawQualities = json['availableQualities'];
    final idStr = _asString(json['id']).trim();
    final midStr = _asString(json['mid']).trim();
    final numeric = int.tryParse(idStr) ?? _stableIdHash(idStr.isNotEmpty ? idStr : midStr);
    return Song(
      id: numeric,
      rawId: idStr.isNotEmpty ? idStr : (midStr.isNotEmpty ? midStr : '$numeric'),
      source: MusicSourceDetails.fromStorage(json['source']?.toString()),
      mid: midStr,
      name: _asString(json['name']),
      artists: rawArtists is List
          ? rawArtists
                .map((artist) => artist.toString())
                .where((artist) => artist.isNotEmpty)
                .toList(growable: false)
          : const <String>[],
      album: _asString(json['album']),
      albumMid: _asString(json['albumMid']),
      coverUrl: _asString(json['coverUrl']),
      durationSeconds: _asInt(json['durationSeconds']),
      hasMv: json['hasMv'] == true,
      mvVid: _asString(json['mvVid']),
      availableQualities: rawQualities is List
          ? rawQualities
                .map((quality) => quality.toString())
                .where((quality) => quality.isNotEmpty)
                .toList(growable: false)
          : const <String>[],
    );
  }

  /// 序列化到本地 SQLite 缓存，确保重启后酷我/酷狗/咪咕曲目依然完整显示。
  Map<String, dynamic> toCacheJson() => <String, dynamic>{
    'id': trackId,
    'source': source.storageValue,
    'mid': mid,
    'name': name,
    'artists': artists,
    'album': album,
    'albumMid': albumMid,
    'coverUrl': coverUrl,
    'durationSeconds': durationSeconds,
    'hasMv': hasMv,
    'mvVid': mvVid,
    'availableQualities': availableQualities,
  };

  /// 为暂时无法取得元数据的本地歌单项创建占位歌曲。
  factory Song.placeholder(
    int id, {
    required MusicSource source,
    String? rawId,
  }) {
    final effectiveRaw = (rawId != null && rawId.trim().isNotEmpty)
        ? rawId.trim()
        : '$id';
    return Song(
      id: id > 0 ? id : _stableIdHash(effectiveRaw),
      rawId: effectiveRaw,
      source: source,
      mid: effectiveRaw,
      name: '歌曲 $effectiveRaw',
      artists: const <String>[],
      album: '',
      albumMid: '',
      coverUrl: '',
      durationSeconds: 0,
      hasMv: false,
      mvVid: '',
    );
  }

  /// 复制歌曲并替换可变字段。
  Song copyWith({
    MusicSource? source,
    String? rawId,
    String? mid,
    String? name,
    List<String>? artists,
    String? album,
    String? albumMid,
    String? coverUrl,
    int? durationSeconds,
    bool? hasMv,
    String? mvVid,
    List<String>? availableQualities,
  }) {
    return Song(
      id: id,
      rawId: rawId ?? this.rawId,
      source: source ?? this.source,
      mid: mid ?? this.mid,
      name: name ?? this.name,
      artists: artists ?? this.artists,
      album: album ?? this.album,
      albumMid: albumMid ?? this.albumMid,
      coverUrl: coverUrl ?? this.coverUrl,
      durationSeconds: durationSeconds ?? this.durationSeconds,
      hasMv: hasMv ?? this.hasMv,
      mvVid: mvVid ?? this.mvVid,
      availableQualities: availableQualities ?? this.availableQualities,
    );
  }

  /// 用分隔符连接的歌手展示文本。
  String get artistText => artists.isEmpty ? '未知歌手' : artists.join(' / ');

  /// 歌曲时长。
  Duration get duration => Duration(seconds: durationSeconds);

  /// 跨平台唯一键。
  String get mediaKey => '${source.storageValue}:$trackId';
}

int _stableIdHash(String value) {
  if (value.isEmpty) return 0;
  var hash = 2166136261;
  for (final code in value.codeUnits) {
    hash ^= code;
    hash = (hash * 16777619) & 0x7FFFFFFF;
  }
  return hash == 0 ? 1 : hash;
}

int _asInt(Object? value) {
  if (value is int) return value;
  if (value is num) return value.toInt();
  return int.tryParse(value?.toString() ?? '') ?? 0;
}

String _asString(Object? value) => value?.toString() ?? '';
