import QtQuick 2.9
// 连续手势（拖进度、调音量）的发送节流：第一个值立刻发，之后最多每 interval 毫秒发一次最新的值，
// 和上次发出的值相同就不发；松手时调用 finish()，立刻补发最后一个值，下一次手势重新开始。
Timer {
    id: th
    interval: 100
    signal send(var value)
    property var pending
    property var lastSent
    property bool hasPending: false
    property bool hasSent: false

    function push(v) {
        pending = v; hasPending = true;
        if (!running) flush();
    }
    function flush() {
        if (!hasPending) return;
        hasPending = false;
        if (hasSent && pending === lastSent) return;
        lastSent = pending; hasSent = true;
        send(pending);
        start();                 // 冷却期内的新值先存着，到点再发
    }
    function finish() {
        stop(); flush(); stop();
        hasSent = false;
    }
    onTriggered: flush()
}
