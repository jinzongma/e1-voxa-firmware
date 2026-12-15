import QtQuick 2.9
import QtTest 1.2
import "../logic/ring.js" as R

TestCase {
    name: "Ring"

    function near(a, b) { return Math.abs(a - b) < 0.01 }

    function test_point() {
        var p = R.point(0, 126); verify(near(p.x, 160) && near(p.y, 34))
        p = R.point(90, 126); verify(near(p.x, 286) && near(p.y, 160))
        p = R.point(180, 10); verify(near(p.x, 160) && near(p.y, 170))
    }
    function test_angleAt() {
        verify(near(R.angleAt(160, 34), 0))
        verify(near(R.angleAt(286, 160), 90))
        verify(near(R.angleAt(160, 300), 180))
        verify(near(R.angleAt(20, 160), 270))
    }
    function test_zone() {
        compare(R.zone(160, 10), "top")
        compare(R.zone(160, 160), "inner")
        compare(R.zone(260, 160), "inner")   // 恰好 100
        compare(R.zone(261, 160), "outer")
        compare(R.zone(5, 315), "outer")     // 角落也算外圈
    }
    function test_sweeps() {
        compare(R.levelSweep(0.5), 150)
        compare(R.levelSweep(2), 300)
        compare(R.levelSweep(-1), 0)
        compare(R.minuteSweep(90), 180)
        compare(R.progressSweep(192, 768), 90)
        compare(R.progressSweep(5, 0), 0)
        compare(R.markAngles([192, 384], 768), [90, 180])
        compare(R.markAngles([1], 0), [])
    }
    function test_angleDelta() {
        compare(R.angleDelta(350, 10), 20)
        compare(R.angleDelta(10, 350), -20)
        compare(R.angleDelta(0, 180), 180)
        compare(R.angleDelta(90, 90), 0)
    }
    function test_smooth() {
        verify(near(R.smooth(0, 1, 80), 1 - Math.exp(-1)))      // 上升 80ms
        verify(near(R.smooth(1, 0, 300), Math.exp(-1)))         // 下降 300ms
        compare(R.smooth(0.4, 0.4, 33), 0.4)
    }
}
