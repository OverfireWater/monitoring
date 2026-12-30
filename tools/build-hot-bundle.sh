#!/usr/bin/env bash
# 构建 Web 热更资源包：dist 根目录必须有 index.html。
# 用法：VITE_API_BASE=... VITE_UPDATE_CHANNEL=test PAD_BYTES=0 \
#       bash tools/build-hot-bundle.sh <webVersion> <outDir> [assetName]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WEB_VERSION="${1:?缺少 webVersion，例如 1.0.2.1}"
OUT_DIR="${2:?缺少输出目录}"
ASSET_NAME="${3:-bundle-${WEB_VERSION}-test.zip}"
PAD_BYTES="${PAD_BYTES:-0}"

[ -n "${VITE_API_BASE:-}" ] || { echo "缺少 VITE_API_BASE" >&2; exit 1; }
mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"

cd "$ROOT/web-ui"
VITE_WEB_VERSION="$WEB_VERSION" npm run build
if [ "$PAD_BYTES" != "0" ]; then
  head -c "$PAD_BYTES" /dev/urandom > dist/test-padding.bin
fi
rm -f "$OUT_DIR/$ASSET_NAME"
( cd dist && zip -qr "$OUT_DIR/$ASSET_NAME" . )
if [ "$PAD_BYTES" != "0" ]; then rm -f dist/test-padding.bin; fi

sha="$(sha256sum "$OUT_DIR/$ASSET_NAME" | awk '{print $1}')"
bytes="$(stat -c%s "$OUT_DIR/$ASSET_NAME")"
printf '%s  %s\n' "$sha" "$ASSET_NAME" > "$OUT_DIR/$ASSET_NAME.sha256"
echo "asset=$ASSET_NAME"
echo "bytes=$bytes"
echo "sha256=$sha"
