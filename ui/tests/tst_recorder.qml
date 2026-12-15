import QtQuick 2.9
import QtTest 1.2
import "../screens"
import "../logic/theme.js" as T
import "../logic/ring.js" as R

Item {
    id: root
    width: 320; height: 320

    Component { id: idleComp; RecIdle {} }
    Component { id: sessionComp; RecSession {} }
    Component { id: listComp; RecList {} }
    Component { id: playerComp; Player {} }
    SignalSpy { id: spy }

    TestCase {
        name: "Recorder"
        when: windowShown

        function st(over) {
            var s = { mode: "recorder", rec: { state: "idle", elapsed: 0, marks: 0, freeHours: 186 },
                      player: null, battery: { pct: 51, charging: false }, volume: 0.5 }
            for (var k in over) s[k] = over[k]
            return s
        }
        function init() { spy.clear(); spy.signalName = ""; spy.target = null }

        function test_idle() {
            var o = createTemporaryObject(idleComp, root, { st: st({}), now: new Date(2026, 10, 13, 22, 47) })
            compare(findChild(o, "clock").text, "22:47")
            compare(findChild(o, "date").text, "11月13日 周五")
            compare(findChild(o, "free").text, "可录 186 小时")
            compare(findChild(o, "br").text, "录音")
            compare(findChild(o, "bl").text, "列表")
        }
        function test_session_recording() {
            var o = createTemporaryObject(sessionComp, root, { st: st({ rec: { state: "recording", elapsed: 768, marks: 3, freeHours: 186 } }) })
            compare(findChild(o, "time").text, "12:48")
            compare(findChild(o, "time").font.pixelSize, 68)
            compare(findChild(o, "sub").text, "3 个标记")
            compare(findChild(o, "br").text, "暂停")
            compare(findChild(o, "ring").arcColor, T.accent)
            verify(findChild(o, "recDot").visible)
        }
        function test_session_paused() {
            var o = createTemporaryObject(sessionComp, root, { st: st({ rec: { state: "paused", elapsed: 768, marks: 3, freeHours: 186 } }) })
            verify(o.paused)
            compare(findChild(o, "sub").text, "已暂停")
            compare(findChild(o, "br").text, "继续")
            compare(findChild(o, "ring").arcColor, T.dim)
            verify(!findChild(o, "recDot").visible)
        }
        function test_hidden_session_does_not_blink() {
            var o = createTemporaryObject(sessionComp, root, { visible: false, st: st({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } }) })
            var d = findChild(o, "recDot"), op = d.opacity
            wait(600)
            compare(d.opacity, op)
            o.visible = true
            tryVerify(function() { return d.opacity < 0.9 }, 1000)   // 显示出来后照常闪
        }
        function test_player_same_content_does_not_repaint() {
            var pl = { file: "a.wav", state: "paused", pos: 192, dur: 768, marks: [384] }
            var o = createTemporaryObject(playerComp, root, { st: st({ player: pl }) })
            var ring = findChild(o, "ring")
            tryVerify(function() { return ring.paintCount > 0 }, 2000)
            wait(100)
            var n = ring.paintCount, marks = ring.marks
            for (var i = 0; i < 5; i++)                 // 每次推送都是新的对象和数组，内容不变
                o.st = st({ player: { file: "a.wav", state: "paused", pos: 192, dur: 768, marks: [384] }, battery: { pct: 50 + i, charging: false } })
            wait(100)
            compare(ring.paintCount, n)
            verify(ring.marks === marks)
            o.st = st({ player: null })                 // 没有播放器：用固定的兜底对象
            var p1 = o.p
            o.st = st({ player: null, volume: 0.4 })
            verify(o.p === p1)
        }
        function test_session_long_and_mark_flash() {
            var o = createTemporaryObject(sessionComp, root, { st: st({ rec: { state: "recording", elapsed: 4368, marks: 3, freeHours: 186 } }) })
            compare(findChild(o, "time").text, "1:12:48")
            compare(findChild(o, "time").font.pixelSize, 52)
            o.st = st({ rec: { state: "recording", elapsed: 4369, marks: 4, freeHours: 186 } })
            compare(findChild(o, "sub").text, "已标记 4")
            tryCompare(findChild(o, "sub"), "text", "4 个标记", 2000)
        }
        function test_list() {
            var items = [{ file: "20261113-223100.wav", dur: 768, marks: 3 },
                         { file: "20261112-164000.wav", dur: 2710, marks: 0 }]
            var o = createTemporaryObject(listComp, root, { items: items, now: new Date(2026, 10, 13, 23, 0) })
            compare(findChild(o, "title").text, "录音 · 2")
            tryVerify(function() { return findChild(o, "row1") !== null })
            var row0 = findChild(o, "row0")
            compare(findChild(row0, "main").text, "今天 22:31")
            compare(findChild(row0, "sub").text, "12:48 · 3 个标记")
            compare(findChild(findChild(o, "row1"), "main").text, "昨天 16:40")
            spy.signalName = "open"; spy.target = o
            mouseClick(row0)
            compare(spy.count, 1)
            compare(spy.signalArguments[0][0], "20261113-223100.wav")
        }
        function test_player_texts_and_ring() {
            var o = createTemporaryObject(playerComp, root, { st: st({ player: { file: "a.wav", state: "playing", pos: 192, dur: 768, marks: [384] } }) })
            compare(findChild(o, "pos").text, "3:12")
            compare(findChild(o, "dur").text, "共 12:48")
            compare(findChild(o, "ring").sweep, 90)
            compare(findChild(o, "ring").marks, [180])
            compare(findChild(o, "br").text, "暂停")
            compare(findChild(o, "bl").text, "上个标记")
        }
        function test_player_volume_swipe() {
            var o = createTemporaryObject(playerComp, root, { st: st({ volume: 0.5, player: { file: "a.wav", state: "paused", pos: 0, dur: 768, marks: [] } }) })
            spy.signalName = "act"; spy.target = o
            mousePress(o, 160, 200)
            mouseMove(o, 160, 175, -1, Qt.LeftButton)
            mouseMove(o, 160, 150, -1, Qt.LeftButton)
            mouseRelease(o, 160, 150)
            var last = spy.signalArguments[spy.count - 1]
            compare(last[0], "setVolume")
            compare(last[1].value, 0.75)
            tryVerify(function() { return findChild(o, "volBar").opacity > 0 }, 1000)   // Behavior 淡入，值要等动画推进
        }
        function test_player_scrub_is_throttled_and_shows_local_position() {
            var o = createTemporaryObject(playerComp, root, { st: st({ player: { file: "a.wav", state: "paused", pos: 0, dur: 360, marks: [] } }) })
            spy.signalName = "act"; spy.target = o
            var t0 = Date.now(), p
            mousePress(o, 160, 34)                                  // 0°
            for (var d = 3; d <= 90; d += 3) { p = R.point(d, 126); mouseMove(o, p.x, p.y, -1, Qt.LeftButton) }
            p = R.point(91.5, 126); mouseMove(o, p.x, p.y, -1, Qt.LeftButton)
            var elapsed = Date.now() - t0
            verify(Math.abs(findChild(o, "ring").sweep - 91.5) < 0.5, "ring sweep " + findChild(o, "ring").sweep)   // 手指按着：显示本地进度
            compare(findChild(o, "pos").text, "1:31")
            var sentWhileDown = spy.count
            mouseRelease(o, p.x, p.y)
            verify(sentWhileDown <= 1 + Math.ceil(elapsed / 100), sentWhileDown + " seeks in " + elapsed + "ms")
            var last = spy.signalArguments[spy.count - 1]
            compare(last[0], "player.seek")
            verify(Math.abs(last[1].pos - 91.5) < 0.5, "final seek " + last[1].pos)   // 松手补发最后的位置
        }
        function test_player_volume_swipe_is_throttled() {
            var o = createTemporaryObject(playerComp, root, { st: st({ volume: 0.5, player: { file: "a.wav", state: "paused", pos: 0, dur: 768, marks: [] } }) })
            spy.signalName = "act"; spy.target = o
            var t0 = Date.now()
            mousePress(o, 160, 200)
            for (var y = 198; y >= 150; y -= 2) mouseMove(o, 160, y, -1, Qt.LeftButton)
            var elapsed = Date.now() - t0, sentWhileDown = spy.count
            mouseRelease(o, 160, 150)
            verify(sentWhileDown <= 1 + Math.ceil(elapsed / 100), sentWhileDown + " setVolume in " + elapsed + "ms")
            var last = spy.signalArguments[spy.count - 1]
            compare(last[0], "setVolume"); compare(last[1].value, 0.75)
        }
        function test_player_ring_scrub() {
            var o = createTemporaryObject(playerComp, root, { st: st({ player: { file: "a.wav", state: "paused", pos: 192, dur: 768, marks: [] } }) })
            spy.signalName = "act"; spy.target = o
            mousePress(o, 160, 34)                       // 0°
            mouseMove(o, 249, 71, -1, Qt.LeftButton)     // 45°
            mouseMove(o, 286, 160, -1, Qt.LeftButton)    // 90°
            mouseRelease(o, 286, 160)
            var last = spy.signalArguments[spy.count - 1]
            compare(last[0], "player.seek")
            verify(Math.abs(last[1].pos - 384) < 1)
        }
    }
}
