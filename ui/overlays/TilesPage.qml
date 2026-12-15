import QtQuick 2.9
import "../logic/theme.js" as T

// 螢幕捷徑頁（螢幕捷徑頁設計 §4）：左右各一頁，3×2 六格。點一格讓 Voxa 在電腦上執行，然後回到觸控板。
// 整頁只用一個 MouseArea：放開時位移不到 8px 算點擊（照座標找格子），往回滑超過 40px 就關閉。
Rectangle {
    id: p
    width: T.size; height: T.size; color: T.bg
    property string side: "left"          // "left" 或 "right"
    property bool open: false
    property var st
    property bool animated: true          // 測試裡關掉滑入動畫
    property int idleMs: 5000
    property string detail: ""
    property int flashing: -1             // 正在反白的格子
    signal act(string name, var params)
    signal nav(string name)
    signal touched()

    readonly property var names: {
        var t = st && st.tiles ? st.tiles[side] : null;
        var out = [];
        for (var i = 0; i < 6; i++) out.push(t && typeof t[i] === "string" ? t[i] : "");
        return out;
    }
    readonly property bool online: !!(st && st.conn && st.conn.app === "connected")
    readonly property real closedX: side === "left" ? -T.size : T.size

    x: open ? 0 : closedX
    visible: x !== closedX
    Behavior on x { enabled: p.animated; NumberAnimation { duration: 200 } }

    // 關掉、重開都停掉反白和提示的計時：上一次留下的不能關掉這一次的頁面，也不能擋住這一次的點擊
    onOpenChanged: {
        flashTimer.stop(); detailTimer.stop();
        if (open) { detail = ""; flashing = -1; idle.restart(); }
    }
    Timer { id: idle; interval: p.idleMs; running: p.open; onTriggered: p.nav("overlay.close") }
    Timer { id: detailTimer; objectName: "detailTimer"; interval: 3000; onTriggered: p.detail = "" }
    Timer { id: flashTimer; objectName: "flashTimer"; interval: 150
            onTriggered: { p.flashing = -1; if (p.open) p.nav("overlay.close"); } }

    function cellX(i) { return 8 + (i % 3) * 104; }
    function cellY(i) { return 56 + Math.floor(i / 3) * 104; }
    function tileAt(x, y) {
        for (var i = 0; i < 6; i++)
            if (x >= cellX(i) && x < cellX(i) + 96 && y >= cellY(i) && y < cellY(i) + 96) return i;
        return -1;
    }
    function poke() { idle.restart(); p.touched(); }
    function tap(i) {
        if (i < 0 || flashTimer.running || !online) return;   // 點在空白處、已經在關、電腦沒連：只算一次操作
        if (names[i] === "") { detail = "在 Voxa 里设置"; detailTimer.restart(); return; }
        flashing = i;
        p.act("haptic.tick", {});
        p.act("tile.run", { page: side, index: i });
        flashTimer.restart();
    }

    MouseArea {
        anchors.fill: parent
        property real sx: 0
        property real sy: 0
        onPressed: { sx = mouse.x; sy = mouse.y; p.poke(); }
        onReleased: {
            var dx = mouse.x - sx, dy = mouse.y - sy;
            if ((p.side === "left" && dx < -40) || (p.side === "right" && dx > 40)) p.nav("overlay.close");
            else if (Math.abs(dx) <= 8 && Math.abs(dy) <= 8) p.tap(p.tileAt(sx, sy));
        }
        onDoubleClicked: {}   // 接下 Qt 合成的雙擊（見 components/Tap.qml）；點擊只看 onReleased
    }

    Repeater {
        model: 6
        delegate: Rectangle {
            objectName: "tile_" + index
            x: p.cellX(index); y: p.cellY(index)
            width: 96; height: 96; radius: 24
            color: p.flashing === index ? T.fgSoft : T.track
            Text {
                objectName: "tileText_" + index
                anchors.centerIn: parent; width: 88
                horizontalAlignment: Text.AlignHCenter
                wrapMode: Text.WrapAnywhere; maximumLineCount: 2
                text: p.names[index] !== "" ? p.names[index] : "＋"
                color: p.flashing === index ? T.onLight
                     : (p.names[index] === "" ? T.dim : (p.online ? T.fg : T.muted))
                font.pixelSize: T.px.small; font.family: T.fonts.text
            }
        }
    }

    Text {
        objectName: "tilesFooter"
        anchors.horizontalCenter: parent.horizontalCenter; y: 270
        text: !p.online ? "电脑未连接" : (p.detail !== "" ? p.detail : (p.side === "left" ? "● ○" : "○ ●"))
        color: T.muted; font.pixelSize: T.px.small; font.family: T.fonts.text
    }
}
