import QtQuick 2.9
import QtTest 1.2
import "../logic/format.js" as F
import "../logic/theme.js" as T

TestCase {
    name: "Format"

    function test_duration_data() {
        return [
            { tag: "7s", sec: 7, out: "0:07" },
            { tag: "12m48s", sec: 768, out: "12:48" },
            { tag: "over1h", sec: 4368, out: "1:12:48" },
            { tag: "negative", sec: -3, out: "0:00" },
            { tag: "fraction", sec: 59.9, out: "0:59" }
        ]
    }
    function test_duration(d) { compare(F.duration(d.sec), d.out) }

    function test_durationSize() {
        compare(F.durationSize(3599), 68)
        compare(F.durationSize(3600), 52)
    }
    function test_clock_and_dateLine() {
        var d = new Date(2026, 10, 13, 22, 47)
        compare(F.clock(d), "22:47")
        compare(F.dateLine(d), "11月13日 周五")
    }
    function test_listTitle() {
        var now = new Date(2026, 10, 13, 23, 0)
        compare(F.listTitle(new Date(2026, 10, 13, 22, 31), now), "今天 22:31")
        compare(F.listTitle(new Date(2026, 10, 12, 16, 40), now), "昨天 16:40")
        compare(F.listTitle(new Date(2026, 10, 10, 9, 5), now), "11月10日 09:05")
    }
    function test_listSub() {
        compare(F.listSub(768, 3), "12:48 · 3 个标记")
        compare(F.listSub(2710, 0), "45:10")
    }
    function test_small_texts() {
        compare(F.marks(3), "3 个标记")
        compare(F.freeHours(186.7), "可录 186 小时")
    }
    function test_parseFileDate() {
        var d = F.parseFileDate("20261113-223100.wav")
        compare(d.getFullYear(), 2026)
        compare(d.getMonth(), 10)
        compare(d.getHours(), 22)
        compare(d.getMinutes(), 31)
        compare(F.parseFileDate("abc.wav"), null)
    }
    function test_font_sizes_respect_minimum() {
        for (var k in T.px) verify(T.px[k] >= 22, k + " 小于 22px")
    }
    function test_theme_geometry() {
        compare(T.size, 320); compare(T.cx, 160); compare(T.ringR, 126)
        compare(T.ringW, 20); compare(T.innerR, 90); compare(T.touchSplitR, 100); compare(T.topStrip, 24)
        compare(T.accent, "#FF6B1A")
    }
}
