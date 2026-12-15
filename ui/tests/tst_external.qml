import QtQuick 2.9
import QtTest 1.2
import "../screens"

Item {
    id: root
    width: 320; height: 320
    Component { id: extComp; External {} }

    TestCase {
        name: "External"
        when: windowShown

        function st(over) {
            var s = { mode: "external", mic: { state: "off", level: 0, elapsed: 0 },
                      conn: { bt: "connected" }, battery: { pct: 51, charging: false },
                      keys: { left: "右键", right: "麦克风" } }
            for (var k in over) s[k] = over[k]
            return s
        }
        function create(s) { return createTemporaryObject(extComp, root, { st: s }) }

        function test_idle() {
            var o = create(st({}))
            compare(findChild(o, "hint").text, "触控板")
            verify(findChild(o, "hint").visible)
            verify(!findChild(o, "micInfo").visible)
            compare(findChild(o, "br").text, "麦克风")
            compare(String(findChild(o, "br").color), "#8e8e93")
            compare(findChild(o, "bl").text, "右键")
            compare(findChild(o, "tl").text, "外接")
            compare(findChild(o, "ring").sweep, 0)
        }
        function test_bt_disconnected() {
            compare(findChild(create(st({ conn: { bt: "none" } })), "hint").text, "未连接\n下拉配对")
        }
        function test_mic_on() {
            var o = create(st({ mic: { state: "on", level: 0.5, elapsed: 7.2 } }))
            compare(findChild(o, "br").text, "点按关闭")
            compare(String(findChild(o, "br").color), "#ff6b1a")
            verify(findChild(o, "micInfo").visible)
            verify(!findChild(o, "hint").visible)
            compare(findChild(o, "micTime").text, "0:07")
            tryVerify(function() { return findChild(o, "ring").sweep > 100 }, 2000)
        }
        function test_mic_ptt() {
            compare(findChild(create(st({ mic: { state: "ptt", level: 0.3, elapsed: 1 } })), "br").text, "松开结束")
        }
        function test_custom_key_names() {
            var o = create(st({ keys: { left: "回车", right: "听写" } }))
            compare(findChild(o, "bl").text, "回车")
            compare(findChild(o, "br").text, "听写")
        }
        function test_inner_touch_shows_dot() {
            var o = create(st({}))
            mousePress(o, 180, 150)
            var d = findChild(o, "dot")
            compare(d.opacity, 1)
            compare(d.x, 172)
            compare(findChild(o, "hint").text, "")
            mouseRelease(o, 180, 150)
            tryCompare(d, "opacity", 0)
        }
        function test_outer_touch_shows_feedback() {
            var o = create(st({}))
            mousePress(o, 286, 160)
            var r = findChild(o, "ring")
            compare(r.feedbackOpacity, 0.5)
            verify(Math.abs(r.feedbackStart - 90) < 0.5)
            mouseRelease(o, 286, 160)
            tryCompare(r, "feedbackOpacity", 0, 2000)
        }
        function test_inner_drag_outside_keeps_dot() {
            var o = create(st({}))
            mousePress(o, 180, 150)
            mouseMove(o, 300, 160, 0, Qt.LeftButton)
            var d = findChild(o, "dot")
            compare(d.x, 292)
            compare(d.opacity, 1)
            compare(findChild(o, "ring").feedbackOpacity, 0)
            mouseRelease(o, 300, 160)
        }
        function test_top_strip_touch_no_feedback() {
            var o = create(st({}))
            mousePress(o, 160, 10)
            compare(findChild(o, "dot").opacity, 0)
            compare(findChild(o, "ring").feedbackOpacity, 0)
            mouseRelease(o, 160, 10)
        }
        function test_touch_dims_mic_info() {
            var o = create(st({ mic: { state: "on", level: 0.5, elapsed: 3 } }))
            mousePress(o, 170, 160)
            tryCompare(findChild(o, "micInfo"), "opacity", 0.2)
            mouseRelease(o, 170, 160)
            tryCompare(findChild(o, "micInfo"), "opacity", 1)
        }
    }
}
