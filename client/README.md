# 小柒音乐·本地版客户端（XiaoQiMusic Local Client）

**小柒音乐·本地版**（包名 / Bundle ID：`com.xiaoqi.music`）的跨平台 Flutter 客户端，覆盖 **Windows、macOS、Android、iOS / iPadOS** 四端，**无需部署独立服务器或数据库**——进程启动时通过 FFI 自动拉起内嵌 Go 音乐引擎（`../core/`），在 `127.0.0.1:<随机端口>` 提供完整六平台聚合搜索、无损解析、歌词、歌单与全原生本地后台管理能力。

## 核心特性

- **零服务器内嵌 Go 核心（`lib/local_core/`）**：随客户端自动启动本地 SQLite（`xiaoqi_core.sqlite3`）与 AES-256-GCM 凭据加密存储；全部 `/admin/xiaoqimusic/*` 管理接口强制校验运行期随机 `X-Local-Admin-Token`（未授权返回 `401`）。
- **六平台无损聚合与远端零 JS 源同步**：内置 QQ 音乐 / 网易云音乐 / 酷狗音乐 / 酷我音乐 / 咪咕音乐 / 汽水音乐六平台聚合发现、搜索、播放、同步歌词与 MV；首次全新安装自动导入 12 个健康零 JS 源，后台「外部/HTTP源」支持自由修改远端 JSON 同步路径（默认指向本仓库 `config/zero_js_sources.json`，内置 GitHub Raw 与 jsDelivr 加速镜像切换）。
- **全原生后台配置中心（`lib/admin/`）**：内置 8 大管理模块（引擎总览、六平台号池、VIP 体验卡池、Tier 2 声明式 HTTP / Tier 4 lxserver、Tier 3 纯 Go `goja` LX 脚本安全审计沙箱、解析瀑布流诊断、全局策略与代理、`.xqbackup` 口令加密迁移与桌面端可选局域网共享）。
- **四端自适应屏幕布局（`lib/platform/app_platform.dart`）**：
  - **iPhone / Android 手机**：4-Tab 沉浸式移动布局（发现 / 搜索 / 曲库 / 我的）与全屏黑胶播放页。
  - **iPad / Android Pad 竖屏**（最短边 ≥ 600dp 且宽度 ≥ 720dp）：自动切换 **2 栏 PC 工作台**（常驻左侧音乐库导航 + 中央发现/搜索/歌单 + 单行桌面播放器栏）。
  - **iPad / Android Pad 横屏及 Windows / macOS**（宽度 ≥ 1040dp）：自动切换 **3 栏 PC 工作台**（左侧音乐库 + 中央内容区 + 右侧常驻实时同步歌词面板 + 单行桌面播放器栏）。
- **系统级播放与歌词能力**：八套双轴主题、桌面/系统托盘、Android 悬浮歌词与前台媒体服务、iOS 灵动岛（Live Activity）与画中画（PiP）歌词、跨平台 SAF / 下载目录导出。

## 目录结构

- `lib/local_core/`：内嵌 Go 原生库 FFI 绑定与生命周期守护（启动、后台唤醒重绑监听、局域网共享开关）。
- `lib/admin/`：全原生 8 大后台管理界面与配置状态管理。
- `lib/api/`、`lib/models/`、`lib/lyrics/`、`lib/storage/`、`lib/player/`：六平台统一接口、数据模型、逐字/翻译歌词解析、本地 SQLite 曲库（`xiaoqi_music/library.sqlite3`）与分平台播放引擎。
- `lib/screens/`、`lib/widgets/`：响应式主页、发现页、全屏播放页、歌单管理与八套主题 UI。
- `lib/platform/`、`lib/services/`：平台自适应判断、系统音量、桌面/悬浮/灵动岛歌词、文件导出与歌曲下载（默认保存至 `Downloads/XiaoQiMusic`）。

## 平台状态与原生核心产物

| 平台 | 应用标识 / 产物 | 内嵌 Go 原生核心 | 详细说明 |
| --- | --- | --- | --- |
| **Windows (x64)** | `xiaoqi_music_local.exe`（便携 ZIP） | `xiaoqi_core.dll` | [docs/windows.md](docs/windows.md) |
| **Android** | `com.xiaoqi.music`（三架构正式签名 APK） | `libxiaoqi_core.so`（`arm64-v8a` / `armeabi-v7a` / `x86_64`，16KB 对齐） | [docs/android.md](docs/android.md) |
| **macOS** | `XiaoQiMusicLocal.app`（`com.xiaoqi.music`，Universal `x86_64 + arm64`） | `libxiaoqi_core.dylib`（Universal） | [docs/platform-compatibility.md](docs/platform-compatibility.md) |
| **iOS / iPadOS** | `com.xiaoqi.music`（含 `LyricsLiveActivityExtension`，无签名 IPA） | `XiaoqiCore.xcframework`（`ios-arm64` + `ios-x86_64-simulator`） | [docs/platform-compatibility.md](docs/platform-compatibility.md) |

## 本地开发、测试与正式打包

客户端需与同仓库 `../core/` 编译出的原生库配合运行，推荐直接使用仓库根目录脚本（完整构建与双机流程见根目录 [../README.md](../README.md)）：

```powershell
# 1. 编译 Windows / Android 原生 Go 核心（在仓库根目录执行）
.\scripts\build-core-windows.ps1
.\scripts\build-core-android.ps1

# 2. 运行客户端依赖安装、静态检查与全量测试
cd client
flutter pub get
flutter analyze --no-fatal-infos --no-fatal-warnings
flutter test

# 3. 打包 Windows 便携包 / Android 正式签名 APK
cd ..
.\scripts\build-windows-app.ps1
.\scripts\build-android-apk.ps1
```

在 macOS 节点构建 macOS Universal `.app` 与 iOS / iPadOS 无签名 `.ipa`：

```bash
bash scripts/build-apple-apps.sh 1.1.0
```
