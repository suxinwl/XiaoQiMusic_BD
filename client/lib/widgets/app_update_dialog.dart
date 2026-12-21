import 'dart:async';

import 'package:flutter/material.dart';

import '../models/app_update.dart';
import '../platform/app_platform.dart';
import '../services/app_update_service.dart';
import '../theme/app_theme.dart';

/// 客户端更新提示与下载进度。
class AppUpdateDialog extends StatefulWidget {
  const AppUpdateDialog({
    super.key,
    required this.update,
    required this.service,
  });

  final AppUpdateInfo update;
  final AppUpdateService service;

  static Future<void> show(
    BuildContext context, {
    required AppUpdateInfo update,
    required AppUpdateService service,
  }) {
    return showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (context) => AppUpdateDialog(update: update, service: service),
    );
  }

  @override
  State<AppUpdateDialog> createState() => _AppUpdateDialogState();
}

class _AppUpdateDialogState extends State<AppUpdateDialog> {
  bool _installing = false;
  double? _progress;
  String? _error;
  String? _notice;

  Future<void> _install() async {
    if (_installing) return;
    setState(() {
      _installing = true;
      _progress = null;
      _error = null;
      _notice = null;
    });
    try {
      final result = await widget.service.downloadAndInstall(
        widget.update,
        onProgress: (progress) {
          if (mounted) setState(() => _progress = progress);
        },
      );
      if (!mounted) return;
      setState(() {
        _installing = false;
        _notice = switch (result.status) {
          UpdateInstallStatus.permissionRequired =>
            '请在系统设置中允许安装未知应用，然后返回这里再次点击安装。',
          UpdateInstallStatus.installerOpened => switch (AppPlatform.current) {
            AppPlatformKind.android => '安装器已打开，请按系统提示完成更新。',
            AppPlatformKind.windows => '安装器已启动，请按提示完成安装。',
            AppPlatformKind.macOS => 'DMG 已打开，请将新版本拖入“应用程序”完成更新。',
            _ => '安装器已启动。',
          },
        };
      });
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _installing = false;
        _error = error.toString();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final update = widget.update;
    return Dialog(
      backgroundColor: Colors.transparent,
      elevation: 0,
      insetPadding: const EdgeInsets.all(20),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 520),
        child: DecoratedBox(
          decoration: appDialogDecoration(),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 22, 24, 22),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Container(
                      width: 44,
                      height: 44,
                      decoration: BoxDecoration(
                        color: AppColors.accentSoft,
                        borderRadius: BorderRadius.circular(14),
                      ),
                      child: Icon(
                        Icons.system_update_alt_rounded,
                        color: AppColors.accentStrong,
                      ),
                    ),
                    const SizedBox(width: 13),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          Text(
                            '发现新版本',
                            style: TextStyle(
                              color: AppColors.textPrimary,
                              fontSize: 20,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            '${update.version} · build ${update.buildNumber}',
                            style: TextStyle(
                              color: AppColors.textMuted,
                              fontSize: 12,
                            ),
                          ),
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: '稍后更新',
                      onPressed: _installing
                          ? null
                          : () => Navigator.of(context).pop(),
                      icon: const Icon(Icons.close_rounded),
                    ),
                  ],
                ),
                if (update.notes.trim().isNotEmpty) ...<Widget>[
                  const SizedBox(height: 18),
                  Container(
                    constraints: const BoxConstraints(maxHeight: 180),
                    padding: const EdgeInsets.all(13),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceRaised,
                      borderRadius: BorderRadius.circular(AppRadii.input),
                      border: Border.all(color: AppColors.border),
                    ),
                    child: SingleChildScrollView(
                      child: Text(
                        update.notes,
                        style: TextStyle(
                          color: AppColors.textSecondary,
                          fontSize: 12,
                          height: 1.55,
                        ),
                      ),
                    ),
                  ),
                ],
                const SizedBox(height: 14),
                Text(
                  '安装包提供 ${update.urls.length} 个下载地址，客户端会依次尝试镜像。',
                  style: TextStyle(
                    color: AppColors.textMuted,
                    fontSize: 11.5,
                  ),
                ),
                if (_installing) ...<Widget>[
                  const SizedBox(height: 14),
                  LinearProgressIndicator(
                    value: _progress,
                    minHeight: 5,
                    borderRadius: BorderRadius.circular(999),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    _progress == null
                        ? '正在下载安装包…'
                        : '正在下载 ${(_progress! * 100).clamp(0, 100).toStringAsFixed(0)}%',
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      color: AppColors.textMuted,
                      fontSize: 11,
                    ),
                  ),
                ],
                if (_notice != null) ...<Widget>[
                  const SizedBox(height: 12),
                  Text(
                    _notice!,
                    style: TextStyle(
                      color: AppColors.accentStrong,
                      fontSize: 12,
                      height: 1.5,
                    ),
                  ),
                ],
                if (_error != null) ...<Widget>[
                  const SizedBox(height: 12),
                  Text(
                    _error!,
                    style: TextStyle(
                      color: AppColors.warning,
                      fontSize: 12,
                      height: 1.5,
                    ),
                  ),
                ],
                const SizedBox(height: 18),
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  children: <Widget>[
                    TextButton(
                      onPressed: _installing
                          ? null
                          : () => Navigator.of(context).pop(),
                      child: const Text('稍后更新'),
                    ),
                    const SizedBox(width: 8),
                    FilledButton.icon(
                      key: const ValueKey<String>('download-app-update'),
                      onPressed: _installing
                          ? null
                          : () => unawaited(_install()),
                      icon: const Icon(Icons.download_rounded, size: 18),
                      label: Text(_installing ? '正在更新…' : '下载并安装'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
