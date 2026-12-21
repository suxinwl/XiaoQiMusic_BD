import 'package:flutter/material.dart';

/// 当前客户端支持的六大音乐平台。
enum MusicSource { qq, netease, kuwo, kugou, migu, soda }

/// 平台在存储、接口和界面中的稳定表示。
extension MusicSourceDetails on MusicSource {
  /// 后端和 SQLite 使用的稳定值（与后端 /api/* 协议对齐）。
  String get storageValue => switch (this) {
    MusicSource.qq => 'qq',
    MusicSource.netease => 'netease',
    MusicSource.kuwo => 'kw',
    MusicSource.kugou => 'kg',
    MusicSource.migu => 'mg',
    MusicSource.soda => 'qs',
  };

  /// 发现页 /api/v1/discover/* 使用的短平台代码。
  String get discoverCode => switch (this) {
    MusicSource.qq => 'tx',
    MusicSource.netease => 'wy',
    MusicSource.kuwo => 'kw',
    MusicSource.kugou => 'kg',
    MusicSource.migu => 'mg',
    MusicSource.soda => 'qs',
  };

  /// 完整平台名称。
  String get label => switch (this) {
    MusicSource.qq => 'QQ 音乐',
    MusicSource.netease => '网易云音乐',
    MusicSource.kuwo => '酷我音乐',
    MusicSource.kugou => '酷狗音乐',
    MusicSource.migu => '咪咕音乐',
    MusicSource.soda => '汽水音乐',
  };

  /// 紧凑平台名称。
  String get shortLabel => switch (this) {
    MusicSource.qq => 'QQ',
    MusicSource.netease => '网易云',
    MusicSource.kuwo => '酷我',
    MusicSource.kugou => '酷狗',
    MusicSource.migu => '咪咕',
    MusicSource.soda => '汽水',
  };

  /// 音频、MV 和下载请求使用的来源站点。
  String get referer => switch (this) {
    MusicSource.qq => 'https://y.qq.com/',
    MusicSource.netease => 'https://music.163.com/',
    MusicSource.kuwo => 'https://www.kuwo.cn/',
    MusicSource.kugou => 'https://www.kugou.com/',
    MusicSource.migu => 'https://music.migu.cn/',
    MusicSource.soda => 'https://music.douyin.com/',
  };

  /// 头像资料为空时使用的占位文字。
  String get avatarFallbackText => switch (this) {
    MusicSource.qq => 'Q',
    MusicSource.netease => '网',
    MusicSource.kuwo => '我',
    MusicSource.kugou => '狗',
    MusicSource.migu => '咪',
    MusicSource.soda => '汽',
  };

  /// 平台品牌色（用于徽章展示）。
  Color get badgeColor => switch (this) {
    MusicSource.qq => const Color(0xFF10B981),
    MusicSource.netease => const Color(0xFFF43F5E),
    MusicSource.kuwo => const Color(0xFFF59E0B),
    MusicSource.kugou => const Color(0xFF3B82F6),
    MusicSource.migu => const Color(0xFF8B5CF6),
    MusicSource.soda => const Color(0xFF06B6D4),
  };

  /// 是否支持 App 扫码登录（酷我与咪咕 v5 官方网页端均已取消扫码，统一采用短信/密码/Cookie 登录）。
  bool get supportsQrLogin =>
      this != MusicSource.kuwo && this != MusicSource.migu;

  /// 是否支持短信验证码登录（酷我 / 咪咕 / 酷狗 / 网易云）。
  bool get supportsSmsLogin =>
      this == MusicSource.kuwo ||
      this == MusicSource.migu ||
      this == MusicSource.kugou ||
      this == MusicSource.netease;

  /// 是否支持账号密码登录（酷我 / 咪咕）。
  bool get supportsPasswordLogin =>
      this == MusicSource.kuwo || this == MusicSource.migu;

  /// 扫码弹窗使用的手机 App 名称。
  String get qrAppName => switch (this) {
    MusicSource.qq => '手机 QQ',
    MusicSource.netease => '网易云音乐 App',
    MusicSource.kugou => '酷狗音乐 App',
    MusicSource.migu => '咪咕音乐 App',
    MusicSource.kuwo => '酷我音乐',
    MusicSource.soda => '汽水音乐 App',
  };

  /// 移动端保存二维码后一键唤起对应官方 App 的 URL Scheme 候选。
  List<String> get appLaunchSchemes => switch (this) {
    MusicSource.qq => const <String>['mqq://', 'qqmusic://'],
    MusicSource.netease => const <String>['orpheus://', 'orpheuswidget://'],
    MusicSource.kugou => const <String>['kugouURL://', 'kugou://'],
    MusicSource.soda => const <String>['luna://', 'snssdk1128://'],
    MusicSource.kuwo => const <String>['kuwo://'],
    MusicSource.migu => const <String>['migumusic://'],
  };

  /// Android 兜底按包名唤起对应官方 App。
  List<String> get androidLaunchPackages => switch (this) {
    MusicSource.qq => const <String>[
      'com.tencent.mobileqq',
      'com.tencent.qqmusic',
    ],
    MusicSource.netease => const <String>['com.netease.cloudmusic'],
    MusicSource.kugou => const <String>['com.kugou.android'],
    MusicSource.soda => const <String>[
      'com.luna.music',
      'com.ss.android.ugc.aweme',
    ],
    MusicSource.kuwo => const <String>['cn.kuwo.player'],
    MusicSource.migu => const <String>['cmccwm.mobilemusic'],
  };

  /// 从数据库或接口字段恢复平台；兼容 tx/wy/kw/kg/mg/qs 别名。
  static MusicSource fromStorage(String? value) {
    return switch (value?.trim().toLowerCase()) {
      'qq' || 'tx' || 'qqmusic' => MusicSource.qq,
      'netease' || 'wy' || '163' => MusicSource.netease,
      'kw' || 'kuwo' => MusicSource.kuwo,
      'kg' || 'kugou' => MusicSource.kugou,
      'mg' || 'migu' => MusicSource.migu,
      'qs' || 'qishui' || 'soda' || 'douyin' => MusicSource.soda,
      _ => throw FormatException('无效的音乐平台: ${value ?? ''}'),
    };
  }
}
