import QtQuick 2.9
import "../logic/theme.js" as T

Item {
    id: c
    width: T.size; height: T.size
    property string topLeft: ""
    property int battery: 0
    property bool charging: false
    property string bottomLeft: ""
    property string bottomRight: ""
    property bool bottomLeftActive: false
    property bool bottomRightActive: false

    Text {
        objectName: "tl"
        x: T.cornerX; y: T.cornerY
        text: c.topLeft; color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    BatteryGlyph {
        objectName: "battery"
        anchors.right: parent.right; anchors.rightMargin: T.cornerX
        y: T.cornerY - 2
        pct: c.battery; charging: c.charging
    }
    Text {
        objectName: "bl"
        x: T.cornerX
        anchors.bottom: parent.bottom; anchors.bottomMargin: T.cornerY
        text: c.bottomLeft; color: c.bottomLeftActive ? T.accent : T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Text {
        objectName: "br"
        anchors.right: parent.right; anchors.rightMargin: T.cornerX
        anchors.bottom: parent.bottom; anchors.bottomMargin: T.cornerY
        text: c.bottomRight; color: c.bottomRightActive ? T.accent : T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
}
