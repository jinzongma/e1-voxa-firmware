import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/format.js" as F
import "../logic/ring.js" as R
import "../components"

Item {
    id: s
    width: T.size; height: T.size
    property var st
    signal touched()
    readonly property string mic: st && st.mic ? st.mic.state : "off"
    readonly property bool btOk: !!(st && st.conn && st.conn.bt === "connected")
    property real level: 0
    property bool touching: false
    property bool hintSeen: false
    property string startZone: ""

    // 电平平滑，30fps
    Timer {
        interval: 33; repeat: true
        running: s.visible && (s.mic !== "off" || s.level > 0.01)
        onTriggered: s.level = R.smooth(s.level, s.mic !== "off" && s.st ? s.st.mic.level : 0, 33)
    }

    Ring {
        id: ring
        objectName: "ring"
        sweep: s.mic !== "off" ? R.levelSweep(s.level) : 0
        arcColor: T.accent
    }
    Rectangle {
        objectName: "inner"
        x: T.cx - T.innerR; y: T.cy - T.innerR
        width: T.innerR * 2; height: width; radius: T.innerR
        color: T.innerFill; border.color: T.innerStroke; border.width: 1
    }
    Text {
        objectName: "hint"
        anchors.centerIn: parent
        visible: s.mic === "off"
        horizontalAlignment: Text.AlignHCenter
        text: !s.btOk ? "未连接\n下拉配对" : (s.hintSeen ? "" : "触控板")
        color: T.dim
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Column {
        objectName: "micInfo"
        anchors.centerIn: parent
        visible: s.mic !== "off"
        opacity: s.touching ? 0.2 : 1
        Behavior on opacity { NumberAnimation { duration: 150 } }
        Text {
            objectName: "micTime"
            anchors.horizontalCenter: parent.horizontalCenter
            text: F.duration(s.st && s.st.mic ? s.st.mic.elapsed : 0); color: T.fg
            font.pixelSize: T.px.mid; font.family: T.fonts.num; font.weight: Font.Medium
        }
        Text {
            anchors.horizontalCenter: parent.horizontalCenter
            text: "收音中"; color: T.accent
            font.pixelSize: T.px.small; font.family: T.fonts.text
        }
    }

    // 触摸反馈：白点 + 光圈；第二个手指一个小点
    Rectangle {
        objectName: "halo"
        width: 48; height: 48; radius: 24; color: T.fgSoft
        x: dot.x + dot.width / 2 - width / 2; y: dot.y + dot.height / 2 - height / 2
        opacity: dot.opacity * 0.25
    }
    Rectangle { id: dot; objectName: "dot"; width: 16; height: 16; radius: 8; color: T.fgSoft; opacity: 0 }
    Rectangle { id: dot2; objectName: "dot2"; width: 16; height: 16; radius: 8; color: T.fgSoft; opacity: 0 }

    NumberAnimation { id: dotFade; target: dot; property: "opacity"; to: 0; duration: 150 }
    ParallelAnimation {
        id: pulse
        NumberAnimation { target: dot; property: "scale"; from: 1; to: 1.4; duration: 150 }
        NumberAnimation { target: dot; property: "opacity"; from: 1; to: 0; duration: 150 }
        onStopped: dot.scale = 1
    }
    Timer { id: feedbackHold; interval: 300; onTriggered: feedbackFade.start() }
    NumberAnimation { id: feedbackFade; target: ring; property: "feedbackOpacity"; to: 0; duration: 200 }

    MultiPointTouchArea {
        anchors.fill: parent
        maximumTouchPoints: 2
        mouseEnabled: true
        touchPoints: [ TouchPoint { id: tp1 }, TouchPoint { id: tp2 } ]
        property real downAt: 0
        property real downX: 0
        property real downY: 0
        onPressed: {
            if (!s.touching) { downAt = Date.now(); downX = tp1.x; downY = tp1.y; s.startZone = R.zone(tp1.x, tp1.y); }
            s.touched();
            s.track();
        }
        onUpdated: s.track()
        onReleased: {
            s.track();
            if (!tp1.pressed && !tp2.pressed) {
                var quick = Date.now() - downAt < 200 && Math.abs(tp1.x - downX) < 8 && Math.abs(tp1.y - downY) < 8;
                if (quick && R.zone(downX, downY) === "inner") { dotFade.stop(); pulse.restart(); }
                s.startZone = "";
            }
        }
        onCanceled: {
            s.track();
            dot2.opacity = 0;
            dotFade.restart();
            s.startZone = "";
        }
    }

    function track() {
        touching = tp1.pressed || tp2.pressed;
        if (tp1.pressed) {
            hintSeen = true;
            var z = startZone;
            if (z === "inner") {
                dotFade.stop(); pulse.stop();
                dot.x = tp1.x - dot.width / 2; dot.y = tp1.y - dot.height / 2; dot.opacity = 1;
            } else if (z === "outer") {
                feedbackFade.stop();
                ring.feedbackStart = R.angleAt(tp1.x, tp1.y);
                ring.feedbackOpacity = 0.5;
                feedbackHold.restart();
            }
        }
        if (tp2.pressed) { dot2.x = tp2.x - 8; dot2.y = tp2.y - 8; dot2.opacity = 1; }
        else dot2.opacity = 0;
        if (!touching && !pulse.running) dotFade.restart();
    }

    Corners {
        topLeft: "外接"
        battery: s.st && s.st.battery ? s.st.battery.pct : 0
        charging: !!(s.st && s.st.battery && s.st.battery.charging)
        bottomLeft: s.st && s.st.keys ? s.st.keys.left : ""
        bottomRight: s.mic === "ptt" ? "松开结束" : (s.mic === "on" ? "点按关闭" : (s.st && s.st.keys ? s.st.keys.right : ""))
        bottomRightActive: s.mic !== "off"
    }
}
