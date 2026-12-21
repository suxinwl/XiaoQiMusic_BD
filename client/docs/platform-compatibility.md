# 四端跨平台架构与适配说明（小柒音乐·本地版）

## 1. 整体架构边界

**小柒音乐·本地版（XiaoQiMusic Local，`com.xiaoqi.music`）** 采用「Flutter 跨平台 UI + 进程内嵌 Go 原生音乐核心」双层结构，四端共用同一套业务逻辑与六平台解析引擎：

- **共享 Go 核心（`../core/`）**：负责六平台（QQ / 网易云 / 酷狗 / 酷我 / 咪咕 / 汽水）聚合发现、搜索、多源瀑布流解析、音频代理流、歌词、二维码/短信/Cookie 号池管理、VIP 体验卡、可配置远端零 JS 源同步、纯 Go `goja` LX 脚本预审计沙箱、`.xqbackup` 口令加密迁移与本地 SQLite 持久化。
- **共享 Flutter 业务层（`lib/`）**：负责本地引擎 FFI 桥接（`lib/local_core/`）、8 大原生后台控制台（`lib/admin/`）、播放队列、逐字/翻译歌词解析、本地歌单曲库（`xiaoqi_music/library.sqlite3`）与自适应多端 UI。

### 平台适配矩阵

| 能力 | 抽象接口 / 模块 | Windows (x64) | macOS (Universal) | Android (手机 / Pad) | iOS / iPadOS |
| --- | --- | --- | --- | --- | --- |
| **内嵌 Go 核心** | `LocalCoreService`（FFI） | `xiaoqi_core.dll` | `libxiaoqi_core.dylib`（`x86_64 + arm64`） | `libxiaoqi_core.so`（`arm64-v8a / armeabi-v7a / x86_64`） | `XiaoqiCore.xcframework`（静态库 `ios-arm64` + `ios-x86_64-simulator`） |
| **屏幕布局形态** | `AppPlatform.useDesktopWorkspace` | 3 栏 PC 工作台 | 3 栏 PC 工作台 | 手机 4-Tab / Pad 2~3 栏 PC 工作台 | iPhone 4-Tab / iPad 2~3 栏 PC 工作台 |
| **音频播放** | `PlaybackEngine` | `audioplayers` / 桌面引擎 | `audioplayers` | `just_audio` + ExoPlayer + `audio_service` 前台服务 | `just_audio` + `audio_service` / `AVAudioSession` |
| **系统歌词拓展** | `DesktopLyricsPlatform` / Live Activity | 桌面内嵌同步歌词面板 | 桌面内嵌同步歌词面板 | Android 系统悬浮歌词（`xiaoqi_music/desktop_lyrics`） | 画中画 PiP 歌词 + 灵动岛 `LyricsLiveActivityExtension` |
| **下载与导出** | `DownloadService` / `DownloadFileExport` | `Downloads/XiaoQiMusic` | `Downloads/XiaoQiMusic` | 应用缓存 `XiaoQiMusic` + SAF（`xiaoqi_music/file_export`） | 应用私有文档目录 |
| **局域网共享** | `XiaoqiCoreSetLanShare` | 支持（仅 `/music/*`，屏蔽 `/admin/*`） | 支持（仅 `/music/*`，屏蔽 `/admin/*`） | 默认关闭（本机回环） | 默认关闭（本机回环） |

---

## 2. 屏幕自适应规则

统一由 `lib/platform/app_platform.dart` 基于逻辑视口尺寸动态判断，支持平板分屏、旋转及不同 DPI：

- **PC / 平板工作台阈值**：`isDesktop || (viewport.shortestSide >= 600 && viewport.width >= 720)`（直接按外层视口高度判断，避免状态栏 `SafeArea` 误缩高度导致平板回退为手机布局）。
- **手机端（iPhone / Android 手机）**：4-Tab 底部导航（发现 / 搜索 / 曲库 / 我的）+ 悬浮 MiniPlayer + 全屏黑胶播放页。
- **平板竖屏（如 iPad `820×1180 dp`）**：自动进入 **2 栏 PC 工作台**（左侧常驻音乐库 + 中央发现/搜索/歌单 + 单行桌面播放器栏）。
- **平板横屏 & 桌面端（宽度 ≥ `1040 dp`）**：自动进入 **3 栏 PC 工作台**（左音乐库 + 中内容区 + 右常驻实时同步歌词面板 + 单行桌面播放器栏）。

---

## 3. 原生 MethodChannel 约定

Flutter 端与 Android Kotlin（`com.xiaoqi.music.MainActivity`）/ iOS Swift（`AppDelegate` / `PipLyricsManager` / `LiveActivityLyricsManager`）统一使用 `xiaoqi_music/*` 通道命名空间：

- `xiaoqi_music/system_volume`：Android 媒体音量读写
- `xiaoqi_music/file_export`：Android Storage Access Framework 歌曲导出
- `xiaoqi_music/update_installer`：Android 缓存目录（`xiaoqi-music-updates`）安装器拉起
- `xiaoqi_music/android_permissions`：Android 通知、悬浮窗与电池优化权限查询与跳转
- `xiaoqi_music/desktop_lyrics`：Android 悬浮歌词 / iOS 画中画歌词控制
- `xiaoqi_music/live_activity_lyrics`：iOS 16.1+ 灵动岛与锁屏实时活动歌词更新
- `xiaoqi_music/app_launcher`：二维码保存相册与拉起外部官方音乐 App
- `xiaoqi_music/playback_locks`：Android 播放期 Wi-Fi Lock 与切歌过渡 WakeLock

---

## 4. 各平台构建参考

- Windows 详细说明与构建命令见 [windows.md](windows.md)。
- Android 详细说明、签名门禁与真机覆盖安装见 [android.md](android.md)。
- macOS Universal `.app` 与 iOS / iPadOS 无签名 `.ipa`（SwiftPM 原生集成，含 `XiaoqiCoreKeepAlive.m` 与 `-Wl,-u,_XiaoqiCore*` 强制链接符号）统一通过仓库根目录 `bash scripts/build-apple-apps.sh 1.1.0` 构建。
