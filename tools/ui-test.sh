#!/usr/bin/env bash
# 在 E1 上跑 ui/tests 里的 QML 测试（用设备自带的 Qt 5.9.4）
#   tools/ui-test.sh            跑全部
#   tools/ui-test.sh tst_ring   只跑一个文件（不带 .qml）
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")

# 推一份副本：后台地址改成没人监听的端口，测试发出的请求永远碰不到真后台或假后台
stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT
cp -R "$here/ui" "$stage/ui"
sed -i '' 's#^var backendUrl = .*#var backendUrl = "http://127.0.0.1:1";#' "$stage/ui/logic/config.js"
grep -q '^var backendUrl = "http://127.0.0.1:1";$' "$stage/ui/logic/config.js" \
  || { echo "改写测试副本的 config.js 失败" >&2; exit 1; }

"${ADB[@]}" shell 'rm -rf /tmp/ui' >/dev/null
"${ADB[@]}" push "$stage/ui" /tmp/ >/dev/null
input="tests"; [ -n "${1:-}" ] && input="tests/$1.qml"
# 老版本 adbd 不传递退出码，所以自己打印 EXIT=
out=$("${ADB[@]}" shell "cd /tmp/ui && QT_QPA_PLATFORM=offscreen QMLSCENE_DEVICE=softwarecontext QT_QPA_FONTDIR=/usr/share/fonts qmltestrunner -input $input 2>&1; echo EXIT=\$?" | tr -d '\r')
echo "$out" | grep -vE '(initTestCase|cleanupTestCase)\(\)$'
echo "$out" | grep -q '^EXIT=0$'
