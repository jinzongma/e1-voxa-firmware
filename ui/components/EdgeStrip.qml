import QtQuick 2.9
import "../logic/gestures.js" as G

// 螢幕邊緣的一條：頂部下拉選單、左右滑出捷徑頁（UI 規格 5.1、螢幕捷徑頁設計 3.1）。
// 座標換成整個螢幕的座標再判斷（這一條的 x、y 加上手指在條裡的位置；條要直接放在 App 底下）。
MouseArea {
    id: strip
    property bool sides: false        // 是否判定捷徑頁（只在外接模式）
    property var start: null
    signal touched()
    signal gesture(string name)       // "menu"、"left"、"right"

    function at(mouse) { return { x: strip.x + mouse.x, y: strip.y + mouse.y, t: Date.now() }; }
    onPressed: { start = at(mouse); touched(); }
    onPositionChanged: {
        if (!start) return;
        var r = G.edgeGesture(start, at(mouse), sides);
        if (r === "pending") return;
        start = null;
        if (r !== "no") gesture(r);
    }
    onReleased: start = null
    onDoubleClicked: {}   // 接下 Qt 合成的雙擊（見 components/Tap.qml）
}
