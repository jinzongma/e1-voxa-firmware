import QtQuick 2.9
import "../logic/theme.js" as T
import "../components"

Rectangle {
    id: o
    width: T.size; height: T.size; color: T.bg
    property real progress: 0
    property string targetLabel: "录音笔"

    Ring { objectName: "ring"; sweep: o.progress * 360; arcColor: T.fgSoft }
    Text {
        anchors.horizontalCenter: parent.horizontalCenter; y: 122
        text: "松手取消"; color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Text {
        objectName: "title"
        anchors.horizontalCenter: parent.horizontalCenter; y: 158
        text: "切换到" + o.targetLabel; color: T.fg
        font.pixelSize: T.px.modeTitle; font.family: T.fonts.text; font.weight: Font.Medium
    }
}
