#!/usr/bin/env bash
# 恢復原廠介面：停掉 e1d、刪除 /oem/SogouLunch.sh，inittab 會拉起原廠程式。
#   ./uninstall.sh           恢復原廠介面，保留 /oem/e1d、/oem/e1ui（之後可以直接再裝）
#   ./uninstall.sh --purge   另外刪除 /oem/e1d、/oem/e1ui
# 錄音檔（/mnt/sdcard/E1）和藍牙配對資料（/userdata/e1）都不刪。
set -euo pipefail
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
sh_() { "${ADB[@]}" shell "$*" 2>&1 | tr -d '\r'; }

PURGE=false
case "${1:-}" in
  "") ;;
  --purge) PURGE=true ;;
  *) echo "用法：$0 [--purge]" >&2; exit 1 ;;
esac

command -v adb >/dev/null || { echo "找不到 adb，请先安装 Android Platform Tools" >&2; exit 1; }
"${ADB[@]}" get-state >/dev/null 2>&1 || { echo "找不到 adb 设备：确认 E1 已用 USB 连上电脑" >&2; exit 1; }

sh_ "[ -x /oem/e1d/e1d-run.sh ] && /oem/e1d/e1d-run.sh stop; rm -f /oem/SogouLunch.sh; sync; killall qmlscene 2>/dev/null; true" >/dev/null
if $PURGE; then
  sh_ "rm -rf /oem/e1ui /oem/e1d; sync" >/dev/null
fi
sleep 5
sh_ "ps w | grep -E 'qmlscene|SogouE1|/oem/e1d/e1d' | grep -v grep"
if $PURGE; then
  echo "已恢复原厂界面，并删除了 /oem/e1d、/oem/e1ui。"
else
  echo "已恢复原厂界面。/oem/e1d、/oem/e1ui 还在，彻底删除请运行：./uninstall.sh --purge"
fi
