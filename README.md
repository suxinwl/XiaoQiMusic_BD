腾过自建音乐聚合服务的同学大多有同感：想在手机和电脑上优雅听歌，往往要先准备 VPS，再配 Go 后端、MySQL、Redis、反代与证书——部署门槛高、维护成本也不低。

为此，我基于 **MIT License** 开源了 **小柒音乐·本地版（XiaoQiMusic Local）**：一款**无需部署任何服务器或数据库**的独立全平台本地客户端，覆盖 **Windows、macOS、Android、iOS / iPadOS** 四端，开箱即用。

> GitHub 仓库：https://github.com/suxinwl/XiaoQiMusic_BD

### 界面预览

- **PC / 平板三栏工作台**（左侧曲库 + 中间发现/搜索/歌单 + 右侧同步歌词 + FLAC 无损播控栏）
  ![PC 与平板三栏工作台](https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/docs/screenshots/workbench-playing.png)

- **手机端 4-Tab 沉浸式布局**（极光主题 + 六平台聚合发现 + 悬浮 MiniPlayer）
  ![手机端布局](https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/docs/screenshots/mobile-discover-playing.png)

- **客户端内置全原生后台配置中心**（引擎总览 / 六平台号池 / 远端零 JS 音源同步 / 跨设备加密迁移）
  ![引擎总览](https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/docs/screenshots/admin-overview.png)
  ![六平台号池](https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/docs/screenshots/admin-accounts.png)

> 更多截图（远端零 JS 同步、`.xqbackup` 加密迁移、八套双轴主题等）可直接查看仓库 README。

### 核心架构与亮点

1. **Flutter + 内嵌 Go 原生音乐核心（零外部服务器）**
   - 通过 FFI 将 Go 引擎直接编译为四端原生库（Windows `dll` / macOS Universal `dylib` / Android 16KB 对齐 `so` / iOS 静态 `xcframework`），随 App 启动在 `127.0.0.1:<随机端口>` 自动运行。
   - 应用私有 SQLite 持久化 + **AES-256-GCM** 凭据加密，本地管理接口强制校验运行期随机 `X-Local-Admin-Token`。

2. **六平台聚合与多层次音源生态**
   - 聚合 **QQ 音乐 / 网易云音乐 / 酷狗音乐 / 酷我音乐 / 咪咕音乐 / 汽水音乐** 的发现、搜索、歌单、MV 与同步歌词。
   - **零 JS 声明式 HTTP 源**：首次安装自动初始化 12 个六平台零 JS 源，支持自由修改远端 JSON 同步路径（内置 GitHub Raw / jsDelivr 镜像切换）。
   - 支持 Tier 2 声明式 HTTP、Tier 3 纯 Go `goja` LX 脚本安全预审计沙箱、Tier 4 外部 `lxserver` 及**解析瀑布流诊断**。

3. **8 大全原生后台模块 + 桌面端局域网共享**
   - 客户端内置：引擎总览、六平台号池（扫码/短信/账密/Cookie）、VIP 体验卡池、外部/HTTP 源、LX 脚本沙箱、解析诊断、策略与三分类代理、`.xqbackup`（PBKDF2-SHA256 + AES-256-GCM）跨设备口令加密迁移。
   - Windows / macOS 支持按需开启局域网共享，仅暴露 `/music/*` 与 Subsonic 协议接口（`/music/rest`），严格屏蔽 `/admin/*`。

4. **四端自适应体验与系统级能力**
   - 手机 4-Tab + 黑胶播放页；平板竖屏 2 栏 / 平板横屏及桌面 3 栏工作台；
   - 8 套双轴主题（小柒极光、森之韵、深海谧、暖阳愿、紫微星、绯红月、素雅白、石墨黑）；
   - Android 系统悬浮歌词 + 前台媒体服务 + SAF 导出；iOS 16.1+ 灵动岛（Live Activity）与画中画（PiP）歌词。

### 社区与致谢

- 社区：[LINUX.DO](https://linux.do/)（https://linux.do/）

本项目认可并支持 [LINUX.DO](https://linux.do/) 社区的开源共享精神。特别感谢 [LINUX.DO](https://linux.do/) 社区为开发者提供了一个开放、友好且技术性的平台，供其分享和交流想法。

### 开源协议与声明

- 本项目基于 [MIT License](https://github.com/suxinwl/XiaoQiMusic_BD/blob/main/LICENSE) 开源。
- 本项目仅供个人学习与技术研究，请支持正版音乐，切勿用于任何商业用途。

欢迎体验、反馈 Issue 或 PR，觉得不错的话欢迎点个 Star 支持！
