import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/nav.js" as N
import "../components"

Rectangle {
    id: m
    width: T.size; height: T.size; color: T.bg
    property var st
    property bool open: false
    property string detail: ""
    property bool animated: true          // 测试里关掉滑入动画
    signal act(string name, var params)
    signal nav(string name)
    signal touched()
    readonly property bool isExternal: !!(st && st.mode === "external")
    readonly property real volume: st && st.volume !== undefined ? st.volume : 0.5
    // 拖滑条时显示手指位置对应的音量，松手后回到后台的音量
    property bool dragging: false
    property real dragVolume: 0
    readonly property real shownVolume: dragging ? dragVolume : volume
    readonly property var conn: st && st.conn ? st.conn : ({})

    y: open ? 0 : -T.size
    visible: y > -T.size
    Behavior on y { enabled: m.animated; NumberAnimation { duration: 200 } }

    onOpenChanged: if (open) { detail = ""; idle.restart(); }
    Timer { id: idle; interval: 5000; running: m.open; onTriggered: m.nav("overlay.close") }
    Timer { id: detailTimer; interval: 3000; onTriggered: m.detail = "" }

    function poke() { idle.restart(); m.touched(); }
    function volumeStep(v) { return Math.max(0, Math.min(1, Math.round(v * 10) / 10)); }
    function setVolume(v) { poke(); m.act("setVolume", { value: volumeStep(v) }); }
    // 滑条：请求节流到约 10 次/秒，值没变不发，松手补发
    Throttle { id: volOut; onSend: m.act("setVolume", { value: value }) }
    function dragVolumeTo(v) { poke(); dragging = true; dragVolume = volumeStep(v); volOut.push(dragVolume); }
    function endDrag() { volOut.finish(); dragging = false; }
    // 底部那行字临时换成 t，3 秒后恢复
    function showText(t) { detail = t; detailTimer.restart(); }
    function showDetail(key) {
        poke();
        if (key === "bt") showText(conn.bt === "connected" ? "蓝牙 · " + conn.btHost : "蓝牙 · 在电脑上配对");
        else if (key === "app") showText(conn.app === "connected" ? "电脑 · " + conn.appHost : "电脑 · 未连接");
        else showText(conn.wifi ? "Wi-Fi · " + conn.wifi : "Wi-Fi · 未连接");
    }

    // 背景：向上滑关闭（声明在最前面，所以在其他控件下层）
    MouseArea {
        anchors.fill: parent
        property real startY: 0
        onPressed: { startY = mouse.y; m.poke(); }
        onReleased: if (mouse.y - startY < -40) m.nav("overlay.close")
        onDoubleClicked: {}   // 接下 Qt 合成的双击（见 components/Tap.qml）
    }

    Rectangle {
        objectName: "capsule"
        x: 16; y: 18; width: 288; height: 64; radius: 32; color: T.track
        Rectangle {
            objectName: "capsuleThumb"
            y: 4; width: 140; height: 56; radius: 28; color: T.fgSoft
            x: m.isExternal ? 4 : 144
            Behavior on x { NumberAnimation { duration: 150 } }
        }
        Text {
            x: 4; y: 4; width: 140; height: 56
            horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter
            text: "外接"; color: m.isExternal ? T.onLight : T.muted
            font.pixelSize: T.px.title; font.family: T.fonts.text
        }
        Text {
            x: 144; y: 4; width: 140; height: 56
            horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter
            text: "录音笔"; color: m.isExternal ? T.muted : T.onLight
            font.pixelSize: T.px.title; font.family: T.fonts.text
        }
        Tap {
            anchors.fill: parent
            onTapped: {
                m.poke();
                if ((x < width / 2) === m.isExternal) return;                       // 点的是当前模式那一半
                if (!N.canSwitchMode(m.st)) { m.showText("先保存录音"); return; }    // 录音中不能切换（设计文档 5.4）
                m.nav("mode.switch");
            }
        }
    }

    Rectangle {
        objectName: "volMinus"
        x: 16; y: 94; width: 60; height: 60; radius: 30; color: T.track
        Text { anchors.centerIn: parent; text: "−"; color: T.fg; font.pixelSize: T.px.listMain }
        Tap { anchors.fill: parent; onTapped: m.setVolume(m.volume - 0.1) }
    }
    Item {
        objectName: "volSlider"
        x: 88; y: 104; width: 144; height: 40
        Rectangle { y: 16; width: parent.width; height: 8; radius: 4; color: T.knobOff }
        Rectangle { y: 16; width: parent.width * m.shownVolume; height: 8; radius: 4; color: T.fgSoft }
        Rectangle { objectName: "volKnob"; y: 2; width: 36; height: 36; radius: 18; color: T.fgSoft; x: parent.width * m.shownVolume - 18 }
        MouseArea {
            anchors.fill: parent
            onPressed: m.dragVolumeTo(mouse.x / width)
            onPositionChanged: m.dragVolumeTo(mouse.x / width)
            onReleased: m.endDrag()
            onCanceled: m.endDrag()
            onDoubleClicked: {}
        }
    }
    Rectangle {
        objectName: "volPlus"
        x: 244; y: 94; width: 60; height: 60; radius: 30; color: T.track
        Text { anchors.centerIn: parent; text: "+"; color: T.fg; font.pixelSize: T.px.listMain }
        Tap { anchors.fill: parent; onTapped: m.setVolume(m.volume + 0.1) }
    }

    Repeater {
        model: [ { key: "bt", label: "蓝牙", cx: 64 },
                 { key: "app", label: "电脑", cx: 160 },
                 { key: "wifi", label: "Wi-Fi", cx: 256 } ]
        delegate: Rectangle {
            objectName: "btn_" + modelData.key
            property bool lit: modelData.key === "wifi" ? !!m.conn.wifi : m.conn[modelData.key] === "connected"
            x: modelData.cx - 42; y: 172; width: 84; height: 84; radius: 42
            color: lit ? T.fgSoft : T.track
            Text {
                anchors.centerIn: parent
                text: modelData.label; color: parent.lit ? T.onLight : T.muted
                font.pixelSize: T.px.small; font.family: T.fonts.text
            }
            Tap { anchors.fill: parent; onTapped: m.showDetail(modelData.key) }
        }
    }

    Text {
        objectName: "footer"
        x: 10; width: 300; y: 276
        horizontalAlignment: Text.AlignHCenter; elide: Text.ElideRight
        text: m.detail !== "" ? m.detail
            : ((m.conn.appHost || m.conn.btHost || "未连接") + " · " + (m.conn.wifi || "无 Wi-Fi")
               + " · " + (m.st && m.st.battery ? m.st.battery.pct : 0) + "%")
        color: T.muted; font.pixelSize: T.px.small; font.family: T.fonts.text
    }
}
