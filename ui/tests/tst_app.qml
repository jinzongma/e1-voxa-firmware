
import QtQuick 2.9
import QtTest 1.2
import ".."

Item {
    id: root
    width: 320; height: 320
    App { id: app; pollBackend: false }

    TestCase {
        name: "App"
        when: windowShown
        property int ver: 1
        property var startupLog: []

        function full(over) {
            var s = { v: 0, mode: "recorder",
                      mic: { state: "off", level: 0, elapsed: 0 },
                      rec: { state: "idle", elapsed: 0, marks: 0, freeHours: 186 },
                      player: null,
                      conn: { bt: "connected", btHost: "MacBook Pro", app: "connected", appHost: "MacBook Pro", wifi: "Xiaomi" },
                      pair: null, battery: { pct: 51, charging: false }, volume: 0.6,
                      keys: { left: "右键", right: "麦克风" }, toast: null }
            for (var k in over) s[k] = over[k]
            return s
        }
        function push(over) { ver++; var s = full(over || {}); s.v = ver; app.backend.applyState(s) }
        function lastCall() { var l = app.backend.log; return l.length ? l[l.length - 1] : null }
        function calls(name) {
            var n = 0, l = app.backend.log
            for (var i = 0; i < l.length; i++) if (l[i].name === name) n++
            return n
        }
        function tap(key) { keyPress(key); keyRelease(key) }

        function initTestCase() {
            startupLog = app.backend.log.slice()        // App 启动时发出的请求（还没有任何测试动过它）
            app.backend.baseUrl = "http://127.0.0.1:1"   // 没有服务：请求很快失败，绝不会碰到真后台
        }
        function test_app_backend_points_at_dead_port() {
            compare(app.backend.baseUrl, "http://127.0.0.1:1")
        }
        function init() {
            app.idleExternalMs = 10000; app.idleRecorderMs = 30000
            app.nav = { mode: "recorder", page: "recIdle", overlay: null }
            app.pendingMode = ""; app.screenOn = true; app.dimmed = false
            push({})
            app.backend.log = []
            app.forceActiveFocus()
            tryCompare(findChild(app, "ovl_menu"), "visible", false)   // 上个测试打开的菜单要等它滑走
            tryCompare(findChild(app, "ovl_tilesLeft"), "visible", false)
            tryCompare(findChild(app, "ovl_tilesRight"), "visible", false)
        }

        function test_fonts_loaded_before_screens() {
            verify(app.fontsReady)
            verify(findChild(app, "scr_recIdle") !== null)
        }
        function test_record_key_starts_recording() {
            compare(app.screen, "recIdle")
            tap(Qt.Key_3)
            compare(lastCall().name, "rec.start")
        }
        function test_urgent_toast_follows_backend_flag() {
            push({ toast: "电量低", toastUrgent: true })
            var t = findChild(app, "toast")
            verify(t !== null)
            compare(t.text, "电量低")
            compare(t.urgent, true)
            push({ toast: "已保存", toastUrgent: false })
            compare(t.urgent, false)
        }
        function test_left_opens_list() {
            tap(Qt.Key_1)
            compare(app.nav.page, "list")
            compare(app.basePage, "list")
            compare(calls("list"), 1)
        }
        function test_recording_keys() {
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            compare(app.screen, "recording")
            compare(app.basePage, "session")
            tap(Qt.Key_1); compare(lastCall().name, "rec.mark")
            tap(Qt.Key_3); compare(lastCall().name, "rec.pause")
            tap(Qt.Key_2); compare(lastCall().name, "rec.stop")
        }
        function test_long_middle_switches_mode() {
            // 没有后台时 setMode 请求会很快失败，nav 随后会恢复（见 recovers 测试），所以这里只查调用
            keyPress(Qt.Key_2); wait(1150); keyRelease(Qt.Key_2)
            compare(calls("setMode"), 1)
            compare(calls("haptic.tick"), 1)
            var l = app.backend.log, mode = ""
            for (var i = 0; i < l.length; i++) if (l[i].name === "setMode") mode = l[i].params.mode
            compare(mode, "external")
        }
        function test_pending_mode_blocks_stale_state_then_confirms() {
            app.dispatch("mode.switch")                 // 同步检查：请求失败的回调还没来得及运行
            compare(app.nav.mode, "external")
            push({ mode: "recorder" })                  // 后台还没确认：不能被旧状态改回去
            compare(app.nav.mode, "external")
            push({ mode: "external" })
            compare(app.pendingMode, "")
            compare(app.nav.mode, "external")
        }
        function test_long_middle_while_recording_stops_instead() {
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            keyPress(Qt.Key_2); wait(1150); keyRelease(Qt.Key_2)
            compare(calls("setMode"), 0)
            compare(lastCall().name, "rec.stop")
            compare(app.nav.mode, "recorder")
        }
        function test_middle_held_then_released_cancels() {
            app.nav = { mode: "recorder", page: "list", overlay: null }
            keyPress(Qt.Key_2); wait(500); keyRelease(Qt.Key_2)
            compare(app.nav.page, "list")               // 不算短按，不返回
            compare(calls("setMode"), 0)
        }
        function test_power_short_turns_screen_off_and_next_key_only_wakes() {
            tap(Qt.Key_6)
            verify(!app.screenOn)
            compare(lastCall().name, "screen.brightness"); compare(lastCall().params.value, 0)
            tap(Qt.Key_3)
            verify(app.screenOn)
            compare(calls("rec.start"), 0)
            compare(lastCall().params.value, 165)
        }
        function test_power_long_opens_power_menu() {
            keyPress(Qt.Key_6); wait(900); keyRelease(Qt.Key_6)
            compare(app.nav.overlay, "power")
            compare(app.screen, "power")
            tap(Qt.Key_2)
            compare(app.nav.overlay, null)
        }
        function test_pairing_accept() {
            push({ pair: { kind: "bt", host: "MacBook Pro", code: "482913" } })
            compare(app.screen, "pairing")
            tap(Qt.Key_3)
            compare(lastCall().name, "pair.accept")
        }
        function test_pull_down_opens_menu() {
            mousePress(app, 160, 6)
            mouseMove(app, 160, 40, -1, Qt.LeftButton)
            mouseMove(app, 162, 80, -1, Qt.LeftButton)
            mouseRelease(app, 162, 80)
            compare(app.nav.overlay, "menu")
            compare(calls("ui.overlay"), 1)
            tap(Qt.Key_2)
            compare(app.nav.overlay, null)
        }
        function swipe(x0, y0, x1, y1, x2, y2) {
            mousePress(app, x0, y0)
            mouseMove(app, x1, y1, -1, Qt.LeftButton)
            mouseMove(app, x2, y2, -1, Qt.LeftButton)
            mouseRelease(app, x2, y2)
        }
        function test_left_edge_swipe_opens_left_tiles() {
            push({ mode: "external" })
            app.backend.log = []
            swipe(6, 160, 40, 162, 80, 164)
            compare(app.nav.overlay, "tilesLeft")
            compare(calls("ui.overlay"), 1)
            tap(Qt.Key_2)
            compare(app.nav.overlay, null)
        }
        function test_right_edge_swipe_opens_right_tiles() {
            push({ mode: "external" })
            swipe(314, 160, 280, 160, 240, 162)
            compare(app.nav.overlay, "tilesRight")
            tap(Qt.Key_2)
        }
        function test_corner_down_opens_menu_and_corner_in_opens_tiles() {
            push({ mode: "external" })
            swipe(8, 8, 10, 40, 12, 80)
            compare(app.nav.overlay, "menu")
            tap(Qt.Key_2)
            tryCompare(findChild(app, "ovl_menu"), "visible", false)
            swipe(8, 8, 40, 10, 80, 12)
            compare(app.nav.overlay, "tilesLeft")
            tap(Qt.Key_2)
        }
        function test_edge_swipe_does_nothing_in_recorder_mode() {
            swipe(6, 160, 40, 162, 80, 164)
            compare(app.nav.overlay, null)
            compare(calls("ui.overlay"), 0)
        }
        function test_tile_tap_sends_tile_run_and_returns_to_touchpad() {
            push({ mode: "external", tiles: { left: ["微信", "", "", "", "", ""], right: ["", "", "", "", "", ""] } })
            var page = findChild(app, "ovl_tilesLeft")
            page.animated = false
            app.backend.log = []
            app.dispatch("tiles.open", "left")
            compare(page.x, 0)
            mouseClick(page, 56, 104)
            compare(lastCall().name, "tile.run")
            compare(lastCall().params.page, "left"); compare(lastCall().params.index, 0)
            tryVerify(function() { return app.nav.overlay === null }, 500)
            compare(calls("ui.overlay"), 2)       // 开一次、关一次
            page.animated = true
        }
        function test_external_mode_ignores_left_right() {
            push({ mode: "external" })
            compare(app.screen, "external")
            app.backend.log = []
            tap(Qt.Key_1); tap(Qt.Key_3)
            compare(app.backend.log.length, 0)
        }
        function test_idle_dims_in_external_and_activity_restores() {
            push({ mode: "external" })
            app.idleExternalMs = 200
            app.noteActivity()
            tryVerify(function() { return app.dimmed }, 1000)
            compare(lastCall().params.value, 26)
            tap(Qt.Key_1)
            verify(!app.dimmed)
            compare(lastCall().params.value, 165)
        }
        function test_idle_turns_screen_off_in_recorder() {
            app.idleRecorderMs = 200
            app.noteActivity()
            tryVerify(function() { return !app.screenOn }, 1000)
            compare(lastCall().params.value, 0)
        }
        function test_no_mode_switch_while_recording_from_menu() {
            app.nav = { mode: "recorder", page: "recIdle", overlay: "menu" }
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            app.backend.log = []
            keyPress(Qt.Key_2); wait(1150); keyRelease(Qt.Key_2)
            compare(calls("setMode"), 0)
            compare(app.nav.mode, "recorder")
            compare(calls("haptic.tick"), 0)
            compare(app.nav.overlay, null)
        }
        function test_dispatch_mode_switch_ignored_while_recording() {
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            app.dispatch("mode.switch")
            compare(calls("setMode"), 0)
            compare(calls("haptic.tick"), 0)
        }
        function overlayCalls() {
            var out = [], l = app.backend.log
            for (var i = 0; i < l.length; i++) if (l[i].name === "ui.overlay") out.push(l[i].params.open)
            return out
        }
        function test_unconfirmed_mode_switch_recovers() {
            keyPress(Qt.Key_2); wait(1150); keyRelease(Qt.Key_2)
            compare(calls("setMode"), 1)
            tryVerify(function() { push({ mode: "recorder" }); return app.nav.mode === "recorder" }, 3000)
            compare(app.pendingMode, "")
        }
        function test_quick_middle_tap_sends_no_overlay_calls() {
            keyPress(Qt.Key_2); wait(50); keyRelease(Qt.Key_2)
            wait(250)
            compare(overlayCalls().length, 0)
        }
        function test_hold_cancel_sends_balanced_overlay_calls() {
            keyPress(Qt.Key_2); wait(500); keyRelease(Qt.Key_2)
            compare(JSON.stringify(overlayCalls()), "[true,false]")
        }
        function test_hold_cancel_with_menu_open_sends_no_overlay_calls() {
            app.nav = { mode: "recorder", page: "recIdle", overlay: "menu" }
            keyPress(Qt.Key_2); wait(500); keyRelease(Qt.Key_2)
            compare(overlayCalls().length, 0)
            compare(app.nav.overlay, "menu")
        }
        function test_short_middle_press_shows_no_mode_overlay() {
            var o = findChild(app, "ovl_modeSwitch")
            keyPress(Qt.Key_2); wait(50)
            var whilePressed = o.visible
            keyRelease(Qt.Key_2)
            var afterRelease = o.visible
            verify(!whilePressed, "overlay shown while pressed 50ms")
            verify(!afterRelease, "overlay shown after short press")
            wait(200)
            verify(!o.visible)
        }
        function test_middle_hold_shows_overlay_then_cancel_hides_it() {
            var o = findChild(app, "ovl_modeSwitch")
            keyPress(Qt.Key_2); wait(300)
            var whileHeld = o.visible
            keyRelease(Qt.Key_2)
            verify(whileHeld)
            verify(o.visible)                           // 弧线 150ms 退回
            tryVerify(function() { return !o.visible }, 1000)
            compare(app.modeSwitchProgress, 0)
        }
        function test_mode_switch_overlay_is_above_menu() {
            openMenu()
            keyPress(Qt.Key_2); wait(300)
            var o = findChild(app, "ovl_modeSwitch")
            var shown = o.visible, top = o.parent.childAt(160, 160)
            keyRelease(Qt.Key_2)
            verify(shown)
            verify(top === o, "menu covers the mode-switch overlay")
        }
        function test_fps_counter_counts_frames() {
            var f = findChild(app, "fps"), n = 0
            app.showFps = true
            // 每次轮询换一下页面，保证一直有新帧
            var counted = false
            tryVerify(function() {
                app.nav = { mode: "recorder", page: (n++ % 2) ? "list" : "recIdle", overlay: null }
                counted = f.frames > 0 || f.fps > 0
                return counted
            }, 3000)
            app.showFps = false
            verify(f.y + f.height <= 320 && f.y >= 250, "fps readout should sit at the bottom, y=" + f.y)
        }
        function test_pairing_request_wakes_screen() {
            app.setScreenOn(false)
            app.backend.log = []
            push({ pair: { kind: "app", host: "MacBook Pro", code: "7205" } })
            verify(app.screenOn)
            compare(lastCall().name, "screen.brightness"); compare(lastCall().params.value, 165)
            app.backend.log = []
            push({ pair: { kind: "app", host: "MacBook Pro", code: "7205" } })   // 同一个请求的后续状态：不再重复点亮
            compare(calls("screen.brightness"), 0)
        }
        function test_pairing_request_undims_even_while_mode_switch_pending() {
            push({ mode: "external" })
            app.idleExternalMs = 200
            app.noteActivity()
            tryVerify(function() { return app.dimmed }, 1000)
            app.dispatch("mode.switch")                 // 等后台确认切到录音笔
            compare(app.pendingMode, "recorder")
            push({ mode: "external", pair: { kind: "bt", host: "MacBook Pro", code: "482913" } })
            verify(!app.dimmed)
            compare(lastCall().params.value, 165)
        }
        function test_offline_hint_after_two_seconds() {
            var h = findChild(app, "offlineHint")
            verify(!h.visible)
            app.backend.online = false
            wait(1000)
            verify(!h.visible)
            tryVerify(function() { return h.visible }, 2000)
            compare(h.text, "未连接后台")
            verify(h.y + h.height <= 30, "hint must stay above the ring, bottom=" + (h.y + h.height))
            push({})                                    // 又收到状态
            verify(!h.visible)
        }
        function test_backend_mode_change_drops_overlay_and_tells_backend() {
            app.nav = { mode: "recorder", page: "recIdle", overlay: "menu" }
            push({ mode: "external" })
            compare(app.nav.mode, "external")
            compare(app.nav.overlay, null)
            compare(JSON.stringify(overlayCalls()), "[false]")
            app.backend.log = []
            push({ mode: "recorder" })                  // 没有浮层时不发
            compare(overlayCalls().length, 0)
        }
        function test_backend_mode_change_while_dimmed_undims_and_restarts_idle() {
            push({ mode: "external" })
            app.idleExternalMs = 200; app.idleRecorderMs = 400
            app.noteActivity()
            tryVerify(function() { return app.dimmed }, 1000)
            push({ mode: "recorder" })
            verify(!app.dimmed)
            compare(lastCall().name, "screen.brightness"); compare(lastCall().params.value, 165)
            tryVerify(function() { return !app.screenOn }, 1500)   // 录音笔模式的熄屏计时重新开始
        }
        function test_startup_resyncs_brightness_and_overlay() {
            var sent = []
            for (var i = 0; i < startupLog.length; i++) sent.push(startupLog[i].name + JSON.stringify(startupLog[i].params))
            verify(sent.indexOf('screen.brightness{"value":165}') >= 0, JSON.stringify(sent))
            verify(sent.indexOf('ui.overlay{"open":false}') >= 0, JSON.stringify(sent))
        }
        function test_back_from_playing_player_pauses() {
            app.nav = { mode: "recorder", page: "player", overlay: null }
            push({ player: { file: "a.wav", state: "playing", pos: 1, dur: 10, marks: [] } })
            tap(Qt.Key_2)
            compare(app.nav.page, "list")
            compare(lastCall().name, "player.pause")
        }
        function test_player_open_from_list() {
            app.dispatch("player.open", "a.wav")
            compare(app.basePage, "player")
            compare(lastCall().name, "player.open")
            compare(lastCall().params.file, "a.wav")
        }

        // ---- 真实触摸（C1）：Qt 5.9 把 400ms 内的第二次触摸按下合成为双击 ----
        // 每个触摸测试先 wait(450)，保证第一下不会和上一个测试的触摸凑成双击
        function openMenu() {
            app.nav = { mode: "recorder", page: "recIdle", overlay: "menu" }
            tryCompare(findChild(app, "ovl_menu"), "y", 0)
        }
        function touchTap(item, x, y) {
            var t = touchEvent(item)
            t.press(0, item, x, y); t.commit()
            t.release(0, item, x, y); t.commit()
        }
        function test_touch_pull_down_then_capsule_tap() {
            var menu = findChild(app, "ovl_menu")
            menu.animated = false                       // 菜单立刻到位：拉下和点胶囊之间没有等待
            var modes = []
            var seen = function() { modes.push(app.nav.mode) }
            app.navChanged.connect(seen)
            wait(450)
            var t = touchEvent(app)
            t.press(0, app, 160, 6); t.commit()
            t.move(0, app, 160, 40); t.commit()
            t.move(0, app, 162, 80); t.commit()
            t.release(0, app, 162, 80); t.commit()
            compare(app.nav.overlay, "menu")
            compare(menu.y, 0)
            touchTap(findChild(menu, "capsule"), 60, 32)   // 录音笔模式下点「外接」那一半
            app.navChanged.disconnect(seen)
            menu.animated = true
            compare(calls("setMode"), 1)
            verify(modes.indexOf("external") >= 0, "nav never became external: " + JSON.stringify(modes))
            compare(app.nav.overlay, null)
        }
        function test_touch_quick_double_tap_then_later_tap() {
            openMenu()
            wait(450)
            var minus = findChild(app, "volMinus")
            touchTap(minus, 30, 30)
            touchTap(minus, 30, 30)                     // 400ms 内第二下 → Qt 发双击
            wait(600)
            touchTap(minus, 30, 30)
            compare(calls("setVolume"), 3)
        }
        // ---- 触摸也算操作（M7）----
        function test_touch_on_rec_idle_restarts_idle_timer() {
            app.idleRecorderMs = 400
            app.noteActivity()
            wait(250)
            touchTap(app, 160, 160)                     // 待机页上没有任何控件
            wait(250)
            verify(app.screenOn, "touch did not restart the idle timer")
            tryVerify(function() { return !app.screenOn }, 1000)
        }
        function test_mouse_on_session_restarts_idle_timer() {
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            app.idleRecorderMs = 400
            app.noteActivity()
            wait(250)
            mouseClick(app, 160, 160)
            wait(250)
            verify(app.screenOn, "click did not restart the idle timer")
        }
        function test_touch_while_screen_off_only_wakes() {
            app.nav = { mode: "recorder", page: "recIdle", overlay: "power" }
            app.setScreenOn(false)
            var b = findChild(app, "power.off")
            mouseClick(b)
            verify(app.screenOn)
            compare(calls("power.off"), 0)
            mouseClick(b)
            compare(calls("power.off"), 1)
        }
        function test_wake_touch_right_after_a_tap_only_wakes() {
            openMenu()
            wait(450)
            var minus = findChild(app, "volMinus")
            touchTap(minus, 30, 30)
            app.setScreenOn(false)
            touchTap(minus, 30, 30)                     // 400ms 内：Qt 把它合成双击，交给唤醒层
            verify(app.screenOn)
            compare(calls("setVolume"), 1)
            wait(600)
            touchTap(minus, 30, 30)
            compare(calls("setVolume"), 2)
        }
        function test_touch_reaches_external_touchpad() {
            push({ mode: "external" })
            var t = touchEvent(app)
            t.press(0, app, 180, 150); t.commit()
            var dot = findChild(findChild(app, "scr_external"), "dot")
            var shown = dot.opacity
            t.release(0, app, 180, 150); t.commit()
            compare(shown, 1)
        }
        function test_capsule_tap_while_recording_does_not_switch() {
            push({ rec: { state: "recording", elapsed: 10, marks: 0, freeHours: 186 } })
            openMenu()
            mouseClick(findChild(app, "capsule"), 60, 32)
            compare(calls("setMode"), 0)
            compare(app.nav.overlay, "menu")
            compare(findChild(app, "footer").text, "先保存录音")
        }
        function test_mouse_capsule_tap_switches_mode() {
            openMenu()
            mouseClick(findChild(app, "capsule"), 60, 32)
            compare(calls("setMode"), 1)
            compare(app.nav.overlay, null)
        }
    }
}
