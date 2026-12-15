
import QtQuick 2.9
import QtQuick.Window 2.2
import "logic/theme.js" as T

Window {
    visible: true
    width: T.size; height: T.size
    color: T.bg
    title: "E1"
    App { anchors.fill: parent; focus: true }
}
