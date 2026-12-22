# 小柒音乐·本地版（XiaoQiMusic Local）

[![Release](https://img.shields.io/github/v/release/suxinwl/XiaoQiMusic_BD?style=flat-square&color=00c896)](https://github.com/suxinwl/XiaoQiMusic_BD/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE)
[![Platforms](https://img.shields.io/badge/Platforms-Windows%20%7C%20macOS%20%7C%20Android%20%7C%20iOS%20%2F%20iPadOS-7c5cff?style=flat-square)](https://github.com/suxinwl/XiaoQiMusic_BD/releases)
[![LINUX.DO](https://img.shields.io/badge/Community-LINUX.DO-orange.svg?style=flat-square)](https://linux.do/)

折腾过自建音乐聚合服务的同学大多有同感：想在手机和电脑上优雅听歌，往往要先准备 VPS，再配 Go 后端、MySQL、Redis、反代与证书——部署门槛高、维护成本也不低。

为此，基于 **[MIT License](LICENSE)** 开源了 **小柒音乐·本地版（XiaoQiMusic Local）**（包名 / Bundle ID：`com.xiaoqi.music`）：一款**无需部署任何服务器或数据库**的独立全平台本地客户端，覆盖 **Windows、macOS、Android、iOS / iPadOS** 四端，开箱即用。

- **GitHub 仓库**：[https://github.com/suxinwl/XiaoQiMusic_BD](https://github.com/suxinwl/XiaoQiMusic_BD)
- **四端正式安装包下载**：[GitHub Releases（V1.2.0）](https://github.com/suxinwl/XiaoQiMusic_BD/releases/tag/v1.2.0)

---

## 界面预览

### 手机端（4-Tab 沉浸式布局） & PC / 平板端（三栏工作台）

| 手机端：Gemini 星光猫动态壁纸 + 两侧粒子 + 右侧 72px 探头陪伴 | PC / 平板端：Codex-Manager 三栏工作台 + 94px 猫娘探头（熟睡 Zzz） |
| :---: | :---: |
| <img src="docs/screenshots/mobile-discover-playing.png" width="260" alt="手机端布局（Gemini 星光猫）" /> | <img src="docs/screenshots/workbench-playing.png" width="540" alt="PC 与平板三栏工作台（Gemini 星光猫）" /> |

### NekoGravity 8 套深浅主题与内置猫娘工坊（全离线 · 零 Emoji）

| NekoGravity 猫娘工坊（8 套微缩预览 + 4×2 盲盒混搭） | 纯白雪猫默认保护锁定与「临时解锁」机制 |
| :---: | :---: |
| <img src="docs/screenshots/neko-workshop-gemini.png" width="420" alt="NekoGravity 猫娘工坊" /> | <img src="docs/screenshots/neko-workshop-locked.png" width="420" alt="纯白雪猫默认锁定保护" /> |

| 浅色主题：樱花粉猫（飘落樱花瓣粒子 + 右侧探头） | 浅色主题：纯白雪猫（六瓣雪花粒子 + 右侧探头） |
| :---: | :---: |
| <img src="docs/screenshots/neko-pink-light.png" width="420" alt="樱花粉猫浅色主题" /> | <img src="docs/screenshots/neko-white-light.png" width="420" alt="纯白雪猫浅色主题" /> |

### Codex-Manager 8 套控制台主题 & 小柒原有 8 套经典主题（全量 24 套三分组）

| 三分组主题中心：Codex 控制台 8 套（石墨黑金详情与色板） | Codex-Manager 石墨黑金（纯净碳黑流金三栏工作台） |
| :---: | :---: |
| <img src="docs/screenshots/codex-workshop-graphite.png" width="420" alt="Codex 控制台主题中心" /> | <img src="docs/screenshots/codex-graphite.png" width="420" alt="Codex 石墨黑金" /> |

| Codex-Manager 企业蓝（清爽蓝白控制台） | 小柒原有经典：小柒极光（完整保留深浅双轴经典配色） |
| :---: | :---: |
| <img src="docs/screenshots/codex-tech.png" width="420" alt="Codex 企业蓝" /> | <img src="docs/screenshots/classic-aurora.png" width="420" alt="小柒经典极光主题" /> |

### 客户端内置全原生后台配置中心

| 引擎总览（零外部服务器本地运行态） | 六平台号池（扫码 / 短信 / 账密 / Cookie） |
| :---: | :---: |
| <img src="docs/screenshots/admin-overview.png" width="420" alt="引擎总览" /> | <img src="docs/screenshots/admin-accounts.png" width="420" alt="六平台号池" /> |

| 远端零 JS 音源多端同步（GitHub Raw / jsDelivr） | 12 个六平台零 JS 源列表与实时健康探活 |
| :---: | :---: |
| <img src="docs/screenshots/admin-zerojs-sync.png" width="420" alt="远端零 JS 音源同步" /> | <img src="docs/screenshots/admin-source-probe.png" width="420" alt="六平台零 JS 音源实时探测" /> |

| 跨设备口令加密迁移（`.xqbackup`） | 本地引擎状态与八套双轴主题设置 |
| :---: | :---: |
| <img src="docs/screenshots/admin-backup.png" width="420" alt="跨设备加密备份与迁移" /> | <img src="docs/screenshots/settings-themes.png" width="420" alt="八套双轴主题设置" /> |

---

## 核心架构与亮点

1. **Flutter + 内嵌 Go 原生音乐核心（零外部服务器）**
   - 通过 FFI 将 Go 引擎（`core/`）直接编译为四端原生库（Windows `xiaoqi_core.dll` / macOS Universal `libxiaoqi_core.dylib` / Android 16KB 对齐 `libxiaoqi_core.so` / iOS 静态 `XiaoqiCore.xcframework`），随 App 启动在 `127.0.0.1:<随机端口>` 自动运行。
   - 应用私有 SQLite 持久化 + **AES-256-GCM** 凭据加密，本地管理接口强制校验运行期随机 `X-Local-Admin-Token`（未授权返回 `401`）。

2. **六平台聚合与多层次音源生态**
   - 聚合 **QQ 音乐 / 网易云音乐 / 酷狗音乐 / 酷我音乐 / 咪咕音乐 / 汽水音乐** 的发现、搜索、歌单、MV 与同步歌词。
   - **零 JS 声明式 HTTP 源（[`config/zero_js_sources.json`](config/zero_js_sources.json)）**：首次安装自动初始化 12 个六平台健康零 JS 源，支持自由修改远端 JSON 同步路径（内置 GitHub Raw / jsDelivr 加速镜像切换）。
   - 支持 Tier 2 声明式 HTTP、Tier 3 纯 Go `goja` LX 脚本安全预审计沙箱、Tier 4 外部 `lxserver` 及**解析瀑布流诊断**。

3. **8 大全原生后台模块 + 桌面端局域网共享**
   - 客户端内置（`client/lib/admin/`）：引擎总览、六平台号池（扫码 / 短信 / 账密 / Cookie）、VIP 体验卡池、外部 / HTTP 源、LX 脚本沙箱、解析诊断、策略与三分类代理、`.xqbackup`（PBKDF2-SHA256 + AES-256-GCM）跨设备口令加密迁移。
   - Windows / macOS 支持按需开启局域网共享，仅暴露 `/music/*` 与 Subsonic 协议接口（`/music/rest`），严格屏蔽 `/admin/*`。

4. **四端自适应体验、24 套全系列主题与系统级能力**
   - 手机 4-Tab + 黑胶播放页；平板竖屏 2 栏 / 平板横屏及桌面 3 栏工作台；
   - **三大主题体系共 24 套深浅主题**：
     - **NekoGravity 猫娘主题（8 套）**：主打 **Gemini 星光猫**（深色默认），另有纯白雪猫（默认保护锁）、樱花粉猫、奶油布丁（浅色）与暗夜黑猫、赛博电玩、焦糖橘猫、抹茶森系（深色）；
     - **Codex-Manager 控制台主题（8 套）**：企业蓝、赛博朋克、深蓝科技、暖纸、石墨黑金、青竹庭院、极光琉璃、极简黑白，支持默认轻玻璃 / 渐变质感切换与微缩预览画廊；
     - **小柒原有经典主题（8 套）**：完整保留小柒极光、森之韵、深海谧、暖阳愿、紫微星、绯红月（深浅双轴）及素雅白、石墨黑纯色主题；
   - **全离线动态壁纸、右侧探头陪伴与猫娘工坊**：16:9 原画与眨眼/Wink 像素锁死（17s 摇曳 / 5.2s 呼吸 / 29s 微表情 / 60fps 两侧飘落粒子）、94px 右侧探头陪伴（单只 191s 四幕 6 帧剧本或 4×2 盲盒 1–8 只随机轮换）、纯白主题会话临时解锁保护，全离线零外链；
   - Android 系统悬浮歌词 + 前台媒体服务 + SAF 导出；iOS 16.1+ 灵动岛（Live Activity）与画中画（PiP）歌词。

---

## 构建与测试

更多客户端架构与四端适配说明见 [client/README.md](client/README.md)。

```powershell
# 1. 运行 Go 核心单元测试
cd core
go test ./...

# 2. 编译 Windows + Android Go 原生核心
cd ..
.\scripts\build-core-windows.ps1
.\scripts\build-core-android.ps1

# 3. 运行 Flutter 静态检查与全量测试
cd client
flutter pub get
flutter analyze --no-fatal-infos --no-fatal-warnings
flutter test

# 4. 打包 Windows 便携包 / Android 正式签名 APK
cd ..
.\scripts\build-windows-app.ps1
.\scripts\build-android-apk.ps1
```

在 macOS 节点构建 macOS Universal `.app` 与 iOS / iPadOS 无签名 `.ipa`：

```bash
bash scripts/build-apple-apps.sh 1.2.0
```

---

## 社区与致谢

- **社区 [LINUX.DO](https://linux.do/)**：本项目认可并支持 [LINUX.DO](https://linux.do/) 社区的开源共享精神。特别感谢 [LINUX.DO](https://linux.do/) 社区为开发者提供了一个开放、友好且技术性的平台，供其分享和交流想法。
- **贡献者致谢**：特别感谢贡献者 [@Rankgice](https://github.com/Rankgice) 对本项目的支持与贡献！
- **开源视觉与主题致谢（MIT License）**：
  - [zavierd/neko-gravity](https://github.com/zavierd/neko-gravity)：8 套对比度校准深浅主题配色、动态壁纸节律、6 帧右侧陪伴离线素材与猫娘工坊交互设计。
  - [qxcnm/Codex-Manager](https://github.com/qxcnm/Codex-Manager)：控制台面板层次、微缩主题预览画廊与轻玻璃 / 渐变质感设计参考。

---

## License

- 本项目基于 [MIT License](LICENSE) 开源，详见仓库根目录 [LICENSE](LICENSE) 文件。
- 本项目仅供个人学习与技术研究，请支持正版音乐，切勿用于任何商业用途。

欢迎体验、反馈 Issue 或 PR，觉得不错的话欢迎点个 Star 支持！
