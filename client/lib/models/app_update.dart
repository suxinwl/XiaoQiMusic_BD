/// 后端返回的客户端版本信息。
class AppUpdateInfo {
  const AppUpdateInfo({
    required this.available,
    required this.version,
    required this.buildNumber,
    required this.notes,
    required this.urls,
    this.publishedAt,
  });

  factory AppUpdateInfo.fromJson(Map<String, dynamic> json) {
    final rawURLs = json['urls'];
    return AppUpdateInfo(
      available: json['available'] == true,
      version: json['version']?.toString() ?? '',
      buildNumber: (json['buildNumber'] as num?)?.toInt() ?? 0,
      notes: json['notes']?.toString() ?? '',
      urls: rawURLs is List
          ? rawURLs
                .map((item) => item.toString().trim())
                .where((item) => item.isNotEmpty)
                .toList(growable: false)
          : const <String>[],
      publishedAt: DateTime.tryParse(json['publishedAt']?.toString() ?? ''),
    );
  }

  final bool available;
  final String version;
  final int buildNumber;
  final String notes;
  final List<String> urls;
  final DateTime? publishedAt;
}
