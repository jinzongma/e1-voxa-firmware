#!/usr/bin/env bash
# 打包發佈用的固件：e1d、守護腳本、預設設定、介面、安裝／移除腳本和授權文件，
# 輸出 dist/e1-voxa-firmware-<版本>-arm64.tar.gz 和它的 .sha256。
#   tools/package.sh 0.1.0                     先用 tools/e1d-build.sh 編譯 e1d
#   E1D_BIN=路徑/e1d tools/package.sh 0.1.0     改用現成的 e1d 執行檔
# 介面不打包 ui/tests 和 ui/fonts（字體不隨本專案發佈）。
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
ver="${1:?用法：tools/package.sh <版本>}"
name="e1-voxa-firmware-$ver-arm64"

if [ -z "${E1D_BIN:-}" ]; then
  "$here/tools/e1d-build.sh"
  E1D_BIN="$here/backend/out/e1d"
fi
file "$E1D_BIN" | grep -q 'ARM aarch64' || { echo "$E1D_BIN 不是 arm64 執行檔" >&2; exit 1; }

stage="$(mktemp -d)"; trap 'rm -rf "$stage"' EXIT
d="$stage/$name"
mkdir -p "$d/e1d"
cp "$E1D_BIN" "$d/e1d/e1d"
cp "$here/device/e1d-run.sh" "$d/e1d/e1d-run.sh"
cp "$here/device/e1d-config.json" "$d/e1d/config.json"
cp "$here/device/ui-launcher.sh" "$d/SogouLunch.sh"
cp -R "$here/ui" "$d/e1ui"
rm -rf "$d/e1ui/tests" "$d/e1ui/fonts"
cp "$here/package/install.sh" "$here/package/uninstall.sh" "$d/"
cp "$here/README.md" "$here/LICENSE.md" "$here/NOTICE" "$here/THIRD_PARTY_NOTICES.md" "$d/"
chmod 755 "$d/e1d/e1d" "$d/e1d/e1d-run.sh" "$d/SogouLunch.sh" "$d/install.sh" "$d/uninstall.sh"
find "$d" -name .DS_Store -delete
# 先寫到暫存檔再搬進去：直接重導向的話，SHA256SUMS 會把還沒寫完的自己也算進去
(cd "$d" && find . -type f -print | LC_ALL=C sort | sed 's#^\./##' | while read -r f; do shasum -a 256 "$f"; done > "$stage/SHA256SUMS")
mv "$stage/SHA256SUMS" "$d/SHA256SUMS"

mkdir -p "$here/dist"
# COPYFILE_DISABLE：macOS 的 tar 不要夾帶 ._ 檔；擁有者一律寫成 root
COPYFILE_DISABLE=1 tar -C "$stage" --uid 0 --gid 0 --uname root --gname root -czf "$here/dist/$name.tar.gz" "$name"
(cd "$here/dist" && shasum -a 256 "$name.tar.gz" > "$name.tar.gz.sha256")
ls -l "$here/dist/$name.tar.gz"
cat "$here/dist/$name.tar.gz.sha256"
