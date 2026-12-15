import QtQuick 2.9
import "../logic/theme.js" as T
import "../logic/format.js" as F
import "../components"

Item {
    id: s
    width: T.size; height: T.size
    property var items: []
    property date now: new Date()
    signal open(string file)
    signal touched()

    Text {
        objectName: "title"
        anchors.horizontalCenter: parent.horizontalCenter; y: 16
        text: "录音 · " + s.items.length; color: T.muted
        font.pixelSize: T.px.title; font.family: T.fonts.text
    }
    ListView {
        objectName: "list"
        x: 16; y: 60; width: 288; height: T.size - 60
        spacing: 10; clip: true
        model: s.items
        onMovementStarted: s.touched()
        delegate: Rectangle {
            objectName: "row" + index
            width: 288; height: 88; radius: 24; color: T.track
            Text {
                objectName: "main"
                x: 22; y: 14
                text: F.listTitle(F.parseFileDate(modelData.file) || s.now, s.now); color: T.fg
                font.pixelSize: T.px.listMain; font.family: T.fonts.text
            }
            Text {
                objectName: "sub"
                x: 22; y: 54
                text: F.listSub(modelData.dur, modelData.marks); color: T.muted
                font.pixelSize: T.px.small; font.family: T.fonts.text
            }
            Tap {
                anchors.fill: parent
                onPressed: s.touched()
                onTapped: s.open(modelData.file)
            }
        }
    }
}
