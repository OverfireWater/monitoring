#!/usr/bin/env bash
# 5 号 M6：Android 发布单——APK 的 sha256、字节数、版本号、构建命令、证书 DN 的 CN 与证书 SHA-256 前 8 位。
# 用法：bash tools/release-android.sh [apk 路径]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SDK_DIR="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
if [ -z "$SDK_DIR" ]; then
  echo "未设置 ANDROID_SDK_ROOT / ANDROID_HOME：先 source tools/android-env.sh 或先跑 1 号补齐 SDK" >&2
  exit 1
fi
APKSIGNER="$SDK_DIR/build-tools/35.0.0/apksigner"
AAPT2="$SDK_DIR/build-tools/35.0.0/aapt2"
APK="${1:-$ROOT/web-ui/android/app/build/outputs/apk/release/app-release.apk}"

[ -f "$APK" ] || { echo "找不到 APK：$APK" >&2; exit 1; }
for bin in "$APKSIGNER" "$AAPT2"; do
  [ -x "$bin" ] || { echo "找不到工具：$bin（先跑 1 号补齐 build-tools）" >&2; exit 1; }
done

version="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$ROOT/web-ui/package.json")"
build_number="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["buildNumber"])' "$ROOT/web-ui/build-number.json")"

sha256="$(sha256sum "$APK" | awk '{print $1}')"
bytes="$(stat -c%s "$APK")"
badging="$("$AAPT2" dump badging "$APK" | head -1)"
cert="$("$APKSIGNER" verify --verbose --print-certs "$APK" 2>&1 || true)"
dn="$(printf '%s\n' "$cert" | sed -n 's/^Signer #1 certificate DN: //p' | head -1)"
fp="$(printf '%s\n' "$cert" | sed -n 's/^Signer #1 certificate SHA-256 digest: //p' | head -1 | cut -c1-8)"
v2="$(printf '%s\n' "$cert" | grep -c 'Verified using v2 scheme (APK Signature Scheme v2): true' || true)"

if [ "$v2" -lt 1 ]; then
  echo "FAIL: apksigner v2 校验未通过，不产出发布单" >&2
  exit 1
fi

out_dir="$ROOT/runtime/$(date +%Y/%m/%d)/release-$version"
mkdir -p "$out_dir"
cp -f "$APK" "$out_dir/"
{
  echo "# release $version（Android）"
  echo
  echo "- 版本：versionName=$version，versionCode=$build_number"
  echo "- 产物：$(basename "$APK")（$bytes 字节）"
  echo "- sha256：$sha256"
  echo "- 签名：v2 校验 $([ "$v2" -ge 1 ] && echo 通过 || echo 未通过)；证书 DN 的 CN：$(printf '%s' "$dn" | sed -n 's/^CN=\([^,]*\).*/\1/p')；证书 SHA-256 前 8 位：$fp"
  echo "- badging：$badging"
  echo "- 构建命令：VITE_API_BASE=http://<后端> npm run cap:sync && MONITORING_KEYSTORE_FILE=… MONITORING_KEYSTORE_PASSWORD=… MONITORING_KEYSTORE_ALIAS=… npm run android:release"
  echo "- 回滚：用上一版 APK 重装；keystore 与口令在仓库外（0600）备份"
} > "$out_dir/RELEASE.md"

echo "RELEASE.md -> $out_dir/RELEASE.md"
