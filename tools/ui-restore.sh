#!/usr/bin/env bash
# 恢復原廠介面：停掉後台 e1d、刪除 /oem/SogouLunch.sh、結束新介面；inittab 會拉起原廠 SogouE1。
set -euo pipefail
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
"${ADB[@]}" shell '[ -x /oem/e1d/e1d-run.sh ] && /oem/e1d/e1d-run.sh stop; rm -f /oem/SogouLunch.sh; sync; killall qmlscene 2>/dev/null; sleep 5; ps w | grep -E "qmlscene|SogouE1|e1d" | grep -v grep' | tr -d '\r'
echo "已恢復原廠介面。/oem/e1ui、/oem/e1d 仍保留，徹底刪除可執行：adb shell rm -rf /oem/e1ui /oem/e1d"
