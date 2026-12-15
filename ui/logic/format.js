.pragma library

var WEEK = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

function pad2(n) { return (n < 10 ? "0" : "") + n; }

// 时长：M:SS，满 1 小时 H:MM:SS
function duration(sec) {
    sec = Math.max(0, Math.floor(sec));
    var h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
    if (h > 0) return h + ":" + pad2(m) + ":" + pad2(s);
    return m + ":" + pad2(s);
}

// 录音时长字号：不到 1 小时 68px，否则 52px
function durationSize(sec) { return sec >= 3600 ? 52 : 68; }

function clock(d) { return pad2(d.getHours()) + ":" + pad2(d.getMinutes()); }

function dateLine(d) { return (d.getMonth() + 1) + "月" + d.getDate() + "日 " + WEEK[d.getDay()]; }

function dayLabel(d, now) {
    var a = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    var b = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    var days = Math.round((b - a) / 86400000);
    if (days === 0) return "今天";
    if (days === 1) return "昨天";
    return (d.getMonth() + 1) + "月" + d.getDate() + "日";
}

function listTitle(d, now) { return dayLabel(d, now) + " " + clock(d); }

function marks(n) { return n + " 个标记"; }

function listSub(durSec, n) { return duration(durSec) + (n > 0 ? " · " + marks(n) : ""); }

function freeHours(h) { return "可录 " + Math.floor(h) + " 小时"; }

// "20261113-223100.wav" → Date；格式不对返回 null
function parseFileDate(name) {
    var m = /^(\d{4})(\d{2})(\d{2})-(\d{2})(\d{2})(\d{2})/.exec(name);
    if (!m) return null;
    return new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]);
}
