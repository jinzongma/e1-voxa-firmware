#!/bin/sh
# e1d 守護腳本（設計文件 §10.2），安裝位置 /oem/e1d/e1d-run.sh。
#   e1d-run.sh start   在背景啟動守護迴圈（已經在跑就什麼都不做），立刻返回
#   e1d-run.sh stop    結束守護迴圈、e1d 和藍牙子程序
#   e1d-run.sh loop    （內部用）守護迴圈本體，由 start 透過 flock 啟動
# E1 重開機後經 adb 執行時環境裡沒有 PATH（adbd 由 udev 帶起），子程序會找不到指令
export PATH=/sbin:/usr/sbin:/bin:/usr/bin
DIR=/oem/e1d
LOCK=/tmp/e1d.lock
PIDF=/tmp/e1d-run.pid
RUNLOG=/tmp/e1d-run.log
VARLIB=/userdata/e1/varlib

# /var/lib 在唯讀分區上，BlueZ 存不了配對資料；改用 /userdata 裡的目錄（設計文件 §4.2）
prepare_varlib() {
    if [ ! -d "$VARLIB" ]; then
        mkdir -p "$VARLIB/bluetooth" && chmod 700 "$VARLIB/bluetooth"
        cp -a /var/lib/alsa "$VARLIB/alsa" 2>/dev/null || mkdir -p "$VARLIB/alsa"
        ln -s /tmp/dbus "$VARLIB/dbus"
        ln -s /tmp "$VARLIB/misc"
    fi
    grep -q " /var/lib " /proc/mounts || mount -o bind "$VARLIB" /var/lib
}

case "$1" in
start)
    flock -n "$LOCK" true || exit 0 # 已經有一份在跑
    rm -f "$PIDF"
    # setsid：不跟著呼叫者（介面啟動腳本或 adb shell）一起結束；flock -n：已經有一份就直接返回
    setsid flock -n "$LOCK" "$0" loop </dev/null >/dev/null 2>&1 &
    # 等迴圈真的起來（寫出 pid 檔）才返回：adb shell 一結束就會收掉還沒脫離的子程序（E1 上實測）
    i=0
    while [ ! -f "$PIDF" ] && [ $i -lt 40 ]; do
        usleep 50000
        i=$((i + 1))
    done
    ;;
loop)
    echo $$ > "$PIDF"
    prepare_varlib
    while true; do
        echo "$(date) 啟動 e1d" >> "$RUNLOG"
        # 關掉 3–9 號 fd 再跑 e1d：busybox flock 把鎖開在 fd 3、沒有 -o，不關的話 e1d 帶起的
        # wpa_supplicant／udhcpc 會一直拿著鎖，stop 之後 start 以為還有一份在跑就直接返回（2026-11-18 部署時遇到）
        "$DIR/e1d" 3<&- 4<&- 5<&- 6<&- 7<&- 8<&- 9<&- >> "$RUNLOG" 2>&1
        echo "$(date) e1d 結束（$?），1 秒後重啟" >> "$RUNLOG"
        sleep 1
    done
    ;;
stop)
    [ -f "$PIDF" ] && kill "$(cat "$PIDF")" 2>/dev/null
    rm -f "$PIDF"
    killall e1d 2>/dev/null
    sleep 2 # 讓 e1d 收掉 bluetoothd、arecord、aplay
    killall bluetoothd rtk_hciattach 2>/dev/null
    true
    ;;
*)
    echo "用法：$0 start|stop" >&2
    exit 1
    ;;
esac
