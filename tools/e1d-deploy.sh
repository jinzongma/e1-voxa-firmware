#!/usr/bin/env bash
# 建置 e1d 並部署到 E1（設計文件 §10.3）：/oem/e1d/{e1d,e1d-run.sh}、/oem/SogouLunch.sh；
# /oem/e1d/config.json 只在設備上還沒有時才推，免得蓋掉之後改過的設定。
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
sh_() { "${ADB[@]}" shell "$*" 2>&1 | tr -d '\r'; }

"$here/tools/e1d-build.sh"
"${ADB[@]}" get-state >/dev/null 2>&1 || { echo "找不到 adb 設備" >&2; exit 1; }
sh_ "[ -x /oem/e1d/e1d-run.sh ] && /oem/e1d/e1d-run.sh stop; mkdir -p /oem/e1d" >/dev/null
"${ADB[@]}" push "$here/backend/out/e1d" /oem/e1d/e1d >/dev/null
"${ADB[@]}" push "$here/device/e1d-run.sh" /oem/e1d/e1d-run.sh >/dev/null
"${ADB[@]}" push "$here/device/ui-launcher.sh" /oem/SogouLunch.sh >/dev/null
if [ "$(sh_ '[ -f /oem/e1d/config.json ] && echo yes || echo no')" = "no" ]; then
  "${ADB[@]}" push "$here/device/e1d-config.json" /oem/e1d/config.json >/dev/null
fi
sh_ "chmod 755 /oem/e1d/e1d /oem/e1d/e1d-run.sh /oem/SogouLunch.sh; sync; /oem/e1d/e1d-run.sh start" >/dev/null
sleep 12
sh_ "ps w | grep -E 'e1d|bluetoothd' | grep -v grep; echo '--- /tmp/e1d.log'; tail -15 /tmp/e1d.log"
