import QtQuick 2.9
import QtTest 1.2
import "../overlays"

Item {
    id: root
    width: 320; height: 320
    Component { id: menuComp; PullDownMenu {} }
    Component { id: switchComp; ModeSwitch {} }
    Component { id: pairComp; Pairing {} }
    Component { id: powerComp; PowerMenu {} }
    SignalSpy { id: spyA }
    SignalSpy { id: spyB }

    TestCase {
        name: "Overlays"
        when: windowShown

        function st(over) {
            var s = { mode: "external", volume: 0.6, battery: { pct: 51 },
                      conn: { bt: "connected", btHost: "MacBook Pro", app: "none", appHost: "", wifi: "Xiaomi" } }
            for (var k in over) s[k] = over[k]
            return s
        }
        function init() {
            spyA.clear(); spyA.signalName = ""; spyA.target = null
            spyB.clear(); spyB.signalName = ""; spyB.target = null
        }

        function test_menu_layout_and_footer() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            compare(findChild(m, "capsuleThumb").x, 4)
            compare(String(findChild(m, "btn_bt").color), "#f2f2f7")
            compare(String(findChild(m, "btn_app").color), "#1c1c1e")
            compare(findChild(m, "footer").text, "MacBook Pro · Xiaomi · 51%")
        }
        function test_menu_capsule_switch() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            spyA.signalName = "nav"; spyA.target = m
            mouseClick(findChild(m, "capsule"), 60, 32)        // 点当前模式那一半：不切换
            compare(spyA.count, 0)
            mouseClick(findChild(m, "capsule"), 220, 32)       // 点另一半：切换
            compare(spyA.count, 1)
            compare(spyA.signalArguments[0][0], "mode.switch")
        }
        function test_menu_capsule_blocked_while_recording_shows_hint() {
            var m = createTemporaryObject(menuComp, root, { st: st({ mode: "recorder", rec: { state: "paused" } }), open: true })
            tryCompare(m, "y", 0)
            spyA.signalName = "nav"; spyA.target = m
            var footer = findChild(m, "footer"), normal = footer.text
            mouseClick(findChild(m, "capsule"), 60, 32)        // 录音笔模式下点「外接」
            compare(spyA.count, 0)
            compare(footer.text, "先保存录音")
            wait(2500)
            compare(footer.text, "先保存录音")
            tryCompare(footer, "text", normal, 1500)            // 3 秒后恢复
        }
        function test_menu_volume_buttons() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            spyA.signalName = "act"; spyA.target = m
            mouseClick(findChild(m, "volMinus"))
            compare(spyA.signalArguments[0][0], "setVolume")
            compare(spyA.signalArguments[0][1].value, 0.5)
            mouseClick(findChild(m, "volPlus"))
            compare(spyA.signalArguments[1][1].value, 0.7)
        }
        function test_menu_slider_is_throttled_and_shows_local_value() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            spyA.signalName = "act"; spyA.target = m
            var s = findChild(m, "volSlider"), t0 = Date.now()
            mousePress(s, 10, 20)
            for (var x = 12; x <= 130; x += 2) mouseMove(s, x, 20, -1, Qt.LeftButton)
            var elapsed = Date.now() - t0, sentWhileDown = spyA.count
            var knobX = findChild(m, "volKnob").x
            mouseRelease(s, 130, 20)
            verify(Math.abs(knobX - (144 * 0.9 - 18)) < 0.5, "knob x " + knobX)   // 手指按着：显示本地音量
            verify(sentWhileDown <= 1 + Math.ceil(elapsed / 100), sentWhileDown + " setVolume in " + elapsed + "ms")
            var last = spyA.signalArguments[spyA.count - 1]
            compare(last[0], "setVolume"); compare(last[1].value, 0.9)
        }
        function test_menu_detail_line() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            mouseClick(findChild(m, "btn_bt"))
            compare(findChild(m, "footer").text, "蓝牙 · MacBook Pro")
            mouseClick(findChild(m, "btn_app"))
            compare(findChild(m, "footer").text, "电脑 · 未连接")
        }
        function test_menu_swipe_up_closes() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: true })
            tryCompare(m, "y", 0)
            spyA.signalName = "nav"; spyA.target = m
            mousePress(m, 160, 300)
            mouseMove(m, 160, 270, -1, Qt.LeftButton)
            mouseMove(m, 160, 240, -1, Qt.LeftButton)
            mouseRelease(m, 160, 240)
            compare(spyA.signalArguments[spyA.count - 1][0], "overlay.close")
        }
        function test_menu_hidden_when_closed() {
            var m = createTemporaryObject(menuComp, root, { st: st({}), open: false })
            compare(m.y, -320)
            verify(!m.visible)
        }
        function test_mode_switch() {
            var o = createTemporaryObject(switchComp, root, { progress: 0.5, targetLabel: "录音笔" })
            compare(findChild(o, "ring").sweep, 180)
            compare(findChild(o, "title").text, "切换到录音笔")
        }
        function test_pairing_bt() {
            var o = createTemporaryObject(pairComp, root, { pair: { kind: "bt", host: "MacBook Pro", code: "482913" } })
            compare(findChild(o, "btCode").text, "482 913")
            compare(findChild(o, "btHint").text, "电脑上显示相同数字时确认")
            compare(findChild(o, "bl").text, "取消")
            compare(findChild(o, "br").text, "确认")
        }
        function test_pairing_app() {
            var o = createTemporaryObject(pairComp, root, { pair: { kind: "app", host: "MacBook Pro", code: "7205" } })
            compare(findChild(o, "appTitle").text, "MacBook Pro 想连接")
            compare(findChild(o, "appCode").text, "7205")
            compare(findChild(o, "appHint").text, "和电脑上的数字一致吗")
            compare(findChild(o, "bl").text, "拒绝")
            compare(findChild(o, "br").text, "允许")
        }
        function test_app_pair_same_request_keeps_auto_reject_timer() {
            var o = createTemporaryObject(pairComp, root, { autoRejectMs: 400, pair: { kind: "app", host: "A", code: "1111" } })
            spyB.signalName = "act"; spyB.target = o
            wait(250)
            o.pair = { kind: "app", host: "A", code: "1111" }   // 同一个请求的新状态对象：不重新计时
            tryCompare(spyB, "count", 1, 300)
            compare(spyB.signalArguments[0][0], "pair.reject")
        }
        function test_app_pair_new_request_restarts_auto_reject_timer() {
            var o = createTemporaryObject(pairComp, root, { autoRejectMs: 400, pair: { kind: "app", host: "A", code: "1111" } })
            spyB.signalName = "act"; spyB.target = o
            wait(300)
            o.pair = { kind: "app", host: "B", code: "2222" }   // 换了一个请求：30 秒重新算
            wait(250)
            compare(spyB.count, 0)
            tryCompare(spyB, "count", 1, 500)
            compare(spyB.signalArguments[0][0], "pair.reject")
        }
        function test_power_menu() {
            var o = createTemporaryObject(powerComp, root, {})
            spyB.signalName = "act"; spyB.target = o
            mouseClick(findChild(o, "power.off"))
            compare(spyB.signalArguments[0][0], "power.off")
            mouseClick(findChild(o, "power.reboot"))
            compare(spyB.signalArguments[1][0], "power.reboot")
        }
    }
}
