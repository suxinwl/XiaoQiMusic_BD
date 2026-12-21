#!/usr/bin/env bash
set -euo pipefail

if ! command -v go >/dev/null 2>&1 && [[ -x "${HOME}/.local/toolchains/go/bin/go" ]]; then
  export PATH="${HOME}/.local/toolchains/go/bin:${PATH}"
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CORE_DIR="${ROOT_DIR}/core"
MAC_OUT_DIR="${ROOT_DIR}/client/native_pods/xiaoqi_core_macos/Frameworks"
IOS_OUT_DIR="${ROOT_DIR}/client/native_pods/xiaoqi_core_ios/Frameworks"
TMP_BUILD="${TMPDIR:-/tmp}/xiaoqi-local-core-apple"

rm -rf "${TMP_BUILD}"
mkdir -p "${TMP_BUILD}/macos" "${TMP_BUILD}/ios/headers" "${MAC_OUT_DIR}" "${IOS_OUT_DIR}"

cd "${CORE_DIR}"

echo "[build-core-apple] 1/2 Building macOS universal dylib (arm64 + x86_64)..."
MAC_SDK="$(xcrun --sdk macosx --show-sdk-path)"
MAC_CC="$(xcrun --sdk macosx --find clang)"

CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 \
  CC="${MAC_CC}" \
  CGO_CFLAGS="-arch arm64 -isysroot ${MAC_SDK} -mmacosx-version-min=12.0" \
  CGO_LDFLAGS="-arch arm64 -isysroot ${MAC_SDK} -mmacosx-version-min=12.0" \
  go build -trimpath -ldflags "-s -w" -buildmode=c-shared \
  -o "${TMP_BUILD}/macos/libxiaoqi_core_arm64.dylib" ./bridge

CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 \
  CC="${MAC_CC}" \
  CGO_CFLAGS="-arch x86_64 -isysroot ${MAC_SDK} -mmacosx-version-min=12.0" \
  CGO_LDFLAGS="-arch x86_64 -isysroot ${MAC_SDK} -mmacosx-version-min=12.0" \
  go build -trimpath -ldflags "-s -w" -buildmode=c-shared \
  -o "${TMP_BUILD}/macos/libxiaoqi_core_amd64.dylib" ./bridge

lipo -create \
  "${TMP_BUILD}/macos/libxiaoqi_core_arm64.dylib" \
  "${TMP_BUILD}/macos/libxiaoqi_core_amd64.dylib" \
  -output "${MAC_OUT_DIR}/libxiaoqi_core.dylib"
install_name_tool -id "@rpath/libxiaoqi_core.dylib" "${MAC_OUT_DIR}/libxiaoqi_core.dylib"
cp "${TMP_BUILD}/macos/libxiaoqi_core_arm64.h" "${MAC_OUT_DIR}/libxiaoqi_core.h"
shasum -a 256 "${MAC_OUT_DIR}/libxiaoqi_core.dylib"

echo "[build-core-apple] 2/2 Building iOS dual-slice static XCFramework (iphoneos arm64 + iphonesimulator x86_64)..."
IOS_SDK="$(xcrun --sdk iphoneos --show-sdk-path)"
IOS_CC="$(xcrun --sdk iphoneos --find clang)"
SIM_SDK="$(xcrun --sdk iphonesimulator --show-sdk-path)"
SIM_CC="$(xcrun --sdk iphonesimulator --find clang)"

mkdir -p "${TMP_BUILD}/ios-device/headers" "${TMP_BUILD}/ios-sim/headers"

CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
  CC="${IOS_CC}" \
  CGO_CFLAGS="-arch arm64 -isysroot ${IOS_SDK} -miphoneos-version-min=15.0" \
  CGO_LDFLAGS="-arch arm64 -isysroot ${IOS_SDK} -miphoneos-version-min=15.0" \
  go build -trimpath -ldflags "-s -w" -buildmode=c-archive \
  -o "${TMP_BUILD}/ios-device/libxiaoqi_core.a" ./bridge

cp "${TMP_BUILD}/ios-device/libxiaoqi_core.h" "${TMP_BUILD}/ios-device/headers/xiaoqi_core.h"
cat > "${TMP_BUILD}/ios-device/headers/module.modulemap" <<'EOF'
module XiaoqiCore {
    header "xiaoqi_core.h"
    export *
}
EOF

CGO_ENABLED=1 GOOS=ios GOARCH=amd64 \
  CC="${SIM_CC}" \
  CGO_CFLAGS="-arch x86_64 -isysroot ${SIM_SDK} -mios-simulator-version-min=15.0" \
  CGO_LDFLAGS="-arch x86_64 -isysroot ${SIM_SDK} -mios-simulator-version-min=15.0" \
  go build -trimpath -ldflags "-s -w" -buildmode=c-archive \
  -o "${TMP_BUILD}/ios-sim/libxiaoqi_core.a" ./bridge

cp "${TMP_BUILD}/ios-sim/libxiaoqi_core.h" "${TMP_BUILD}/ios-sim/headers/xiaoqi_core.h"
cat > "${TMP_BUILD}/ios-sim/headers/module.modulemap" <<'EOF'
module XiaoqiCore {
    header "xiaoqi_core.h"
    export *
}
EOF

rm -rf "${IOS_OUT_DIR}/XiaoqiCore.xcframework"
xcodebuild -create-xcframework \
  -library "${TMP_BUILD}/ios-device/libxiaoqi_core.a" \
  -headers "${TMP_BUILD}/ios-device/headers" \
  -library "${TMP_BUILD}/ios-sim/libxiaoqi_core.a" \
  -headers "${TMP_BUILD}/ios-sim/headers" \
  -output "${IOS_OUT_DIR}/XiaoqiCore.xcframework"

echo "[build-core-apple] OK: ${IOS_OUT_DIR}/XiaoqiCore.xcframework"
shasum -a 256 "${TMP_BUILD}/ios-device/libxiaoqi_core.a" "${TMP_BUILD}/ios-sim/libxiaoqi_core.a"
