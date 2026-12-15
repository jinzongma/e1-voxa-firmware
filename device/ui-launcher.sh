#!/bin/sh
# E1 新界面启动脚本，安装位置 /oem/SogouLunch.sh。
# 原厂 /usr/bin/SogouLunchProbe.sh 由 inittab 守护：/oem/SogouLunch.sh 存在就执行它，否则执行原厂界面。
# 删除 /oem/SogouLunch.sh 即可恢复原厂界面。
export QT_QPA_FB_DRM=1
export QT_QPA_PLATFORM=linuxfb:fb=/dev/fb0:size=320x320:mmSize=320x320:offset=0x0:tty=/dev/ttyS4
export QMLSCENE_DEVICE=softwarecontext
export QT_QPA_EVDEV_KEYBOARD_PARAMETERS=/dev/input/event3:/dev/input/event1
export QT_QPA_EVDEV_TOUCHSCREEN_PARAMETERS=/dev/input/event0:rotate=0
export QT_QPA_FONTDIR=/usr/share/fonts
export QT_QPA_PLATFORM_PLUGIN_PATH=/usr/lib/qt/plugins/

UI=/oem/e1ui
LOG=/tmp/e1ui.log
CNT=/tmp/e1ui.crashcount
E1D=/oem/e1d/e1d-run.sh

# 安全阀：新界面连续 3 次都在 10 秒内退出，就回退到原厂界面，避免一直卡在崩溃循环里
n=$(cat "$CNT" 2>/dev/null || echo 0)
if [ "$n" -ge 3 ]; then
    echo "$(date) 新界面连续崩溃 $n 次，回退原厂界面" >> "$LOG"
    [ -x "$E1D" ] && "$E1D" stop # 原廠程式要用音訊和藍牙，先停掉後台（後台設計文件 §10.1）
    exec /usr/bin/SogouLunch.sh
fi

# main.qml 不存在时 qmlscene 不会退出而是弹出"打开文件"对话框，所以这里直接算一次失败
if [ ! -f "$UI/main.qml" ]; then
    echo "$(date) 找不到 $UI/main.qml" >> "$LOG"
    echo $((n + 1)) > "$CNT"
    sleep 1
    exit 1
fi

[ -x "$E1D" ] && "$E1D" start # 後台已經在跑就什麼都不做（flock）
start=$(date +%s)
echo "$(date) 启动新界面" >> "$LOG"
qmlscene "$UI/main.qml" >> "$LOG" 2>&1
if [ $(( $(date +%s) - start )) -lt 10 ]; then
    echo $((n + 1)) > "$CNT"
else
    echo 0 > "$CNT"
fi
exit 1
