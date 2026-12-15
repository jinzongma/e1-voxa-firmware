import QtQuick 2.9
import "../logic/theme.js" as T

Row {
    id: g
    property int pct: 0
    property bool charging: false
    spacing: 6
    onPctChanged: cv.requestPaint()
    onChargingChanged: cv.requestPaint()

    Text {
        objectName: "pctText"
        anchors.verticalCenter: parent.verticalCenter
        text: g.pct
        color: g.charging ? T.fgSoft : T.muted
        font.pixelSize: T.px.small
        font.family: T.fonts.num
    }
    Canvas {
        id: cv
        width: 30; height: 30
        anchors.verticalCenter: parent.verticalCenter
        onPaint: {
            var c = getContext("2d");
            c.reset();
            c.lineWidth = 4; c.lineCap = "round";
            c.strokeStyle = T.knobOff;
            c.beginPath(); c.arc(15, 15, 12, 0, 2 * Math.PI, false); c.stroke();
            var p = Math.max(0, Math.min(100, g.pct)) / 100;
            if (p > 0) {
                c.strokeStyle = g.pct <= 10 ? T.accent : T.fgSoft;
                c.beginPath(); c.arc(15, 15, 12, -Math.PI / 2, -Math.PI / 2 + p * 2 * Math.PI, false); c.stroke();
            }
        }
    }
}
