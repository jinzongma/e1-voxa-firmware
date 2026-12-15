import QtQuick 2.9
import "../logic/theme.js" as T

Rectangle {
    id: o
    width: T.size; height: T.size; color: T.bg
    property var pair: null
    property int autoRejectMs: 30000
    signal act(string name, var params)
    readonly property bool isBt: !!(pair && pair.kind === "bt")
    readonly property string code: pair && pair.code ? String(pair.code) : ""
    readonly property string host: pair && pair.host ? pair.host : ""

    // 电脑 App 的请求 30 秒没人处理就拒绝（设计文档 5.5）。换了一个请求（电脑名或核对码变了）重新计时；
    // 同一个请求的后续状态推送每次都是新对象，但 requestKey 不变，不影响计时
    readonly property string requestKey: pair ? (pair.kind + "|" + host + "|" + code) : ""
    onRequestKeyChanged: if (autoReject.running) autoReject.restart()
    Timer { id: autoReject; interval: o.autoRejectMs; running: o.visible && !!o.pair && !o.isBt; onTriggered: o.act("pair.reject", {}) }

    Item {
        anchors.fill: parent
        visible: o.isBt
        Text {
            anchors.horizontalCenter: parent.horizontalCenter; y: 62
            text: "蓝牙配对"; color: T.muted
            font.pixelSize: T.px.small; font.family: T.fonts.text
        }
        Text {
            anchors.horizontalCenter: parent.horizontalCenter; y: 92
            text: o.host; color: T.fgSoft
            font.pixelSize: T.px.title; font.family: T.fonts.text
        }
        Text {
            objectName: "btCode"
            anchors.horizontalCenter: parent.horizontalCenter; y: 136
            text: o.code.length === 6 ? o.code.substr(0, 3) + " " + o.code.substr(3) : o.code
            color: T.fg; font.pixelSize: T.px.code; font.family: T.fonts.num; font.weight: Font.Medium
        }
        Text {
            objectName: "btHint"
            anchors.horizontalCenter: parent.horizontalCenter; y: 214
            text: "电脑上显示相同数字时确认"; color: T.muted
            font.pixelSize: T.px.small; font.family: T.fonts.text
        }
    }

    Item {
        anchors.fill: parent
        visible: !o.isBt
        Rectangle {
            anchors.horizontalCenter: parent.horizontalCenter; y: 42
            width: 68; height: 68; radius: 34; color: T.track
            Rectangle {
                anchors.centerIn: parent; anchors.verticalCenterOffset: -3
                width: 36; height: 22; radius: 3; color: "transparent"
                border.color: T.fgSoft; border.width: 3
            }
            Rectangle { anchors.horizontalCenter: parent.horizontalCenter; y: 47; width: 48; height: 3; radius: 1.5; color: T.fgSoft }
        }
        Text {
            objectName: "appTitle"
            anchors.horizontalCenter: parent.horizontalCenter; y: 124
            text: o.host + " 想连接"; color: T.fg
            font.pixelSize: T.px.title; font.family: T.fonts.text
        }
        Text {
            objectName: "appCode"
            anchors.horizontalCenter: parent.horizontalCenter; y: 158
            text: o.code; color: T.fg
            font.pixelSize: T.px.code; font.family: T.fonts.num; font.weight: Font.Medium; font.letterSpacing: 6
        }
        Text {
            objectName: "appHint"
            anchors.horizontalCenter: parent.horizontalCenter; y: 232
            text: "和电脑上的数字一致吗"; color: T.muted
            font.pixelSize: T.px.small; font.family: T.fonts.text
        }
    }

    Text {
        objectName: "bl"
        x: T.cornerX; anchors.bottom: parent.bottom; anchors.bottomMargin: T.cornerY
        text: o.isBt ? "取消" : "拒绝"; color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
    Text {
        objectName: "br"
        anchors.right: parent.right; anchors.rightMargin: T.cornerX
        anchors.bottom: parent.bottom; anchors.bottomMargin: T.cornerY
        text: o.isBt ? "确认" : "允许"; color: T.fgSoft
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }
}
