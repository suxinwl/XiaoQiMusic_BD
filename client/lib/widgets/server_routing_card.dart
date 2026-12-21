import 'package:flutter/material.dart';

import '../api/origin_pool.dart';
import '../theme/app_theme.dart';

/// 官方双路主备节点测速、一键切节点与路由策略切换卡片（手机端「我的」与桌面端「设置」共用）。
class ServerRoutingCard extends StatelessWidget {
  const ServerRoutingCard({
    super.key,
    required this.pool,
    required this.routingMode,
    required this.nodeStatuses,
    required this.probingNodes,
    required this.onProbeNodes,
    required this.onSwitchNode,
    required this.onSelectRoutingMode,
    this.syncingRouting = false,
    this.onSyncCloudRouting,
    this.onEditServerUrl,
    this.onResetToCloud,
  });

  final OriginPool pool;
  final OriginRoutingMode routingMode;
  final List<ServerNodeStatus> nodeStatuses;
  final bool probingNodes;
  final VoidCallback onProbeNodes;
  final ValueChanged<String> onSwitchNode;
  final ValueChanged<OriginRoutingMode> onSelectRoutingMode;
  final bool syncingRouting;
  final VoidCallback? onSyncCloudRouting;
  final VoidCallback? onEditServerUrl;
  final VoidCallback? onResetToCloud;

  @override
  Widget build(BuildContext context) {
    final nodes = pool.officialNodes;
    return Container(
      key: const ValueKey<String>('server-routing-card'),
      padding: const EdgeInsets.all(15),
      decoration: appPanelDecoration(radius: AppRadii.tile),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(Icons.bolt_rounded, size: 18, color: AppColors.accentStrong),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(
                      '官方双路节点与自动容灾',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textPrimary,
                        fontSize: 14,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '当前：${pool.activeNodeLabel}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: AppColors.textMuted,
                        fontSize: 11.5,
                      ),
                    ),
                  ],
                ),
              ),
              TextButton.icon(
                key: const ValueKey<String>('dual-route-probe-btn'),
                onPressed: probingNodes ? null : onProbeNodes,
                icon: probingNodes
                    ? const SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.speed_rounded, size: 16),
                label: Text(probingNodes ? '测速中' : '测速'),
              ),
            ],
          ),
          const SizedBox(height: 10),
          for (var i = 0; i < nodes.length; i++) ...<Widget>[
            _buildNodeTile(nodes[i], i),
            const SizedBox(height: 8),
          ],
          const SizedBox(height: 4),
          Text(
            '路由策略（官方节点内切换免重新登录）',
            style: TextStyle(
              color: AppColors.textPrimary,
              fontSize: 12.5,
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 8),
          for (final mode in OriginRoutingMode.values) ...<Widget>[
            _buildModeTile(mode),
            if (mode != OriginRoutingMode.values.last)
              const SizedBox(height: 8),
          ],
          if (onSyncCloudRouting != null ||
              onEditServerUrl != null ||
              onResetToCloud != null) ...<Widget>[
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: <Widget>[
                if (onSyncCloudRouting != null)
                  OutlinedButton.icon(
                    key: const ValueKey<String>('sync-cloud-routing-btn'),
                    onPressed: syncingRouting ? null : onSyncCloudRouting,
                    icon: syncingRouting
                        ? const SizedBox(
                            width: 13,
                            height: 13,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.cloud_sync_rounded, size: 15),
                    label: Text(
                      syncingRouting ? '同步中…' : '同步云端域名',
                      style: const TextStyle(fontSize: 12),
                    ),
                  ),
                if (onEditServerUrl != null && pool.allowClientOverride)
                  OutlinedButton.icon(
                    key: const ValueKey<String>('edit-custom-server-btn'),
                    onPressed: onEditServerUrl,
                    icon: const Icon(Icons.edit_location_alt_rounded, size: 15),
                    label: const Text(
                      '修改 / 局域网直连',
                      style: TextStyle(fontSize: 12),
                    ),
                  ),
                if (onResetToCloud != null && pool.manualOverride)
                  TextButton.icon(
                    key: const ValueKey<String>('reset-cloud-routing-btn'),
                    onPressed: onResetToCloud,
                    icon: const Icon(Icons.restore_rounded, size: 15),
                    label: const Text(
                      '恢复云端托管',
                      style: TextStyle(fontSize: 12),
                    ),
                  ),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildNodeTile(
    ({String origin, String label, bool isPrimary}) node,
    int index,
  ) {
    ServerNodeStatus? status;
    for (final item in nodeStatuses) {
      if (item.origin == node.origin) {
        status = item;
        break;
      }
    }
    final active = pool.activeOrigin == node.origin;
    final latencyText = status == null
        ? '待测速'
        : (status.reachable ? '${status.latencyMs} ms' : '不可达');
    final latencyColor = status == null
        ? AppColors.textMuted
        : (status.reachable ? AppColors.accentStrong : AppColors.error);
    final nodeKey = index == 0
        ? 'primary'
        : (index == 1 ? 'backup' : 'tertiary-$index');
    return Container(
      key: ValueKey<String>('server-node-$nodeKey'),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: active ? AppColors.accentSoft : AppColors.surfaceRaised,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(
          color: active ? AppColors.accentBorder : AppColors.border,
        ),
      ),
      child: Row(
        children: <Widget>[
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  '${node.label}${active ? ' · 当前使用' : ''}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: AppColors.textPrimary,
                    fontSize: 12.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  node.origin,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: AppColors.textMuted, fontSize: 11),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Text(
            latencyText,
            style: TextStyle(
              color: latencyColor,
              fontSize: 11.5,
              fontWeight: FontWeight.w700,
            ),
          ),
          if (!active) ...<Widget>[
            const SizedBox(width: 8),
            FilledButton.tonal(
              key: ValueKey<String>('switch-node-$nodeKey'),
              onPressed: () => onSwitchNode(node.origin),
              style: FilledButton.styleFrom(
                visualDensity: VisualDensity.compact,
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
              ),
              child: const Text('切换', style: TextStyle(fontSize: 12)),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildModeTile(OriginRoutingMode mode) {
    final selected = routingMode == mode;
    return InkWell(
      key: ValueKey<String>('routing-mode-${mode.id}'),
      borderRadius: BorderRadius.circular(12),
      onTap: () => onSelectRoutingMode(mode),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: selected ? AppColors.accentSoft : AppColors.surfaceRaised,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(
            color: selected ? AppColors.accentBorder : AppColors.border,
          ),
        ),
        child: Row(
          children: <Widget>[
            Icon(
              selected
                  ? Icons.radio_button_checked_rounded
                  : Icons.radio_button_off_rounded,
              color: selected ? AppColors.accentStrong : AppColors.textMuted,
              size: 19,
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    mode.label,
                    style: TextStyle(
                      color: AppColors.textPrimary,
                      fontSize: 12.5,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    mode.description,
                    style: TextStyle(
                      color: AppColors.textMuted,
                      fontSize: 11,
                      height: 1.35,
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
