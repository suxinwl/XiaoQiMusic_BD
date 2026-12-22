# Windows 端说明（小柒音乐·本地版）

## 支持范围

- **运行环境**：Windows 10 / 11 x64（Windows N / KN 版本需安装微软 Media Feature Pack）。
- **开发环境**：Flutter `3.47.9+` / Dart `3.13.4+`、Go `1.24+`（MinGW-w64 / GCC 用于 CGO 编译 `xiaoqi_core.dll`）、Visual Studio「使用 C++ 的桌面开发」、Windows SDK 与 CMake。

## 核心能力

- **进程内嵌 Go 核心**：主程序 `xiaoqi_music_local.exe` 启动时自动加载同目录 `xiaoqi_core.dll`，在 `127.0.0.1:<随机端口>` 提供完整六平台解析、本地后台配置中心与 SQLite 持久化，**无需单独启动任何 Go 后端或数据库服务**。
- **桌面三栏 PC 工作台**：左侧音乐库与歌单导航 + 中央六平台聚合发现/搜索/歌单 + 右侧常驻实时同步歌词面板 + 单行桌面播放器栏，支持八套双轴主题。
- **桌面端可选局域网共享**：在「本地后台控制台 → 迁移与局域网共享」可按需开启局域网音乐共享，仅暴露 `/music/*` 播放接口，严格屏蔽 `/admin/*`（返回 `404`）。
- **本地曲库与歌曲下载**：
  - 本地歌单与偏好存储于应用支持目录 `xiaoqi_music/library.sqlite3`。
  - 内嵌 Go 核心数据存储于应用支持目录 `xiaoqi_local_core/xiaoqi_core.sqlite3`。
  - 歌曲默认下载至系统下载目录下的 `XiaoQiMusic` 子目录（通常为 `%USERPROFILE%\Downloads\XiaoQiMusic`）。

## 编译与打包

在仓库根目录执行：

```powershell
# 1. 编译 Windows x64 原生核心 DLL（xiaoqi_core.dll）
.\scripts\build-core-windows.ps1

# 2. 运行客户端依赖安装、静态检查与全量测试
cd client
flutter pub get
flutter analyze --no-fatal-infos --no-fatal-warnings
flutter test

# 3. 打包 Windows x64 便携 ZIP（产物输出至 SUXIN_ARTIFACT_ROOT\XiaoQiMusic_BD）
cd ..
.\scripts\build-windows-app.ps1
```

## 运行说明

- 解压 `XiaoQiMusic_Local_V1.2.0_win_x64.zip` 后直接运行 `xiaoqi_music_local.exe`。
- **请保留同目录全部文件**：`xiaoqi_core.dll`、`sqlite3.dll`、Flutter 运行时 DLL 与 `data/` 目录必须与 `xiaoqi_music_local.exe` 位于同一目录，不可单独复制 `.exe` 运行。
- 首次启动会自动导入 12 个六平台健康零 JS 源；如需同步最新零 JS 源表，可在应用内「本地后台控制台 → 外部/HTTP源」一键从 GitHub Raw 或 jsDelivr 拉取更新。
- 构建时如提示目标文件被占用，请先完全退出正在运行的 `xiaoqi_music_local.exe` 后重试。
