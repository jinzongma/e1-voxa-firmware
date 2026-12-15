import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/format.js" as F
import "../components"

Item {
    id: s
    width: T.size; height: T.size
    property var st
    property date now: new Date()

    Timer { interval: 1000; repeat: true; running: s.visible; onTriggered: s.now = new Date() }

    Ring { sweep: 0 }
    Text {
        objectName: "date"
        anchors.horizontalCenter: parent.horizontalCenter; y: 84
        text: F.dateLine(s.now); color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Text {
        objectName: "clock"
        anchors.centerIn: parent; anchors.verticalCenterOffset: 6
        text: F.clock(s.now); color: T.fg
        font.pixelSize: T.px.clock; font.family: T.fonts.num; font.weight: Font.Medium
    }
    Text {
        objectName: "free"
        anchors.horizontalCenter: parent.horizontalCenter; y: 206
        text: F.freeHours(s.st && s.st.rec ? s.st.rec.freeHours : 0); color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Corners {
        topLeft: "录音"
        battery: s.st && s.st.battery ? s.st.battery.pct : 0
        charging: !!(s.st && s.st.battery && s.st.battery.charging)
        bottomLeft: "列表"
        bottomRight: "录音"; bottomRightActive: true
    }
}
