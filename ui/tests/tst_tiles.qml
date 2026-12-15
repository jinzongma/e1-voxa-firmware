import QtQuick 2.9
import QtTest 1.2
import "../overlays"

Item {
    id: root
    width: 320; height: 320
    Component { id: comp; TilesPage {} }
    SignalSpy { id: actSpy; signalName: "act" }
    SignalSpy { id: navSpy; signalName: "nav" }

    TestCase {
        name: "Tiles"
        when: windowShown

        function st(over) {
            var s = { conn: { bt: "connected", app: "connected" },
                      tiles: { left: ["微信", "浏览器", "", "锁屏", "截图", ""], right: ["", "", "", "", "", "静音"] } }
            for (var k in over) s[k] = over[k]
            return s
        }
        function make(side, over, extra) {
            var props = { side: side, st: st(over || {}), animated: false, open: true }
            for (var k in extra) props[k] = extra[k]
            var p = createTemporaryObject(comp, root, props)
            actSpy.clear(); actSpy.target = p
            navSpy.clear(); navSpy.target = p
            return p
        }

        function test_layout_and_names() {
            var p = make("left")
            compare(p.x, 0)
            compare(findChild(p, "tile_0").x, 8); compare(findChild(p, "tile_0").y, 56)
            compare(findChild(p, "tile_5").x, 216); compare(findChild(p, "tile_5").y, 160)
            compare(findChild(p, "tile_0").width, 96); compare(findChild(p, "tile_0").radius, 24)
            compare(findChild(p, "tileText_1").text, "浏览器")
            compare(String(findChild(p, "tileText_1").color), "#ffffff")
            compare(findChild(p, "tileText_2").text, "＋")
            compare(findChild(p, "tilesFooter").text, "● ○")
            compare(findChild(make("right"), "tilesFooter").text, "○ ●")
        }
        function test_closed_pages_sit_offscreen_on_their_side() {
            var l = createTemporaryObject(comp, root, { side: "left", st: st({}), animated: false })
            var r = createTemporaryObject(comp, root, { side: "right", st: st({}), animated: false })
            compare(l.x, -320); compare(r.x, 320)
            verify(!l.visible); verify(!r.visible)
        }
        function test_missing_tiles_are_all_empty() {
            var p = make("left", { tiles: undefined })
            for (var i = 0; i < 6; i++) compare(findChild(p, "tileText_" + i).text, "＋")
        }
        function test_tap_runs_tile_then_closes() {
            var p = make("left")
            mouseClick(p, 160, 104)                                  // 第 1 格（浏览器）的中间
            compare(actSpy.count, 2)
            compare(actSpy.signalArguments[0][0], "haptic.tick")
            compare(actSpy.signalArguments[1][0], "tile.run")
            compare(actSpy.signalArguments[1][1], { page: "left", index: 1 })
            compare(String(findChild(p, "tile_1").color), "#f2f2f7")  // 反白
            compare(navSpy.count, 0)
            tryCompare(navSpy, "count", 1, 500)
            compare(navSpy.signalArguments[0][0], "overlay.close")
        }
        function test_tap_empty_tile_shows_hint() {
            var p = make("right")
            mouseClick(p, 56, 104)
            compare(actSpy.count, 0)
            compare(findChild(p, "tilesFooter").text, "在 Voxa 里设置")
            tryCompare(findChild(p, "tilesFooter"), "text", "○ ●", 3500)
            compare(navSpy.count, 0)
        }
        function test_offline_greys_and_ignores_taps() {
            var p = make("left", { conn: { bt: "connected", app: "none" } })
            compare(findChild(p, "tilesFooter").text, "电脑未连接")
            compare(String(findChild(p, "tileText_0").color), "#8e8e93")
            mouseClick(p, 56, 104)
            compare(actSpy.count, 0); compare(navSpy.count, 0)
        }
        function test_swipe_back_closes() {
            var p = make("left")
            mouseDrag(p, 200, 100, -80, 0)
            compare(navSpy.count, 1); compare(navSpy.signalArguments[0][0], "overlay.close")
            var q = make("right")
            mouseDrag(q, 100, 100, -80, 0)                           // 右页往左滑不关
            compare(navSpy.count, 0)
            mouseDrag(q, 100, 100, 80, 0)
            compare(navSpy.count, 1)
        }
        // 關掉、重開都停掉反白和提示的計時：上一次的不能把這一次關掉，也不能擋住這一次的點擊
        function test_close_stops_timers() {
            var p = make("left")
            mouseClick(p, 56, 208)                                   // 第 3 格（锁屏）
            verify(findChild(p, "flashTimer").running)
            p.open = false
            verify(!findChild(p, "flashTimer").running)
            var q = make("right")
            mouseClick(q, 56, 104)                                   // 空格：提示 3 秒
            verify(findChild(q, "detailTimer").running)
            q.open = false
            verify(!findChild(q, "detailTimer").running)
        }
        function test_closed_during_flash_sends_no_close() {
            var p = make("left")
            mouseClick(p, 160, 104)
            p.open = false
            wait(300)
            compare(navSpy.count, 0)
        }
        function test_reopened_during_flash_stays_open_and_taps() {
            var p = make("left")
            mouseClick(p, 160, 104)
            p.open = false
            p.open = true
            compare(p.flashing, -1)
            actSpy.clear()
            mouseClick(p, 56, 104)                                   // 第 0 格（微信）馬上點得到
            compare(actSpy.count, 2)
            compare(actSpy.signalArguments[1][1], { page: "left", index: 0 })
            tryCompare(navSpy, "count", 1, 500)                      // 只有這一次點擊的關閉
            wait(200)
            compare(navSpy.count, 1)
        }
        function test_idle_closes() {
            make("left", {}, { idleMs: 200 })
            tryCompare(navSpy, "count", 1, 1000)
            compare(navSpy.signalArguments[0][0], "overlay.close")
        }
    }
}
