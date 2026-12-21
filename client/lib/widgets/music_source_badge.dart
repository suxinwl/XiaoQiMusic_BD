import 'package:flutter/material.dart';

import '../models/music_source.dart';

/// 歌曲或队列条目上的六平台来源标识徽章。
class MusicSourceBadge extends StatelessWidget {
  const MusicSourceBadge({
    super.key,
    required this.source,
    this.compact = false,
  });

  final MusicSource source;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final color = source.badgeColor;
    return Container(
      key: ValueKey<String>('source-badge-${source.storageValue}'),
      padding: EdgeInsets.symmetric(
        horizontal: compact ? 5 : 7,
        vertical: compact ? 1.5 : 2.5,
      ),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(6),
        border: Border.all(color: color.withValues(alpha: 0.36)),
      ),
      child: Text(
        source.shortLabel,
        style: TextStyle(
          color: color,
          fontSize: compact ? 8.5 : 9.5,
          fontWeight: FontWeight.w700,
          height: 1,
        ),
      ),
    );
  }
}
