#!/usr/bin/env bash
# 把 ui/ 部署到 E1（/oem/e1ui），並切換到新界面。
#   tools/ui-deploy.sh                      後台 = E1 上的 e1d（http://127.0.0.1:7700）
#   tools/ui-deploy.sh --mock               後台 = 本機 IP:7700（配合 tools/mock_backend.py）
#   tools/ui-deploy.sh --backend URL        指定後台地址
#   tools/ui-deploy.sh --fps                螢幕上顯示幀率
# 設備上只改動 /oem/e1ui 和 /oem/SogouLunch.sh；恢復原廠：tools/ui-restore.sh
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
sh_() { "${ADB[@]}" shell "$*" 2>&1 | tr -d '\r'; }

BACKEND=""; FPS=false; MOCK=false
while [ $# -gt 0 ]; do
  case "$1" in
    --backend) BACKEND="$2"; shift ;;
    --mock) MOCK=true ;;
    --fps) FPS=true ;;
    *) echo "未知參數 $1" >&2; exit 1 ;;
  esac
  shift
done

"${ADB[@]}" get-state >/dev/null 2>&1 || { echo "找不到 adb 設備" >&2; exit 1; }
if [ -z "$BACKEND" ] && $MOCK; then
  devip=$(sh_ "ip -4 addr show wlan0" | awk '/inet /{sub(/\/.*/,"",$2); print $2; exit}')
  [ -n "$devip" ] || { echo "E1 沒連 Wi-Fi，請用 --backend 指定" >&2; exit 1; }
  ifc=$(route -n get "$devip" | awk '/interface:/{print $2}')
  BACKEND="http://$(ipconfig getifaddr "$ifc"):7700"
fi
BACKEND="${BACKEND:-http://127.0.0.1:7700}"
echo "後台地址：$BACKEND"

stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT
cp -R "$here/ui" "$stage/e1ui"
rm -rf "$stage/e1ui/tests"
sed -i '' "s#^var backendUrl = .*#var backendUrl = \"$BACKEND\";#" "$stage/e1ui/logic/config.js"
sed -i '' "s#^var showFps = .*#var showFps = $FPS;#" "$stage/e1ui/logic/config.js"

# 之前裝的臨時推流程式會搶按鍵，先停掉
sh_ "[ -x /oem/e1stream/e1stream.sh ] && /oem/e1stream/e1stream.sh stop-daemon; rm -rf /oem/e1ui" >/dev/null
"${ADB[@]}" push "$stage/e1ui" /oem/ >/dev/null
"${ADB[@]}" push "$here/device/ui-launcher.sh" /oem/SogouLunch.sh >/dev/null
sh_ "chmod 755 /oem/SogouLunch.sh; rm -f /tmp/e1ui.crashcount; sync"

# 結束目前的介面（原廠 SogouE1 或舊的 qmlscene）；inittab 會重新拉起 SogouLunchProbe.sh → /oem/SogouLunch.sh
sh_ "killall SogouE1 qmlscene 2>/dev/null; true" >/dev/null
sleep 5
sh_ "ps w | grep -E 'qmlscene|SogouE1' | grep -v grep; echo '--- /tmp/e1ui.log'; tail -8 /tmp/e1ui.log 2>/dev/null"
