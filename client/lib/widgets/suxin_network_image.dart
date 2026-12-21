import 'package:flutter/material.dart';

import '../api/origin_pool.dart';

/// 为子树中的网络图片组件注入官方双路对端回退 URL 解析器。
class MusicMediaFallbackScope extends InheritedWidget {
  const MusicMediaFallbackScope({
    super.key,
    required this.fallbackResolver,
    required super.child,
  });

  final String? Function(String url) fallbackResolver;

  static MusicMediaFallbackScope? maybeOf(BuildContext context) {
    return context.dependOnInheritedWidgetOfExactType<MusicMediaFallbackScope>();
  }

  @override
  bool updateShouldNotify(MusicMediaFallbackScope oldWidget) =>
      fallbackResolver != oldWidget.fallbackResolver;
}

/// 支持官方双路主备对端自动重试一次的网络图片组件（用于 /media/cover 代理封面、登录二维码与头像）。
class SuxinNetworkImage extends StatefulWidget {
  const SuxinNetworkImage({
    super.key,
    required this.url,
    this.imageKey,
    this.width,
    this.height,
    this.fit,
    this.filterQuality = FilterQuality.low,
    this.color,
    this.colorBlendMode,
    this.gaplessPlayback = false,
    this.fallbackUrlResolver,
    this.placeholderBuilder,
    this.errorBuilder,
  });

  final String url;
  final Key? imageKey;
  final double? width;
  final double? height;
  final BoxFit? fit;
  final FilterQuality filterQuality;
  final Color? color;
  final BlendMode? colorBlendMode;
  final bool gaplessPlayback;
  final String? Function(String url)? fallbackUrlResolver;
  final WidgetBuilder? placeholderBuilder;
  final ImageErrorWidgetBuilder? errorBuilder;

  @override
  State<SuxinNetworkImage> createState() => _SuxinNetworkImageState();
}

class _SuxinNetworkImageState extends State<SuxinNetworkImage> {
  bool _triedFallback = false;

  @override
  void didUpdateWidget(covariant SuxinNetworkImage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.url != widget.url) {
      _triedFallback = false;
    }
  }

  String? _resolveFallbackUrl(BuildContext context, String rawUrl) {
    final resolver =
        widget.fallbackUrlResolver ??
        MusicMediaFallbackScope.maybeOf(context)?.fallbackResolver ??
        OriginPool.defaultFallbackUrlFor;
    return resolver(rawUrl);
  }

  @override
  Widget build(BuildContext context) {
    final primaryUrl = widget.url.trim();
    final fallbackUrl = _resolveFallbackUrl(context, primaryUrl)?.trim() ?? '';
    final effectiveUrl =
        _triedFallback && fallbackUrl.isNotEmpty && fallbackUrl != primaryUrl
        ? fallbackUrl
        : primaryUrl;

    return KeyedSubtree(
      key: ValueKey<String>(
        _triedFallback ? 'fallback:$effectiveUrl' : 'primary:$effectiveUrl',
      ),
      child: Image.network(
        effectiveUrl,
        key: widget.imageKey,
        width: widget.width,
        height: widget.height,
        fit: widget.fit,
        filterQuality: widget.filterQuality,
        color: widget.color,
        colorBlendMode: widget.colorBlendMode,
        gaplessPlayback: widget.gaplessPlayback,
        errorBuilder: (ctx, error, stackTrace) {
          if (!_triedFallback &&
              fallbackUrl.isNotEmpty &&
              fallbackUrl != primaryUrl) {
            WidgetsBinding.instance.addPostFrameCallback((_) {
              if (mounted && !_triedFallback) {
                setState(() => _triedFallback = true);
              }
            });
            if (widget.placeholderBuilder != null) {
              return widget.placeholderBuilder!(ctx);
            }
            return SizedBox(width: widget.width, height: widget.height);
          }
          if (widget.errorBuilder != null) {
            return widget.errorBuilder!(ctx, error, stackTrace);
          }
          return SizedBox(width: widget.width, height: widget.height);
        },
      ),
    );
  }
}
