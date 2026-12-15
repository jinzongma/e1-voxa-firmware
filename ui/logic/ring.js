.pragma library
.import "theme.js" as T

function toRad(deg) { return deg * Math.PI / 180; }

// 0° = 12 点钟，顺时针
function point(deg, r) {
    var a = toRad(deg);
    return { x: T.cx + r * Math.sin(a), y: T.cy - r * Math.cos(a) };
}

function angleAt(x, y) {
    var deg = Math.atan2(x - T.cx, T.cy - y) * 180 / Math.PI;
    return deg < 0 ? deg + 360 : deg;
}

function dist(x, y) {
    var dx = x - T.cx, dy = y - T.cy;
    return Math.sqrt(dx * dx + dy * dy);
}

function zone(x, y) {
    if (y < T.topStrip) return "top";
    return dist(x, y) <= T.touchSplitR ? "inner" : "outer";
}

function clamp(v, lo, hi) { return v < lo ? lo : (v > hi ? hi : v); }

function levelSweep(level) { return clamp(level, 0, 1) * 300; }

function minuteSweep(sec) { return (sec % 60) / 60 * 360; }

function progressSweep(pos, dur) { return dur > 0 ? clamp(pos / dur, 0, 1) * 360 : 0; }

function markAngles(marks, dur) {
    var out = [];
    if (!(dur > 0) || !marks) return out;
    for (var i = 0; i < marks.length; i++) out.push(clamp(marks[i] / dur, 0, 1) * 360);
    return out;
}

function angleDelta(from, to) {
    var d = (to - from) % 360;
    if (d > 180) d -= 360;
    if (d <= -180) d += 360;
    return d;
}

// 电平平滑：上升时间常数 80ms，下降 300ms
function smooth(prev, target, dtMs) {
    if (prev === target) return target;
    var tau = target > prev ? 80 : 300;
    return prev + (target - prev) * (1 - Math.exp(-dtMs / tau));
}
