#!/usr/bin/env bash
# 用 adb 把這個固件包裝進搜狗 E1，並切換到新介面。
#   ./install.sh                          安裝
#   ADB_SERIAL=<序號> ./install.sh         電腦接了好幾台 adb 設備時指定 E1
# 只改動 /oem/e1d、/oem/e1ui、/oem/SogouLunch.sh，系統分區不動；恢復原廠介面：./uninstall.sh
# /oem/e1d/config.json 已經存在就不覆蓋，保留之前改過的設定。
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
# E1 的 adbd 不傳回退出碼，所以只看輸出文字
sh_() { "${ADB[@]}" shell "$*" 2>&1 | tr -d '\r'; }

command -v adb >/dev/null || { echo "找不到 adb，请先安装 Android Platform Tools" >&2; exit 1; }
"${ADB[@]}" get-state >/dev/null 2>&1 || { echo "找不到 adb 设备：确认 E1 已用 USB 连上电脑、已开启 adb；接了多台设备时用 ADB_SERIAL 指定" >&2; exit 1; }

# 先核對檔案，免得把下載不完整的包裝上去
if command -v sha256sum >/dev/null; then sum=(sha256sum -c --quiet); else sum=(shasum -a 256 -c --quiet); fi
(cd "$here" && "${sum[@]}" SHA256SUMS) || { echo "文件校验失败，请重新下载" >&2; exit 1; }

echo "停止旧的后台程序……"
sh_ "[ -x /oem/e1d/e1d-run.sh ] && /oem/e1d/e1d-run.sh stop; [ -x /oem/e1stream/e1stream.sh ] && /oem/e1stream/e1stream.sh stop-daemon; mkdir -p /oem/e1d; rm -rf /oem/e1ui" >/dev/null

echo "复制文件……"
"${ADB[@]}" push "$here/e1d/e1d" /oem/e1d/e1d >/dev/null
"${ADB[@]}" push "$here/e1d/e1d-run.sh" /oem/e1d/e1d-run.sh >/dev/null
if [ "$(sh_ '[ -f /oem/e1d/config.json ] && echo yes || echo no')" = "no" ]; then
  "${ADB[@]}" push "$here/e1d/config.json" /oem/e1d/config.json >/dev/null
fi
"${ADB[@]}" push "$here/e1ui" /oem/ >/dev/null
"${ADB[@]}" push "$here/SogouLunch.sh" /oem/SogouLunch.sh >/dev/null
sh_ "chmod 755 /oem/e1d/e1d /oem/e1d/e1d-run.sh /oem/SogouLunch.sh; rm -f /tmp/e1ui.crashcount; sync" >/dev/null

echo "启动后台和新界面……"
sh_ "/oem/e1d/e1d-run.sh start" >/dev/null
# 結束目前的介面（原廠 SogouE1 或舊的 qmlscene）；inittab 會重新拉起 /oem/SogouLunch.sh
sh_ "killall SogouE1 qmlscene 2>/dev/null; true" >/dev/null
sleep 12
procs="$(sh_ "ps w | grep -E '/oem/e1d/e1d|qmlscene' | grep -v grep")"
echo "$procs"
if grep -q '/oem/e1d/e1d' <<<"$procs" && grep -q 'qmlscene' <<<"$procs"; then
  echo "安装完成。"
else
  echo "后台或界面没有起来，请看 E1 上的 /tmp/e1d.log 和 /tmp/e1ui.log（adb shell tail /tmp/e1d.log）" >&2
  exit 1
fi
