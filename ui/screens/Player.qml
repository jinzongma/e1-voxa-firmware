import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/format.js" as F
import "../logic/ring.js" as R
import "../logic/gestures.js" as G
import "../components"

Item {
    id: s
    width: T.size; height: T.size
    property var st
    signal act(string name, var params)
    signal touched()
    readonly property var noPlayer: ({ state: "paused", pos: 0, dur: 0, marks: [] })   // 固定的兜底对象
    readonly property var p: st && st.player ? st.player : noPlayer
    // 每次状态推送都是新的 marks 数组：按内容生成一个 key，只有内容变了才重新算标记角度、重绘圆环
    readonly property string marksKey: JSON.stringify({ m: p.marks || [], d: p.dur })
    readonly property var markAngles: angles(marksKey)
    function angles(key) { var o = JSON.parse(key); return R.markAngles(o.m, o.d); }
    readonly property real volume: st && st.volume !== undefined ? st.volume : 0.5
    property bool volVisible: false
    property real shownVolume: volume
    // 拖进度时显示手指位置，松手后回到后台的进度
    property bool scrubbing: false
    property real scrubPos: 0
    readonly property real shownPos: scrubbing ? scrubPos : p.pos

    Ring {
        objectName: "ring"
        sweep: R.progressSweep(s.shownPos, s.p.dur)
        arcColor: T.fgSoft
        marks: s.markAngles
    }
    Text {
        objectName: "pos"
        x: 0; width: 300; y: 120
        horizontalAlignment: Text.AlignHCenter
        text: F.duration(s.shownPos); color: T.fg
        font.pixelSize: T.px.mid; font.family: T.fonts.num; font.weight: Font.Medium
    }
    Text {
        objectName: "dur"
        x: 0; width: 300; y: 186
        horizontalAlignment: Text.AlignHCenter
        text: "共 " + F.duration(s.p.dur); color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Item {
        objectName: "volBar"
        x: 252; y: 112; width: 12; height: 96
        opacity: s.volVisible ? 1 : 0
        Behavior on opacity { NumberAnimation { duration: 200 } }
        Rectangle { anchors.fill: parent; radius: 6; color: T.knobOff }
        Rectangle {
            width: 12; radius: 6; color: T.fgSoft
            anchors.bottom: parent.bottom
            height: Math.max(12, parent.height * s.shownVolume)
        }
    }
    Timer { id: volHide; interval: 1500; onTriggered: s.volVisible = false }

    // 拖动时的请求节流到约 10 次/秒，松手补发最后的值
    Throttle { id: seekOut; onSend: s.act("player.seek", { pos: value }) }
    Throttle { id: volOut; onSend: s.act("setVolume", { value: value }) }
    function endGesture() { seekOut.finish(); volOut.finish(); scrubbing = false; }

    MouseArea {
        anchors.fill: parent
        property string zone: ""
        property real lastAngle: 0
        property real startY: 0
        property real startVol: 0
        property real pendingPos: 0
        onPressed: {
            s.touched();
            zone = R.zone(mouse.x, mouse.y);
            lastAngle = R.angleAt(mouse.x, mouse.y);
            startY = mouse.y; startVol = s.volume; pendingPos = s.p.pos;
        }
        onPositionChanged: {
            if (zone === "outer") {
                var a = R.angleAt(mouse.x, mouse.y);
                pendingPos = G.scrub(pendingPos, s.p.dur, lastAngle, a);
                lastAngle = a;
                s.scrubPos = pendingPos; s.scrubbing = true;
                seekOut.push(pendingPos);
            } else if (zone === "inner") {
                var v = G.volumeAfterSwipe(startVol, mouse.y - startY);
                s.shownVolume = v; s.volVisible = true; volHide.restart();
                volOut.push(v);
            }
        }
        onReleased: s.endGesture()
        onCanceled: s.endGesture()
        onDoubleClicked: {}   // 接下 Qt 合成的双击（见 components/Tap.qml）
    }
    Corners {
        topLeft: "录音"
        battery: s.st && s.st.battery ? s.st.battery.pct : 0
        charging: !!(s.st && s.st.battery && s.st.battery.charging)
        bottomLeft: "上个标记"
        bottomRight: s.p.state === "playing" ? "暂停" : "播放"
    }
}
