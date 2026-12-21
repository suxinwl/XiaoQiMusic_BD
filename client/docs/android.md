# Android 端说明（小柒音乐·本地版）

## 当前状态

**小柒音乐·本地版（XiaoQiMusic Local）** Android 端包名与命名空间统一为 `com.xiaoqi.music`（可与服务端版共存安装），最低支持 Android 7.0（API 24），面向 Android 手机与 Android Pad 双形态自适应，内置三架构 Go 音乐核心（`arm64-v8a` / `armeabi-v7a` / `x86_64`，启用 16KB 页对齐），**无需外部服务器或 `adb reverse` 转发**。

## 核心能力

- **零服务器内置引擎**：进程启动时加载 `jniLibs/<abi>/libxiaoqi_core.so`，自动监听 `127.0.0.1:<随机端口>`，所有 `/admin/xiaoqimusic/*` 接口强制校验随机运行期令牌（未授权返回 `401`），首次启动自动种子 12 个六平台健康零 JS 源。
- **手机 / 平板自适应布局**：
  - 手机端（`shortestSide < 600dp`）：保留 4-Tab 沉浸式移动布局（发现 / 搜索 / 曲库 / 我的）、极光 MiniPlayer 与全屏黑胶逐字歌词页。
  - Android Pad（`shortestSide >= 600dp` 且 `width >= 720dp`）：自动切换为 2 栏（竖屏）或 3 栏（横屏）PC 工作台 + 单行桌面播放器栏。
- **后台播放与媒体控制**：`just_audio` / ExoPlayer + `audio_service` 前台媒体服务，支持锁屏/通知栏切歌、耳机与系统音频焦点管理、播放期 Wi-Fi/WakeLock 守护。
- **系统悬浮歌词**：支持拖动、缩放字号、一键锁屏穿透与通知栏关闭；开启前主动检查悬浮窗与通知权限引导。
- **原生后台配置中心**：支持六平台号池、VIP 体验卡、可自定义路径的远端零 JS 同步（GitHub Raw / jsDelivr）与实时探活、LX 脚本预审计沙箱、解析诊断与 `.xqbackup` 口令加密迁移。
- **本地曲库与 SAF 导出**：本地歌单与最近播放持久化于应用私有 SQLite；歌曲下载先写入应用缓存（`XiaoQiMusic` 目录）再通过 `xiaoqi_music/file_export` 通道调用 Android Storage Access Framework 由用户选择保存位置。

## 开发与构建环境

- Flutter stable `3.47.9+` / Dart `3.13.4+`
- Go `1.24+`（启用 CGO）+ Android NDK `28.2.13676358`
- Android SDK Platform 36、Build Tools 36.0.0、JDK 17+

## 构建与正式签名

> 正式发布版 APK 强制校验固定 Release Keystore 凭据（读取 `SUXIN_ENV_DIR/xiaoqi-music-local-signing.json` 或 `ANDROID_LOCAL_KEYSTORE_*` 环境变量），签名缺失时构建会直接中断，绝不回退为 debug 签名。

在仓库根目录执行：

```powershell
# 1. 编译三架构 libxiaoqi_core.so 并拷贝至 client/android/app/src/main/jniLibs/
.\scripts\build-core-android.ps1

# 2. 运行客户端静态检查与单元测试
cd client
flutter pub get
flutter analyze --no-fatal-infos --no-fatal-warnings
flutter test

# 3. 打包三架构正式签名 APK（产物输出至 SUXIN_ARTIFACT_ROOT\XiaoQiMusic_BD）
cd ..
.\scripts\build-android-apk.ps1
```

## 真机 / 模拟器覆盖安装

使用指定设备序列号覆盖安装（严禁卸载或清空用户数据）：

```powershell
adb -s <DEVICE_SERIAL> install -r XiaoQiMusic_Local_V1.0.0.apk
adb -s <DEVICE_SERIAL> shell monkey -p com.xiaoqi.music -c android.intent.category.LAUNCHER 1
```

## 数据与隐私

- 内嵌核心数据库（`xiaoqi_core.sqlite3`）与客户端曲库（`xiaoqi_music/library.sqlite3`）均存储于应用私有目录，凭据使用 AES-256-GCM 加密。
- `android:allowBackup="false"` 已显式关闭，避免云端自动备份私密凭据与本地数据库。
- 跨设备迁移仅在用户主动设置口令时通过 `.xqbackup`（PBKDF2-SHA256 + AES-256-GCM）导出。

## 常见问题排查

- **后台播放被系统终止**：请在系统应用设置中允许后台运行并关闭电池优化限制（应用内「设置 → 后台保活与权限」提供直达引导）。
- **覆盖安装报签名不一致**：确认已安装的包同为正式签名版；禁止自动卸载，请使用同一固定 Release Keystore 重新构建，或先通过 `.xqbackup` 导出配置后再迁移。
- **部分第三方公共零 JS 源波动**：进入「本地后台控制台 → 外部/HTTP源」点击「立即从远端拉取并写入」更新最新源表，或通过「实时探测」查看延迟与健康状态。
