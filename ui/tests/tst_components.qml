import QtQuick 2.9
import QtTest 1.2
import "../components"
import "../logic/theme.js" as T
import "../logic/ring.js" as R

Item {
    id: root
    width: 320; height: 320

    Component { id: ringComp; Ring {} }
    Component { id: cornersComp; Corners {} }
    Component { id: toastComp; Toast {} }
    Component { id: tapComp; Tap { width: 100; height: 100 } }
    SignalSpy { id: tapSpy; signalName: "tapped" }
    Component { id: thrComp; Throttle { interval: 100 } }
    SignalSpy { id: thrSpy; signalName: "send" }

    TestCase {
        name: "Components"
        when: windowShown

        function px(ring, deg) {
            var p = R.point(deg, T.ringR)
            return ring.getContext("2d").getImageData(Math.round(p.x), Math.round(p.y), 1, 1).data
        }
        function painted(ring, n) { tryVerify(function() { return ring.paintCount > n }, 2000) }

        function test_ring_arc_and_track() {
            var r = createTemporaryObject(ringComp, root, { sweep: 90 })
            painted(r, 0)
            var on = px(r, 45), off = px(r, 225)
            compare(on[0], 255); verify(on[1] > 90 && on[1] < 120)       // 橙色 #FF6B1A
            compare(off[0], 28); compare(off[1], 28); compare(off[2], 30)  // 轨道 #1C1C1E
        }
        function test_ring_marks() {
            var r = createTemporaryObject(ringComp, root, { sweep: 0, marks: [180] })
            painted(r, 0)
            compare(px(r, 180)[0], 255)
            compare(px(r, 90)[0], 28)
            // 标记点半径 4：圆心 (160,286)，像素 164 的中心距圆心 4.5，必须还是轨道色（半径 5 时会是橙色）
            var side = r.getContext("2d").getImageData(164, 286, 1, 1).data
            compare(side[0], 28); compare(side[1], 28); compare(side[2], 30)
        }
        function test_ring_repaints_on_change() {
            var r = createTemporaryObject(ringComp, root, { sweep: 10 })
            painted(r, 0)
            var n = r.paintCount
            r.sweep = 200
            painted(r, n)
            compare(px(r, 180)[0], 255)
        }
        function test_hidden_ring_does_not_paint_until_shown() {
            var r = createTemporaryObject(ringComp, root, { sweep: 10 })
            painted(r, 0)
            r.visible = false
            wait(50)
            var n = r.paintCount
            r.sweep = 100; r.sweep = 200
            wait(150)
            compare(r.paintCount, n)
            r.visible = true
            painted(r, n)
            compare(px(r, 180)[0], 255)
        }
        function test_ring_feedback_arc() {
            var r = createTemporaryObject(ringComp, root, { feedbackStart: 270, feedbackOpacity: 0.5 })
            painted(r, 0)
            verify(px(r, 270)[0] > 100)      // 半透明白叠在轨道上
            compare(px(r, 90)[0], 28)
        }
        function test_corners_texts_and_colors() {
            var c = createTemporaryObject(cornersComp, root, {
                topLeft: "外接", battery: 51, bottomLeft: "右键", bottomRight: "松开结束", bottomRightActive: true })
            compare(findChild(c, "tl").text, "外接")
            compare(findChild(c, "bl").text, "右键")
            compare(findChild(c, "br").text, "松开结束")
            compare(String(findChild(c, "br").color), "#ff6b1a")
            compare(String(findChild(c, "bl").color), "#8e8e93")
            compare(findChild(c, "pctText").text, "51")
        }
        function test_tap_counts_every_touch_tap_once() {
            var t = createTemporaryObject(tapComp, root)
            tapSpy.target = t; tapSpy.clear()
            wait(450)                                   // 前面的触摸不会和第一下凑成双击
            for (var i = 0; i < 3; i++) {               // 第二下在 400ms 内 → Qt 合成双击
                var s = touchEvent(t)
                s.press(0, t, 50, 50); s.commit()
                s.release(0, t, 50, 50); s.commit()
                if (i === 1) wait(600)
            }
            compare(tapSpy.count, 3)
            verify(!t.pressed)
            mouseDoubleClickSequence(t, 20, 30)          // 鼠标双击：clicked + doubleClicked
            compare(tapSpy.count, 5)
            compare(tapSpy.signalArguments[4][0], 20)
            compare(tapSpy.signalArguments[4][1], 30)
        }
        function test_throttle() {
            var t = createTemporaryObject(thrComp, root)
            thrSpy.target = t; thrSpy.clear()
            t.push(1); compare(thrSpy.count, 1)                 // 第一下立刻发
            t.push(2); t.push(3); compare(thrSpy.count, 1)      // 间隔内先存着
            tryCompare(thrSpy, "count", 2, 500)
            compare(thrSpy.signalArguments[1][0], 3)            // 间隔到了发最新的值
            t.push(3); wait(150); compare(thrSpy.count, 2)      // 和上次发的一样：不发
            t.push(4); compare(thrSpy.count, 3)                 // 空闲后的新值立刻发
            t.push(5); t.finish()                               // 松手：立刻补发最后一个值
            compare(thrSpy.count, 4); compare(thrSpy.signalArguments[3][0], 5)
            wait(150); compare(thrSpy.count, 4)
            t.push(5); compare(thrSpy.count, 5)                 // 新的一次手势：第一个值总是发
        }
        function test_toast_shows_and_hides() {
            var t = createTemporaryObject(toastComp, root, { text: "" })
            var label = findChild(t, "toastText")
            tryCompare(label, "opacity", 0)
            t.text = "已保存"
            compare(label.text, "已保存")
            tryCompare(label, "opacity", 1)
        }
    }
}
