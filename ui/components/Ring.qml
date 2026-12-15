import QtQuick 2.9
import "../logic/theme.js" as T

// 圆环：轨道 + 从 12 点钟顺时针的进度弧 + 标记点 + 外圈触摸反馈弧
Canvas {
    id: ring
    width: T.size; height: T.size
    property string trackColor: T.track
    property string arcColor: T.accent
    property real sweep: 0
    property var marks: []
    property string markColor: T.accent
    property real feedbackStart: 0
    property real feedbackOpacity: 0
    property int paintCount: 0
    readonly property real feedbackSweep: 40

    // 隐藏时不重绘，显示出来时补画一次
    function repaint() { if (visible) requestPaint(); }
    onSweepChanged: repaint()
    onTrackColorChanged: repaint()
    onArcColorChanged: repaint()
    onMarksChanged: repaint()
    onFeedbackStartChanged: repaint()
    onFeedbackOpacityChanged: repaint()
    onVisibleChanged: if (visible) requestPaint()

    // 0° = 12 点钟方向 → Canvas 角度（0 = 3 点钟，顺时针为正）
    function rad(deg) { return (deg - 90) * Math.PI / 180; }

    onPaint: {
        var c = getContext("2d");
        c.reset();
        c.lineWidth = T.ringW;
        c.lineCap = "round";
        c.strokeStyle = trackColor;
        c.beginPath(); c.arc(T.cx, T.cy, T.ringR, 0, 2 * Math.PI, false); c.stroke();
        if (sweep > 0.5) {
            c.strokeStyle = arcColor;
            c.beginPath(); c.arc(T.cx, T.cy, T.ringR, rad(0), rad(Math.min(sweep, 359.5)), false); c.stroke();
        }
        if (feedbackOpacity > 0) {
            c.globalAlpha = feedbackOpacity;
            c.strokeStyle = T.fgSoft;
            c.beginPath();
            c.arc(T.cx, T.cy, T.ringR, rad(feedbackStart - feedbackSweep / 2), rad(feedbackStart + feedbackSweep / 2), false);
            c.stroke();
            c.globalAlpha = 1;
        }
        if (marks && marks.length) {
            c.fillStyle = markColor;
            for (var i = 0; i < marks.length; i++) {
                var a = rad(marks[i]);
                c.beginPath();
                c.arc(T.cx + T.ringR * Math.cos(a), T.cy + T.ringR * Math.sin(a), 4, 0, 2 * Math.PI, false);
                c.fill();
            }
        }
        paintCount++;
    }
}
