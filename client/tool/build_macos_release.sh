#!/usr/bin/env bash

set -euo pipefail

# 每次构建前移除旧 macOS 客户端产物，确保目录内只保留本次构建结果。
# 注：完整双架构发布包（含内嵌 libxiaoqi_core.dylib）推荐使用仓库根目录 ../scripts/build-apple-apps.sh。
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FLUTTER_BIN="${FLUTTER_BIN:-flutter}"

find "${ROOT_DIR}" -type d -name "XiaoQiMusicLocal.app" -prune -exec rm -rf {} + 2>/dev/null || true

cd "${ROOT_DIR}"
build_arguments=(build macos --release --no-pub)
"${FLUTTER_BIN}" "${build_arguments[@]}"

APP_PATH="${ROOT_DIR}/build/macos/Build/Products/Release/XiaoQiMusicLocal.app"
if [[ ! -d "${APP_PATH}" ]]; then
  echo "macOS 构建产物不存在: ${APP_PATH}" >&2
  exit 1
fi

APP_COUNT="$(find "${ROOT_DIR}" -type d -name "XiaoQiMusicLocal.app" -print | wc -l | tr -d ' ')"
if [[ "${APP_COUNT}" != "1" ]]; then
  echo "客户端产物数量异常：应为 1 个，实际为 ${APP_COUNT} 个" >&2
  find "${ROOT_DIR}" -type d -name "XiaoQiMusicLocal.app" -print >&2
  exit 1
fi

echo "macOS 客户端: ${APP_PATH}"
