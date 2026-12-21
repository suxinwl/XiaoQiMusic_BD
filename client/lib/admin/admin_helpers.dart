import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/app_theme.dart';

const List<({String id, String label})> kMusicPlatforms =
    <({String id, String label})>[
      (id: 'tx', label: 'QQ音乐'),
      (id: 'wy', label: '网易云'),
      (id: 'kg', label: '酷狗'),
      (id: 'kw', label: '酷我'),
      (id: 'mg', label: '咪咕'),
      (id: 'qs', label: '汽水'),
    ];

String adminSourceLabel(String raw) {
  return switch (raw.trim().toLowerCase()) {
    'tx' || 'qq' => 'QQ音乐',
    'wy' || 'netease' => '网易云',
    'kg' || 'kugou' => '酷狗',
    'kw' || 'kuwo' => '酷我',
    'mg' || 'migu' => '咪咕',
    'qs' || 'qishui' || 'soda' => '汽水',
    _ => raw.isEmpty ? '未知' : raw.toUpperCase(),
  };
}

Color adminSourceColor(String raw) {
  return switch (raw.trim().toLowerCase()) {
    'tx' || 'qq' => const Color(0xFF10B981),
    'wy' || 'netease' => const Color(0xFFEF4444),
    'kg' || 'kugou' => const Color(0xFF3B82F6),
    'kw' || 'kuwo' => const Color(0xFFF59E0B),
    'mg' || 'migu' => const Color(0xFFEC4899),
    'qs' || 'qishui' || 'soda' => const Color(0xFF06B6D4),
    _ => AppColors.accent,
  };
}

String formatUnixTime(dynamic rawTs) {
  final ts = int.tryParse(rawTs?.toString() ?? '') ?? 0;
  if (ts <= 0) return '—';
  final dt = DateTime.fromMillisecondsSinceEpoch(ts * 1000).toLocal();
  String two(int n) => n.toString().padLeft(2, '0');
  return '${dt.year}-${two(dt.month)}-${two(dt.day)} ${two(dt.hour)}:${two(dt.minute)}';
}

String formatVipExpiry(dynamic rawTs) {
  final ts = int.tryParse(rawTs?.toString() ?? '') ?? 0;
  if (ts <= 0) return '';
  final dt = DateTime.fromMillisecondsSinceEpoch(ts * 1000).toLocal();
  final now = DateTime.now();
  String two(int n) => n.toString().padLeft(2, '0');
  final dateStr = '${dt.year}-${two(dt.month)}-${two(dt.day)} ${two(dt.hour)}:${two(dt.minute)}';
  return dt.isBefore(now) ? '已到期 ($dateStr)' : '有效期至 $dateStr';
}

bool isAccountVipActive(Map<String, dynamic> acc) {
  if (acc['loginValid'] != true) return false;
  final level = int.tryParse(acc['vipLevel']?.toString() ?? '') ?? 0;
  if (level <= 0) return false;
  final exp = int.tryParse(acc['vipExpiresAt']?.toString() ?? '') ?? 0;
  if (exp > 0 && exp <= DateTime.now().millisecondsSinceEpoch ~/ 1000) {
    return false;
  }
  return true;
}

String formatBytesCompact(dynamic rawBytes) {
  final bytes = double.tryParse(rawBytes?.toString() ?? '') ?? 0;
  if (bytes >= 1024 * 1024 * 1024) {
    return '${(bytes / (1024 * 1024 * 1024)).toStringAsFixed(2)} GB';
  }
  if (bytes >= 1024 * 1024) {
    return '${(bytes / (1024 * 1024)).toStringAsFixed(2)} MB';
  }
  if (bytes >= 1024) {
    return '${(bytes / 1024).toStringAsFixed(1)} KB';
  }
  return '${bytes.round()} B';
}

Future<void> copyAdminText(
  BuildContext context,
  String text, {
  String message = '已复制到剪贴板',
}) async {
  await Clipboard.setData(ClipboardData(text: text));
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));
}

void showAdminSnack(BuildContext context, String message, {bool isError = false}) {
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text(message),
        backgroundColor: isError ? AppColors.error : null,
      ),
    );
}

class AdminSectionCard extends StatelessWidget {
  const AdminSectionCard({
    super.key,
    required this.title,
    this.subtitle,
    this.trailing,
    required this.child,
  });

  final String title;
  final String? subtitle;
  final Widget? trailing;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: appPanelDecoration(radius: AppRadii.tile),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      title,
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 15,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    if (subtitle != null && subtitle!.isNotEmpty) ...<Widget>[
                      const SizedBox(height: 4),
                      Text(
                        subtitle!,
                        style: TextStyle(
                          color: AppColors.textMuted,
                          fontSize: 12,
                          height: 1.45,
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              if (trailing != null) ...<Widget>[
                const SizedBox(width: 10),
                trailing!,
              ],
            ],
          ),
          const SizedBox(height: 14),
          child,
        ],
      ),
    );
  }
}

class AdminBadge extends StatelessWidget {
  const AdminBadge({
    super.key,
    required this.label,
    required this.color,
  });

  final String label;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: color.withValues(alpha: 0.38)),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: color,
          fontSize: 11,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
  }
}

class AdminKpiCard extends StatelessWidget {
  const AdminKpiCard({
    super.key,
    required this.label,
    required this.value,
    required this.meta,
    this.icon,
  });

  final String label;
  final String value;
  final String meta;
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: appPanelDecoration(radius: AppRadii.tile),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              if (icon != null) ...<Widget>[
                Icon(icon, size: 15, color: AppColors.accentStrong),
                const SizedBox(width: 6),
              ],
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: AppColors.textMuted,
                    fontSize: 11.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: 21,
              fontWeight: FontWeight.w900,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            meta,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: AppColors.textSecondary,
              fontSize: 11,
              height: 1.35,
            ),
          ),
        ],
      ),
    );
  }
}
