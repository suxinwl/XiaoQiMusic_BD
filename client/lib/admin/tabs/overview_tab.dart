import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../local_core/local_admin_api.dart';
import '../../local_core/local_core_service.dart';
import '../../theme/app_theme.dart';
import '../admin_helpers.dart';

/// 本地后台总览页：展示进程内嵌 Go 核心状态、KPI 指标卡片与 24h 解析趋势图。
class AdminOverviewTab extends StatefulWidget {
  const AdminOverviewTab({
    super.key,
    required this.api,
    required this.coreService,
  });

  final LocalAdminApi api;
  final LocalCoreService coreService;

  @override
  State<AdminOverviewTab> createState() => _AdminOverviewTabState();
}

class _AdminOverviewTabState extends State<AdminOverviewTab> {
  bool _loading = true;
  String? _error;
  Map<String, dynamic>? _overview;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final data = await widget.api.getOverview();
      if (!mounted) return;
      setState(() {
        _overview = data;
        _loading = false;
      });
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final status = widget.coreService.status;
    if (_loading && _overview == null) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null && _overview == null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Text('加载总览失败：$_error', style: TextStyle(color: AppColors.error)),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: _load,
              icon: const Icon(Icons.refresh_rounded, size: 16),
              label: const Text('重试'),
            ),
          ],
        ),
      );
    }

    final ov = _overview ?? const <String, dynamic>{};
    final accounts = (ov['accounts'] as Map?) ?? const <String, dynamic>{};
    final sources = (ov['sources'] as Map?) ?? const <String, dynamic>{};
    final lx = (ov['lxScripts'] as Map?) ?? const <String, dynamic>{};
    final resolve = (ov['resolve'] as Map?) ?? const <String, dynamic>{};
    final cache = (ov['cache'] as Map?) ?? const <String, dynamic>{};
    final buckets = (resolve['hourlyBuckets'] as List?) ?? const <dynamic>[];
    final uptimeMin = ((int.tryParse(ov['uptimeSec']?.toString() ?? '') ?? 0) / 60).floor();
    final successRate = (double.tryParse(resolve['successRate']?.toString() ?? '') ?? 0).toStringAsFixed(1);

    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          // Embedded local engine hero card
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(AppRadii.tile),
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: <Color>[
                  AppColors.accent.withValues(alpha: AppColors.isDark ? 0.20 : 0.12),
                  AppColors.accentSecondary.withValues(alpha: AppColors.isDark ? 0.16 : 0.08),
                ],
              ),
              border: Border.all(color: AppColors.accentBorder),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Container(
                      width: 10,
                      height: 10,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: status.running ? AppColors.accent : AppColors.error,
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        '本地内置 Go 音乐引擎（零外部服务器部署）',
                        style: TextStyle(
                          color: AppColors.textPrimary,
                          fontSize: 15,
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ),
                    IconButton(
                      tooltip: '刷新总览',
                      onPressed: _load,
                      icon: const Icon(Icons.refresh_rounded, size: 19),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 6,
                  children: <Widget>[
                    AdminBadge(
                      label: status.running ? '运行中 · 127.0.0.1:${status.port}' : '未启动',
                      color: status.running ? AppColors.accentStrong : AppColors.error,
                    ),
                    AdminBadge(
                      label: 'SQLite · 已运行 $uptimeMin 分钟',
                      color: AppColors.info,
                    ),
                    if (status.platform.isNotEmpty)
                      AdminBadge(label: status.platform, color: AppColors.textSecondary),
                  ],
                ),
                if (status.dbPath.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 10),
                  InkWell(
                    onTap: () => copyAdminText(context, status.dataDir, message: '数据目录路径已复制'),
                    child: Row(
                      children: <Widget>[
                        Icon(Icons.folder_outlined, size: 14, color: AppColors.textMuted),
                        const SizedBox(width: 6),
                        Expanded(
                          child: Text(
                            '本地数据目录：${status.dataDir}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: AppColors.textMuted, fontSize: 11.5),
                          ),
                        ),
                        Icon(Icons.copy_rounded, size: 13, color: AppColors.textMuted),
                      ],
                    ),
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(height: 14),

          // 4 KPI Cards
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = constraints.maxWidth >= 760 ? 4 : 2;
              final spacing = 10.0;
              final itemWidth = (constraints.maxWidth - spacing * (cols - 1)) / cols;
              return Wrap(
                spacing: spacing,
                runSpacing: spacing,
                children: <Widget>[
                  SizedBox(
                    width: itemWidth,
                    child: AdminKpiCard(
                      icon: Icons.badge_outlined,
                      label: '号池有效 / 总绑定账号',
                      value: '${accounts['poolValid'] ?? accounts['valid'] ?? 0} / ${accounts['total'] ?? 0}',
                      meta: '已入号池 ${accounts['poolEnabled'] ?? 0} · 活跃 VIP ${accounts['vip'] ?? 0}',
                    ),
                  ),
                  SizedBox(
                    width: itemWidth,
                    child: AdminKpiCard(
                      icon: Icons.hub_outlined,
                      label: 'HTTP / lxserver 音源',
                      value: '${sources['enabled'] ?? 0} / ${sources['total'] ?? 0}',
                      meta: '健康 ${sources['healthy'] ?? 0} · LX沙箱 ${lx['sandboxEnabled'] == true ? '已启(${lx['enabled'] ?? 0})' : '关闭(安全)'}',
                    ),
                  ),
                  SizedBox(
                    width: itemWidth,
                    child: AdminKpiCard(
                      icon: Icons.speed_rounded,
                      label: '24h 播放解析成功率',
                      value: '$successRate%',
                      meta: '共 ${resolve['total24h'] ?? 0} 次 · 均耗时 ${resolve['avgLatencyMs'] ?? 0} ms',
                    ),
                  ),
                  SizedBox(
                    width: itemWidth,
                    child: AdminKpiCard(
                      icon: Icons.storage_rounded,
                      label: '本地引擎媒体缓存',
                      value: formatBytesCompact(cache['totalBytes']),
                      meta: '音频 ${cache['audioFiles'] ?? 0} · 封面 ${cache['coverFiles'] ?? 0}',
                    ),
                  ),
                ],
              );
            },
          ),
          const SizedBox(height: 14),

          // 24h Bar Chart
          AdminSectionCard(
            title: '24 小时播放解析趋势',
            subtitle: '每 2 小时成功（主色）/ 失败（告警色）解析次数统计',
            child: buckets.isEmpty
                ? Padding(
                    padding: const EdgeInsets.symmetric(vertical: 20),
                    child: Text(
                      '暂无最近 24 小时解析记录',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: AppColors.textMuted, fontSize: 12),
                    ),
                  )
                : _ResolveTrendBars(buckets: buckets),
          ),
        ],
      ),
    );
  }
}

class _ResolveTrendBars extends StatelessWidget {
  const _ResolveTrendBars({required this.buckets});

  final List<dynamic> buckets;

  @override
  Widget build(BuildContext context) {
    int maxTotal = 1;
    for (final item in buckets) {
      if (item is Map) {
        final s = int.tryParse(item['success']?.toString() ?? '') ?? 0;
        final f = int.tryParse(item['failed']?.toString() ?? '') ?? 0;
        maxTotal = math.max(maxTotal, s + f);
      }
    }
    return SizedBox(
      height: 132,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: <Widget>[
          for (final item in buckets)
            if (item is Map)
              Expanded(
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 2),
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: <Widget>[
                      if ((int.tryParse(item['failed']?.toString() ?? '') ?? 0) > 0)
                        Container(
                          height: math.max(
                            4,
                            92 * ((int.tryParse(item['failed']?.toString() ?? '') ?? 0) / maxTotal),
                          ),
                          decoration: BoxDecoration(
                            color: AppColors.error,
                            borderRadius: BorderRadius.circular(4),
                          ),
                        ),
                      if ((int.tryParse(item['success']?.toString() ?? '') ?? 0) > 0)
                        Container(
                          height: math.max(
                            4,
                            92 * ((int.tryParse(item['success']?.toString() ?? '') ?? 0) / maxTotal),
                          ),
                          decoration: BoxDecoration(
                            gradient: AppColors.brandGradient,
                            borderRadius: BorderRadius.circular(4),
                          ),
                        ),
                      const SizedBox(height: 6),
                      Text(
                        (item['hour']?.toString() ?? '').replaceAll(':00', ''),
                        maxLines: 1,
                        style: TextStyle(color: AppColors.textMuted, fontSize: 9.5),
                      ),
                    ],
                  ),
                ),
              ),
        ],
      ),
    );
  }
}
