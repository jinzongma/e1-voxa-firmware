import QtQuick 2.9
import "../logic/theme.js" as T
import "../components"

Rectangle {
    id: o
    width: T.size; height: T.size; color: T.bg
    signal act(string name, var params)

    Repeater {
        model: [ { name: "power.off", label: "关机", cx: 100 },
                 { name: "power.reboot", label: "重启", cx: 220 } ]
        delegate: Rectangle {
            objectName: modelData.name
            x: modelData.cx - 45; y: 105; width: 90; height: 90; radius: 45; color: T.track
            Text {
                anchors.centerIn: parent
                text: modelData.label; color: T.fg
                font.pixelSize: T.px.title; font.family: T.fonts.text
            }
            Tap { anchors.fill: parent; onTapped: o.act(modelData.name, {}) }
        }
    }
    Text {
        anchors.horizontalCenter: parent.horizontalCenter; y: 240
        text: "按中键取消"; color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
}
