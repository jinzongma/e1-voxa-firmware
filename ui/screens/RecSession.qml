import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/format.js" as F
import "../logic/ring.js" as R
import "../components"

Item {
    id: s
    width: T.size; height: T.size
    property var st
    property string flash: ""
    readonly property bool paused: !!(st && st.rec && st.rec.state === "paused")
    readonly property real elapsed: st && st.rec ? st.rec.elapsed : 0
    readonly property int marks: st && st.rec ? st.rec.marks : 0

    // 只有标记数「增加」才闪提示；创建时的初始值不算
    property int lastMarks: -1
    onMarksChanged: {
        if (lastMarks >= 0 && marks > lastMarks) { flash = "已标记 " + marks; flashTimer.restart(); }
        lastMarks = marks;
    }
    Component.onCompleted: lastMarks = marks
    Timer { id: flashTimer; interval: 800; onTriggered: s.flash = "" }

    Ring {
        objectName: "ring"
        sweep: R.minuteSweep(s.elapsed)
        arcColor: s.paused ? T.dim : T.accent
    }
    Rectangle {
        objectName: "recDot"
        width: 14; height: 14; radius: 7; color: T.accent
        anchors.horizontalCenter: parent.horizontalCenter; y: 95
        visible: !s.paused
        SequentialAnimation on opacity {
            running: s.visible && !s.paused; loops: Animation.Infinite   // 页面隐藏时不闪
            NumberAnimation { to: 0.2; duration: 500 }
            NumberAnimation { to: 1; duration: 500 }
        }
    }
    Text {
        objectName: "time"
        anchors.centerIn: parent; anchors.verticalCenterOffset: 4
        text: F.duration(s.elapsed); color: s.paused ? T.muted : T.fg
        font.pixelSize: F.durationSize(s.elapsed); font.family: T.fonts.num; font.weight: Font.Medium
    }
    Text {
        objectName: "sub"
        anchors.horizontalCenter: parent.horizontalCenter; y: 202
        text: s.flash !== "" ? s.flash : (s.paused ? "已暂停" : F.marks(s.marks))
        color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Corners {
        topLeft: "录音"
        battery: s.st && s.st.battery ? s.st.battery.pct : 0
        charging: !!(s.st && s.st.battery && s.st.battery.charging)
        bottomLeft: "标记"
        bottomRight: s.paused ? "继续" : "暂停"; bottomRightActive: s.paused
    }
}
