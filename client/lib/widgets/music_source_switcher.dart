import 'package:flutter/material.dart';

import '../models/client_account.dart';
import '../models/music_source.dart';
import '../theme/app_theme.dart';

/// 六平台横向切换控件（QQ / 网易云 / 酷我 / 酷狗 / 咪咕 / 汽水），匹配管理台双轴主题配色。
class MusicSourceSwitcher extends StatelessWidget {
  const MusicSourceSwitcher({
    super.key,
    required this.selected,
    this.qqAccount,
    this.neteaseAccount,
    this.accountsBySource = const <MusicSource, ClientAccountSession?>{},
    required this.onChanged,
    this.compact = false,
  });

  final MusicSource selected;
  final ClientAccountSession? qqAccount;
  final ClientAccountSession? neteaseAccount;
  final Map<MusicSource, ClientAccountSession?> accountsBySource;
  final ValueChanged<MusicSource> onChanged;
  final bool compact;

  ClientAccountSession? _accountFor(MusicSource src) {
    if (accountsBySource.containsKey(src)) return accountsBySource[src];
    if (src == MusicSource.qq) return qqAccount;
    if (src == MusicSource.netease) return neteaseAccount;
    return null;
  }

  IconData _iconFor(MusicSource src) => switch (src) {
    MusicSource.qq => Icons.music_note_rounded,
    MusicSource.netease => Icons.cloud_rounded,
    MusicSource.kuwo => Icons.graphic_eq_rounded,
    MusicSource.kugou => Icons.headphones_rounded,
    MusicSource.migu => Icons.radio_rounded,
    MusicSource.soda => Icons.water_drop_rounded,
  };

  @override
  Widget build(BuildContext context) {
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Container(
        key: const ValueKey<String>('music-source-switcher'),
        padding: const EdgeInsets.all(3.5),
        decoration: BoxDecoration(
          color: AppColors.surface,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: AppColors.border),
          boxShadow: <BoxShadow>[
            BoxShadow(
              color: AppColors.shadowSoft,
              blurRadius: 10,
              offset: const Offset(0, 3),
            ),
          ],
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            for (final source in MusicSource.values)
              _buildSource(source: source, account: _accountFor(source)),
          ],
        ),
      ),
    );
  }

  Widget _buildSource({
    required MusicSource source,
    required ClientAccountSession? account,
  }) {
    final active = selected == source;
    return Semantics(
      button: true,
      selected: active,
      label: '切换到${source.label}',
      child: InkWell(
        key: ValueKey<String>('music-source-${source.storageValue}'),
        onTap: () => onChanged(source),
        borderRadius: BorderRadius.circular(10),
        child: AnimatedContainer(
          duration: AppDurations.fast,
          padding: EdgeInsets.symmetric(
            horizontal: compact ? 10 : 12,
            vertical: compact ? 7 : 8,
          ),
          decoration: BoxDecoration(
            color: active ? AppColors.accent : Colors.transparent,
            borderRadius: BorderRadius.circular(10),
            boxShadow: active
                ? <BoxShadow>[
                    BoxShadow(
                      color: AppColors.accent.withValues(alpha: 0.28),
                      blurRadius: 10,
                      offset: const Offset(0, 3),
                    ),
                  ]
                : null,
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Icon(
                _iconFor(source),
                size: compact ? 14 : 15,
                color: active ? AppColors.accentOn : AppColors.textMuted,
              ),
              const SizedBox(width: 4.5),
              Text(
                source.shortLabel,
                style: TextStyle(
                  color: active ? AppColors.accentOn : AppColors.textSecondary,
                  fontSize: compact ? 11.5 : 12,
                  fontWeight: FontWeight.w700,
                ),
              ),
              if (account?.canSwitch == true) ...<Widget>[
                const SizedBox(width: 4.5),
                Container(
                  width: 5,
                  height: 5,
                  decoration: BoxDecoration(
                    color: active ? AppColors.accentOn : AppColors.accent,
                    shape: BoxShape.circle,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
