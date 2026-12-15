package gesture

import (
	"math"
	"strings"
	"testing"
	"time"
)

type rig struct {
	e   *Engine
	got []Event
}

func newRig(p Params) *rig {
	if p.PointerSpeed == 0 {
		p.PointerSpeed = 1
	}
	if p.TwoFingerStepPx == 0 {
		p.TwoFingerStepPx = 10
	}
	return &rig{e: New(p)}
}

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

func pt(id int, x, y float64) Point { return Point{ID: id, X: x, Y: y} }

// ring 回傳半徑 110、角度 deg（螢幕座標，順時針為正）的點。
func ring(id int, deg float64) Point {
	r := deg * math.Pi / 180
	return pt(id, 160+110*math.Cos(r), 160+110*math.Sin(r))
}

func (r *rig) at(t int, pts ...Point) *rig {
	r.got = append(r.got, r.e.Feed(Frame{T: ms(t), Points: pts})...)
	return r
}

func (r *rig) tick(t int) *rig {
	r.got = append(r.got, r.e.Tick(ms(t))...)
	return r
}

// take 回傳到目前為止的事件並清空。
func (r *rig) take() string {
	var s []string
	for _, e := range r.got {
		s = append(s, e.String())
	}
	r.got = nil
	return strings.Join(s, " ")
}

func expect(t *testing.T, r *rig, want string) {
	t.Helper()
	if got := r.take(); got != want {
		t.Fatalf("得到 %q，應該是 %q", got, want)
	}
}

// 預設曲線兩端仍是 UI 規格 §6.1 的 1.5 倍和 6 倍，中間改成 S 形（smoothstep），兩端不再有折角。
func TestAccelCurve(t *testing.T) {
	for v, want := range map[float64]float64{0: 1.5, 1: 1.5, 1.9: 1.626, 5.5: 3.75, 9.1: 5.874, 10: 6, 100: 6} {
		if got := Accel(v); math.Abs(got-want) > 1e-9 {
			t.Errorf("Accel(%v) = %v，應為 %v", v, got, want)
		}
	}
	p := Params{AccelMin: 1, AccelMax: 3}
	if got := p.Gain(5.5); math.Abs(got-2) > 1e-9 {
		t.Errorf("自訂 1～3 倍時中點 = %v，應為 2", got)
	}
}

// 速度用指數平均（時間常數 VelSmooth），手指突然變快時倍率逐幀上升，不會一下跳到 6 倍。
func TestVelocitySmoothing(t *testing.T) {
	r := newRig(Params{VelSmooth: 40 * time.Millisecond})
	r.at(0, pt(1, 100, 160)).at(16, pt(1, 110, 160)) // 超過 8px：開始移動
	r.take()
	x, tm := 110.0, 16
	for i := 0; i < 5; i++ { // 慢慢移動：每幀 1px
		x, tm = x+1, tm+16
		r.at(tm, pt(1, x, 160))
	}
	r.take()
	var outs []int
	for i := 0; i < 12; i++ { // 突然變快：每幀 10.4px
		x, tm = x+10.4, tm+16
		r.at(tm, pt(1, x, 160))
		sum := 0
		for _, e := range r.got {
			sum += e.DX
		}
		r.got = nil
		outs = append(outs, sum)
	}
	if outs[0] > 40 {
		t.Fatalf("剛變快的第一幀輸出 %d，應該還沒到 6 倍（約 62）", outs[0])
	}
	for i := 1; i < len(outs); i++ {
		if outs[i] < outs[i-1]-1 {
			t.Fatalf("倍率應該逐幀上升：%v", outs)
		}
	}
	if last := outs[len(outs)-1]; last < 58 || last > 64 {
		t.Fatalf("穩定之後應該接近 6 倍（約 62），得到 %v", outs)
	}
}

func TestSetParamsWhileMoving(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(16, pt(1, 170, 160)).at(33, pt(1, 171, 160))
	expect(t, r, "m(2,0)")
	p := r.e.Params()
	p.PointerSpeed = 2
	r.e.SetParams(p)
	r.at(50, pt(1, 172, 160)) // 1px × 1.5 倍 × 2 + 上次的餘數 −0.5 = 2.5 → 四捨五入送 3
	expect(t, r, "m(3,0)")
}

func TestTapClicksOnlyAfterWindow(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(100)
	r.tick(200)
	expect(t, r, "")
	r.tick(350)
	expect(t, r, "d1 u1")
}

func TestLongPressIsNotATap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(200).tick(600) // 剛好 200ms 就不算輕點
	expect(t, r, "")
}

func TestExactlySlopIsStillTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(30, pt(1, 168, 160)).at(100).tick(400) // 剛好 8px 還不算移動
	expect(t, r, "d1 u1")
}

func TestSmallMovementStillTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(30, pt(1, 165, 160)).at(100).tick(400)
	expect(t, r, "d1 u1")
}

func TestPointerMoveWithAccelAndRemainder(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(16, pt(1, 170, 160)) // 超過 8px：開始移動，這段位移丟掉
	expect(t, r, "")
	r.at(33, pt(1, 171, 160)) // v≈0.98 → 1.5 倍 → 1.5 → 送 2，餘 −0.5
	expect(t, r, "m(2,0)")
	r.at(50, pt(1, 172, 160)) // 1.5 − 0.5 = 1
	expect(t, r, "m(1,0)")
	r.at(66, pt(1, 182, 160)) // v≈10.4 → 6 倍
	expect(t, r, "m(60,0)")
	r.at(80).tick(500)
	expect(t, r, "")
}

func TestPointerSpeedScales(t *testing.T) {
	r := newRig(Params{PointerSpeed: 2})
	r.at(0, pt(1, 160, 160)).at(16, pt(1, 170, 160)).at(33, pt(1, 171, 160))
	expect(t, r, "m(3,0)")
}

func TestTrackingContinuesOutsideInner(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 200, 160)).at(16, pt(1, 210, 160)).at(33, pt(1, 300, 160))
	if got := r.take(); !strings.HasPrefix(got, "m(") {
		t.Fatalf("滑出內圈後應該繼續移動指針，得到 %q", got)
	}
}

func TestDoubleTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80).at(150, pt(2, 160, 160)).at(230)
	expect(t, r, "d1 u1 d1 u1")
	r.tick(600)
	expect(t, r, "")
}

func TestTapThenDrag(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80).at(150, pt(2, 160, 160)).at(170, pt(2, 175, 160))
	expect(t, r, "d1")
	r.at(186, pt(2, 180, 160))
	if got := r.take(); !strings.HasPrefix(got, "m(") {
		t.Fatalf("拖動中應該送位移，得到 %q", got)
	}
	r.at(300).tick(700)
	expect(t, r, "u1")
}

func TestLongPressAfterTapStillClicksFirstTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80).at(150, pt(2, 160, 160)).at(450)
	expect(t, r, "d1 u1")
}

func TestNewTouchAfterWindowFlushesPendingTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80).at(400, pt(2, 160, 160))
	expect(t, r, "d1 u1")
}

func TestTwoFingerTapRightClick(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 150, 160)).at(30, pt(1, 150, 160), pt(2, 170, 160)).at(150, pt(2, 170, 160)).at(180)
	expect(t, r, "d2 u2")
}

func TestTwoFingerSlowLiftNoRightClick(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 150, 160)).at(30, pt(1, 150, 160), pt(2, 170, 160)).at(400)
	expect(t, r, "")
}

func TestTwoFingerScrollVertical(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 150, 150), pt(2, 170, 150))
	r.at(16, pt(1, 150, 138), pt(2, 170, 138)) // 兩指都超過 8px、同向：開始捲動
	expect(t, r, "")
	r.at(33, pt(1, 150, 128), pt(2, 170, 128)) // 往上 10px → wheel +1
	expect(t, r, "s(1,0)")
	r.at(50, pt(1, 150, 103), pt(2, 170, 103)) // 往上 25px → +2，餘 5
	expect(t, r, "s(2,0)")
	r.at(70).tick(500)
	expect(t, r, "")
}

func TestTwoFingerScrollHorizontalAndInvert(t *testing.T) {
	r := newRig(Params{ScrollInvert: true})
	r.at(0, pt(1, 150, 150), pt(2, 150, 170))
	r.at(16, pt(1, 138, 150), pt(2, 138, 170))
	r.at(33, pt(1, 128, 150), pt(2, 128, 170)) // 往左 10px：正常是 pan −1，反轉後 +1
	expect(t, r, "s(0,1)")
}

func TestPinchDoesNotScrollOrClick(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 150, 160), pt(2, 170, 160))
	r.at(16, pt(1, 130, 160), pt(2, 190, 160)).at(33, pt(1, 110, 160), pt(2, 210, 160)).at(60)
	expect(t, r, "")
}

func TestRingClockwiseScrollsDownSlowAndFast(t *testing.T) {
	r := newRig(Params{})
	r.at(0, ring(1, 0))
	for i := 1; i <= 16; i++ { // 每 17ms 轉 1°：倍率 1，16° 剛好 1 格
		r.at(17*i, ring(1, float64(i)))
	}
	expect(t, r, "s(1,0)")
	r.at(300)
	r = newRig(Params{})
	r.at(0, ring(1, 0)).at(16, ring(1, 12)) // 每幀 12°：倍率 3 → 36° → 2 格
	expect(t, r, "s(2,0)")
}

func TestRingCounterClockwiseAndInvert(t *testing.T) {
	r := newRig(Params{})
	r.at(0, ring(1, 0)).at(16, ring(1, -12))
	expect(t, r, "s(-2,0)")
	r = newRig(Params{RingInvert: true})
	r.at(0, ring(1, 0)).at(16, ring(1, 12))
	expect(t, r, "s(-2,0)")
}

func TestRingAngleWrapsAcross180(t *testing.T) {
	r := newRig(Params{})
	r.at(0, ring(1, 179)).at(17, ring(1, -179)) // 只轉了 +2°，不是 −358°
	expect(t, r, "")
	for i := 1; i <= 14; i++ {
		r.at(17+17*i, ring(1, -179+float64(i)))
	}
	expect(t, r, "s(1,0)")
}

func TestTopEdgeHoldThenRing(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 10)).at(100, pt(1, 200, 10))
	expect(t, r, "") // 觀望中什麼都不送
	r.tick(260)      // 250ms 到：以目前位置當新的起點，起點在外圈 → 外圈捲動
	r.at(276, pt(1, 220, 15))
	expect(t, r, "s(1,0)")
}

func TestTopEdgeReleasedEarlyDoesNothing(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 10)).at(100).tick(500)
	expect(t, r, "")
}

func TestSecondFingerDuringDragReleasesButton(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80).at(150, pt(2, 160, 160)).at(170, pt(2, 175, 160))
	r.at(186, pt(2, 175, 160), pt(3, 200, 160))
	expect(t, r, "d1 u1")
}

func TestResetDropsPendingTap(t *testing.T) {
	r := newRig(Params{})
	r.at(0, pt(1, 160, 160)).at(80)
	r.e.Reset()
	r.tick(500)
	expect(t, r, "")
}

// 左右邊條（x < 24、x > 296）和頂部一樣先觀望 250ms（螢幕捷徑頁設計 §3.2）。
// 座標是 TestTopEdgeHoldThenRing 繞圓心轉 ∓90° 得來的，所以捲動結果一樣。
func TestSideEdgeHoldThenRing(t *testing.T) {
	for _, c := range []struct {
		name             string
		start, mid, a, b Point
	}{
		{"左", pt(1, 10, 160), pt(1, 10, 90), pt(1, 10, 120), pt(1, 15, 100)},
		{"右", pt(1, 310, 160), pt(1, 310, 230), pt(1, 310, 200), pt(1, 305, 220)},
	} {
		r := newRig(Params{})
		r.at(0, c.start).at(50, c.mid).at(100, c.a)
		if got := r.take(); got != "" {
			t.Fatalf("%s邊條觀望中不能送東西：%q", c.name, got)
		}
		r.tick(260)
		r.at(276, c.b)
		if got := r.take(); got != "s(1,0)" {
			t.Fatalf("%s邊條觀望結束後要接回外圈捲動：%q", c.name, got)
		}
	}
}

func TestSideEdgeReleasedEarlyDoesNothing(t *testing.T) {
	for _, x := range []float64{10, 310} {
		r := newRig(Params{})
		r.at(0, pt(1, x, 160)).at(100).tick(500)
		expect(t, r, "")
	}
}

// 邊條不含 24 和 296 本身：從那裡開始就直接外圈捲動，不觀望。
func TestSideStripBoundaryIsRing(t *testing.T) {
	polar := func(rad, deg float64) Point {
		a := deg * math.Pi / 180
		return pt(1, 160+rad*math.Cos(a), 160+rad*math.Sin(a))
	}
	r := newRig(Params{})
	r.at(0, pt(1, 24, 160)).at(16, polar(136, 168)) // 逆時針 12°：倍率 3 → 36° → 2 格
	expect(t, r, "s(-2,0)")
	r = newRig(Params{})
	r.at(0, pt(1, 296, 160)).at(16, polar(136, 12))
	expect(t, r, "s(2,0)")
}
