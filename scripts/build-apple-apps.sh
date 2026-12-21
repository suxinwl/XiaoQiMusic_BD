#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-1.1.0}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CLIENT_DIR="${ROOT_DIR}/client"
OUT_ROOT="${SUXIN_ARTIFACT_ROOT:-$HOME/SuxinBuild/Artifacts}/XiaoQiMusic_BD"
HOST_ARCH="$(uname -m)"

mkdir -p "${OUT_ROOT}"

echo "[build-apple-apps] Step 1/3: Building macOS dylib + iOS static XCFramework..."
bash "${ROOT_DIR}/scripts/build-core-apple.sh"

cd "${CLIENT_DIR}"
flutter pub get

echo "[build-apple-apps] Step 2/3: Building macOS Release app (host arch=${HOST_ARCH})..."
flutter build macos --release
MAC_APP="${CLIENT_DIR}/build/macos/Build/Products/Release/XiaoQiMusicLocal.app"
if [[ ! -d "${MAC_APP}" ]]; then
  echo "macOS app bundle not found at ${MAC_APP}" >&2
  exit 1
fi
MAC_DYLIB_SRC="${CLIENT_DIR}/native_pods/xiaoqi_core_macos/Frameworks/libxiaoqi_core.dylib"
mkdir -p "${MAC_APP}/Contents/Frameworks"
cp -f "${MAC_DYLIB_SRC}" "${MAC_APP}/Contents/Frameworks/libxiaoqi_core.dylib"
codesign --force --sign - "${MAC_APP}/Contents/Frameworks/libxiaoqi_core.dylib" || true
codesign --force --deep --sign - "${MAC_APP}" || true
file "${MAC_APP}/Contents/Frameworks/libxiaoqi_core.dylib"

MAC_ZIP="${OUT_ROOT}/XiaoQiMusic_Local_V${VERSION}_macos_${HOST_ARCH}.zip"
rm -f "${MAC_ZIP}"
ditto -c -k --sequesterRsrc --keepParent "${MAC_APP}" "${MAC_ZIP}"
echo "[build-apple-apps] macOS OK: ${MAC_ZIP}"
shasum -a 256 "${MAC_ZIP}"

echo "[build-apple-apps] Step 3/3: Building iOS unsigned IPA (com.xiaoqi.music)..."
flutter build ios --release --no-codesign
IOS_APP="${CLIENT_DIR}/build/ios/iphoneos/Runner.app"
if [[ ! -d "${IOS_APP}" ]]; then
  echo "iOS Runner.app not found at ${IOS_APP}" >&2
  exit 1
fi
echo "[build-apple-apps] Verifying exported Go C symbols in iOS Runner binary..."
nm -gU "${IOS_APP}/Runner" | grep -E "XiaoqiCoreStart|XiaoqiCoreStatus|XiaoqiCoreStop"
plutil -p "${IOS_APP}/Info.plist" | grep -E "CFBundleIdentifier|CFBundleDisplayName|CFBundleShortVersionString"

TMP_IPA="$(mktemp -d)"
trap 'rm -rf "${TMP_IPA}"' EXIT
mkdir -p "${TMP_IPA}/Payload"
cp -R "${IOS_APP}" "${TMP_IPA}/Payload/Runner.app"
IPA_PATH="${OUT_ROOT}/XiaoQiMusic_Local_V${VERSION}.ipa"
rm -f "${IPA_PATH}"
(cd "${TMP_IPA}" && zip -qry "${IPA_PATH}" Payload)

echo "[build-apple-apps] iOS OK: ${IPA_PATH}"
shasum -a 256 "${IPA_PATH}"
