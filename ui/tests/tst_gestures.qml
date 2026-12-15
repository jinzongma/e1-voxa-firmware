import QtQuick 2.9
import QtTest 1.2
import "../logic/gestures.js" as G

TestCase {
    name: "Gestures"

    function test_pullDown_yes() {
        compare(G.pullDown({ x: 160, y: 10, t: 0 }, { x: 162, y: 70, t: 200 }), "yes")
    }
    function test_pullDown_start_below_strip() {
        compare(G.pullDown({ x: 160, y: 30, t: 0 }, { x: 160, y: 120, t: 100 }), "no")
    }
    function test_pullDown_too_slow() {
        compare(G.pullDown({ x: 160, y: 10, t: 0 }, { x: 160, y: 30, t: 300 }), "no")
    }
    function test_pullDown_pending() {
        compare(G.pullDown({ x: 160, y: 10, t: 0 }, { x: 165, y: 30, t: 80 }), "pending")
    }
    function test_pullDown_horizontal() {
        compare(G.pullDown({ x: 160, y: 15, t: 0 }, { x: 230, y: 20, t: 100 }), "no")
    }
    function test_sideSwipe_left() {
        compare(G.sideSwipe({ x: 10, y: 160, t: 0 }, { x: 70, y: 170, t: 200 }), "left")
    }
    function test_sideSwipe_right() {
        compare(G.sideSwipe({ x: 310, y: 160, t: 0 }, { x: 250, y: 150, t: 200 }), "right")
    }
    function test_sideSwipe_start_outside_strip() {
        compare(G.sideSwipe({ x: 24, y: 160, t: 0 }, { x: 100, y: 160, t: 100 }), "no")
        compare(G.sideSwipe({ x: 296, y: 160, t: 0 }, { x: 220, y: 160, t: 100 }), "no")
    }
    function test_sideSwipe_too_slow() {
        compare(G.sideSwipe({ x: 10, y: 160, t: 0 }, { x: 30, y: 160, t: 300 }), "no")
    }
    function test_sideSwipe_pending() {
        compare(G.sideSwipe({ x: 10, y: 160, t: 0 }, { x: 40, y: 165, t: 80 }), "pending")
    }
    function test_sideSwipe_vertical() {
        compare(G.sideSwipe({ x: 10, y: 100, t: 0 }, { x: 20, y: 170, t: 100 }), "no")
    }
    function test_edgeGesture() {
        compare(G.edgeGesture({ x: 8, y: 8, t: 0 }, { x: 10, y: 70, t: 150 }, true), "menu")      // 角落往下：选单
        compare(G.edgeGesture({ x: 8, y: 8, t: 0 }, { x: 70, y: 10, t: 150 }, true), "left")      // 角落往内：捷径页
        compare(G.edgeGesture({ x: 312, y: 8, t: 0 }, { x: 250, y: 12, t: 150 }, true), "right")
        compare(G.edgeGesture({ x: 8, y: 8, t: 0 }, { x: 70, y: 10, t: 150 }, false), "no")      // 录音笔模式只有下拉
        compare(G.edgeGesture({ x: 8, y: 8, t: 0 }, { x: 20, y: 20, t: 50 }, true), "pending")
        compare(G.edgeGesture({ x: 160, y: 8, t: 0 }, { x: 162, y: 70, t: 150 }, false), "menu")
    }
    function test_scrub() {
        verify(Math.abs(G.scrub(100, 400, 350, 10) - (100 + 20 / 360 * 400)) < 0.001)
        compare(G.scrub(5, 400, 90, 0), 0)          // 不会小于 0
        compare(G.scrub(395, 400, 0, 90), 400)      // 不会超过总长
        compare(G.scrub(10, 0, 0, 90), 0)
    }
    function test_volumeAfterSwipe() {
        compare(G.volumeAfterSwipe(0.5, -100), 1)
        compare(G.volumeAfterSwipe(0.5, 50), 0.25)
        compare(G.volumeAfterSwipe(0.1, 100), 0)
    }
}
