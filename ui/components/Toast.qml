import QtQuick 2.9
import "../logic/theme.js" as T

Item {
    id: t
    width: T.size; height: 60
    property string text: ""
    property bool urgent: false
    clip: true

    Text {
        objectName: "toastText"
        anchors.horizontalCenter: parent.horizontalCenter
        y: t.text.length > 0 ? 16 : 60
        opacity: t.text.length > 0 ? 1 : 0
        text: t.text
        color: t.urgent ? T.accent : T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
        Behavior on y { NumberAnimation { duration: 200 } }
        Behavior on opacity { NumberAnimation { duration: 200 } }
    }
}
