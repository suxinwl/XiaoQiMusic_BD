# 小柒音乐·本地版（XiaoQiMusic Local）

**小柒音乐·本地版**（包名 / Bundle ID：`com.xiaoqi.music`）是无需部署 Go / MySQL / Redis 服务器的独立全平台本地客户端，覆盖 **Windows、macOS、Android、iOS** 四端，将六平台官方协议、多源解析、LX 脚本沙箱与后台管理配置全部直接内置于客户端进程中。

## 核心架构

- **内嵌 Go 核心原生引擎 (`core/`)**：
  - 零 GoSuxin 底座依赖，使用应用私有目录 SQLite（`xiaoqi_core.sqlite3`）存储与 AES-256-GCM 凭据加密。
  - 随客户端进程启动自动监听 `127.0.0.1:<随机端口>`，管理接口强制校验运行期随机 `X-Local-Admin-Token`。
  - 四端原生库产物：
    - Windows (x64): `xiaoqi_core.dll`
    - Android (`arm64-v8a` / `armeabi-v7a` / `x86_64`): `libxiaoqi_core.so`（启用 16KB 页对齐）
    - macOS (`arm64` + `x86_64`): `libxiaoqi_core.dylib`
    - iOS (`arm64`): `XiaoqiCore.xcframework`（静态库，兼容无签名 IPA）
- **全原生 Flutter 客户端与后台配置中心 (`client/`)**：
  - **多端自适应屏幕布局**：手机端（iPhone / Android 手机）保留 4-Tab 沉浸式移动布局；iPad / Android Pad / macOS / Windows 自动按逻辑屏幕尺寸切换至两栏/三栏 PC 工作台（左侧音乐库导航 + 中间发现/搜索/歌单 + 右侧实时同步歌词 + 单行桌面播放器栏）。
  - **六平台零 JS 音源多端同步 (`config/zero_js_sources.json`)**：首次安装自动初始化 12 个六平台（QQ / 网易云 / 酷狗 / 酷我 / 咪咕 / 汽水）健康零 JS 源；后台「外部/HTTP源」支持自由修改远端 JSON 同步路径（默认指向本仓库 `config/zero_js_sources.json`，内置 GitHub Raw 与 jsDelivr 加速镜像快捷切换，支持合并更新/覆盖零 JS 源与脱敏 JSON 导出）。
  - 完整保留八套双轴主题、六平台聚合搜索、本地与远程歌单、桌面/悬浮/灵动岛/画中画歌词、后台保活。
  - 内置 8 大原生管理模块：引擎总览、六平台号池（扫码/短信/账密/Cookie）、VIP 体验卡池与轮询接力、Tier 2 声明式 HTTP（含远端零 JS 同步）/ Tier 4 外部 lxserver、Tier 3 纯 Go `goja` LX 脚本预审计与导入、解析瀑布流诊断、全局策略与三分类代理、跨设备口令加密迁移（`.xqbackup`）与桌面端可选局域网共享。

## 构建与测试

```powershell
# 1. 运行 Go 核心单元测试
cd core
go test ./...

# 2. 编译 Windows + Android Go 原生核心
..\scripts\build-core-windows.ps1
..\scripts\build-core-android.ps1

# 3. 运行 Flutter 静态检查与测试
cd ..\client
flutter pub get
flutter analyze
flutter test

# 4. 打包 Windows / Android 正式版（Android 使用独立 Release Keystore）
..\scripts\build-windows-app.ps1
..\scripts\build-android-apk.ps1
```

在 macOS 节点构建 macOS `.app` 与 iOS 无签名 `.ipa`：

```bash
bash scripts/build-apple-apps.sh 1.0.0
```
