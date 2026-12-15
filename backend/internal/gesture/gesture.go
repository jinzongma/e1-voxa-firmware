// Package gesture 把觸控幀變成滑鼠動作（設計文件 §6.3；參數來自 UI 規格 §5.1、§6）。純邏輯，不碰硬體。
package gesture

import (
	"fmt"
	"math"
	"time"
)

type Point struct {
	ID   int
	X, Y float64
}

// Frame 是一次 SYN_REPORT 時所有按著的觸點；T 是讀到這一幀的時間（單調時鐘）。
type Frame struct {
	T      time.Duration
	Points []Point
}

type Kind int

const (
	Move Kind = iota + 1
	ButtonDown
	ButtonUp
	Scroll
)

type Button int

const (
	Left  Button = 1
	Right Button = 2
)

type Event struct {
	Kind       Kind
	DX, DY     int
	Button     Button
	Wheel, Pan int
}

func (e Event) String() string {
	switch e.Kind {
	case Move:
		return fmt.Sprintf("m(%d,%d)", e.DX, e.DY)
	case ButtonDown:
		return fmt.Sprintf("d%d", e.Button)
	case ButtonUp:
		return fmt.Sprintf("u%d", e.Button)
	case Scroll:
		return fmt.Sprintf("s(%d,%d)", e.Wheel, e.Pan)
	}
	return "?"
}

type Params struct {
	PointerSpeed    float64
	TwoFingerStepPx float64
	ScrollInvert    bool
	RingInvert      bool
	// AccelMin／AccelMax：慢速和快速時的倍率；0 表示用 UI 規格的 1.5 和 6。
	AccelMin, AccelMax float64
	// VelSmooth：手指速度的指數平均時間常數；0 表示不平滑，直接用這一幀的速度。
	VelSmooth time.Duration
}

const (
	defaultAccelMin = 1.5
	defaultAccelMax = 6.0
	accelVLow       = 1.0  // 速度低於這個（像素／60Hz 幀）用 AccelMin
	accelVHigh      = 10.0 // 速度高於這個用 AccelMax
)

// Gain 是速度 v（像素／60Hz 幀）對應的倍率，不含 PointerSpeed。
// 兩端之間用 smoothstep：倍率隨速度連續變化，轉折處沒有折角，手感比直線夾限順。
func (p Params) Gain(v float64) float64 {
	lo, hi := p.AccelMin, p.AccelMax
	if lo <= 0 {
		lo = defaultAccelMin
	}
	if hi <= 0 {
		hi = defaultAccelMax
	}
	x := clamp((v-accelVLow)/(accelVHigh-accelVLow), 0, 1)
	return lo + (hi-lo)*x*x*(3-2*x)
}

const (
	CenterX       = 160.0
	CenterY       = 160.0
	InnerRadius   = 100.0
	TopEdge       = 24.0
	SideEdge      = 24.0  // 左右邊條（螢幕捷徑頁設計 §3.1）
	ScreenSize    = 320.0 // 螢幕寬高
	Slop          = 8.0
	TapMax        = 200 * time.Millisecond
	TapDragWindow = 250 * time.Millisecond
	EdgeHold      = 250 * time.Millisecond
	TwoTapWindow  = 250 * time.Millisecond
	RingStepDeg   = 15.0
	frame60       = 16667 * time.Microsecond
)

type phase int

const (
	pIdle      phase = iota
	pEdgeHold        // 頂部或左右邊條觀望中
	pUndecided       // 內圈按下、還沒超過移動門檻
	pMoving          // 移動指針
	pDragging        // 按著左鍵移動
	pRing            // 外圈捲動
	pTwo             // 雙指
	pWaitAllUp       // 雙指手勢後，等所有手指抬起
)

type Engine struct {
	p  Params
	ph phase
	n  int // 上一幀的手指數

	id          int
	start, last Point
	t0, lastT   time.Duration
	second      bool // 這次觸控開始時有待定輕點（可能是雙擊或拖動）
	pendingTap  bool
	tapUpAt     time.Duration
	remX, remY  float64
	vel         float64 // 平滑後的手指速度（像素／60Hz 幀）
	velOK       bool
	ringAngle   float64
	ringAcc     float64

	two                 bool
	twoStart, twoLast   map[int]Point
	twoT0               time.Duration
	twoMoved, twoScroll bool
	accX, accY          float64
}

func New(p Params) *Engine { return &Engine{p: p} }

// Params／SetParams：讀取和即時調整參數（debug.pointer 用），進行中的手勢不受影響。
func (e *Engine) Params() Params     { return e.p }
func (e *Engine) SetParams(p Params) { e.p = p }

// Reset 丟掉所有進行中的手勢和待定輕點（例如浮層打開時）。
func (e *Engine) Reset() { *e = Engine{p: e.p} }

// Accel 是預設參數的倍率曲線。
func Accel(v float64) float64 { return Params{}.Gain(v) }

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

func dist(p Point) float64  { return math.Hypot(p.X-CenterX, p.Y-CenterY) }
func angle(p Point) float64 { return math.Atan2(p.Y-CenterY, p.X-CenterX) * 180 / math.Pi }

// perFrame 把 dt 換算成「幾個 60Hz 幀」。
func perFrame(dt time.Duration) float64 {
	if dt <= 0 {
		dt = time.Millisecond
	}
	return float64(dt) / float64(frame60)
}

func click(out []Event, b Button) []Event {
	return append(out, Event{Kind: ButtonDown, Button: b}, Event{Kind: ButtonUp, Button: b})
}

func (e *Engine) flushTap(out []Event) []Event {
	if e.pendingTap {
		e.pendingTap = false
		out = click(out, Left)
	}
	return out
}

func (e *Engine) Feed(f Frame) []Event {
	var out []Event
	pts := f.Points
	if len(pts) > 2 {
		pts = pts[:2]
	}
	n := len(pts)
	switch {
	case e.n == 0 && n == 0:
	case e.n == 0:
		out = e.firstDown(f.T, pts[0], out)
		if n == 2 {
			out = e.secondDown(f.T, pts, out)
		}
	case n == 0:
		out = e.allUp(f.T, out)
	case e.ph == pWaitAllUp && n == 1:
		// 雙指手勢後剩下的那根手指不做任何事
	case e.n == 1 && n == 1:
		if pts[0].ID != e.id {
			out = e.allUp(f.T, out)
			out = e.firstDown(f.T, pts[0], out)
		} else {
			out = e.move1(f.T, pts[0], out)
		}
	case e.n == 1 && n == 2:
		out = e.secondDown(f.T, pts, out)
	case e.n == 2 && n == 2:
		out = e.move2(pts, out)
	case e.n == 2 && n == 1:
		if e.ph == pTwo {
			e.ph = pWaitAllUp
		}
	}
	e.n = n
	return out
}

// Tick 處理計時：待定輕點到期送單擊、邊條觀望到期（手指不動時不會有新幀，所以要靠 Tick）。
func (e *Engine) Tick(now time.Duration) []Event {
	var out []Event
	if e.pendingTap && e.n == 0 && now-e.tapUpAt >= TapDragWindow {
		out = e.flushTap(out)
	}
	if e.ph == pEdgeHold && now-e.t0 >= EdgeHold {
		e.endEdgeHold(e.last, now)
	}
	return out
}

// inEdge：起點在頂部或左右邊條（UI 規格 §5.1、螢幕捷徑頁設計 §3.1）。先觀望，等介面判斷是不是下拉或捷徑頁。
func inEdge(p Point) bool { return p.Y < TopEdge || p.X < SideEdge || p.X > ScreenSize-SideEdge }

func (e *Engine) firstDown(t time.Duration, p Point, out []Event) []Event {
	if e.pendingTap && t-e.tapUpAt >= TapDragWindow {
		out = e.flushTap(out)
	}
	e.id, e.start, e.last, e.t0, e.lastT = p.ID, p, p, t, t
	e.remX, e.remY, e.ringAcc = 0, 0, 0
	e.velOK = false
	e.two, e.twoMoved, e.twoScroll, e.second = false, false, false, false
	switch {
	case inEdge(p):
		out = e.flushTap(out)
		e.ph = pEdgeHold
	case dist(p) > InnerRadius:
		out = e.flushTap(out)
		e.ph, e.ringAngle = pRing, angle(p)
	default:
		e.ph, e.second = pUndecided, e.pendingTap
	}
	return out
}

// endEdgeHold：觀望結束，以目前位置當新的起點（時間也從這裡算），依起點所在區域繼續。
func (e *Engine) endEdgeHold(p Point, t time.Duration) {
	e.start, e.t0, e.last, e.lastT = p, t, p, t
	if dist(p) > InnerRadius {
		e.ph, e.ringAngle = pRing, angle(p)
	} else {
		e.ph, e.second = pUndecided, false
	}
}

func (e *Engine) move1(t time.Duration, p Point, out []Event) []Event {
	switch e.ph {
	case pEdgeHold:
		if t-e.t0 >= EdgeHold {
			e.endEdgeHold(p, t)
		}
	case pUndecided:
		if math.Hypot(p.X-e.start.X, p.Y-e.start.Y) > Slop {
			if e.second {
				e.pendingTap, e.ph = false, pDragging
				out = append(out, Event{Kind: ButtonDown, Button: Left})
			} else {
				e.ph = pMoving
			}
		}
	case pMoving, pDragging:
		out = e.pointer(t, p, out)
	case pRing:
		out = e.ring(t, p, out)
	}
	e.last, e.lastT = p, t
	return out
}

func (e *Engine) pointer(t time.Duration, p Point, out []Event) []Event {
	dx, dy := p.X-e.last.X, p.Y-e.last.Y
	v := math.Hypot(dx, dy) / perFrame(t-e.lastT)
	if e.p.VelSmooth > 0 && e.velOK {
		e.vel += (1 - math.Exp(-float64(t-e.lastT)/float64(e.p.VelSmooth))) * (v - e.vel)
	} else {
		e.vel = v
	}
	e.velOK = true
	g := e.p.Gain(e.vel) * e.p.PointerSpeed
	fx, fy := dx*g+e.remX, dy*g+e.remY
	ix, iy := math.Round(fx), math.Round(fy)
	e.remX, e.remY = fx-ix, fy-iy
	if ix != 0 || iy != 0 {
		out = append(out, Event{Kind: Move, DX: int(ix), DY: int(iy)})
	}
	return out
}

func (e *Engine) ring(t time.Duration, p Point, out []Event) []Event {
	a := angle(p)
	d := a - e.ringAngle
	for d > 180 {
		d -= 360
	}
	for d <= -180 {
		d += 360
	}
	e.ringAngle = a
	w := math.Abs(d) / perFrame(t-e.lastT)
	e.ringAcc += d * (1 + 2*clamp((w-3)/9, 0, 1))
	ticks := math.Trunc(e.ringAcc / RingStepDeg)
	e.ringAcc -= ticks * RingStepDeg
	if ticks != 0 {
		wheel := int(ticks)
		if e.p.RingInvert {
			wheel = -wheel
		}
		out = append(out, Event{Kind: Scroll, Wheel: wheel})
	}
	return out
}

func (e *Engine) secondDown(t time.Duration, pts []Point, out []Event) []Event {
	if e.ph == pDragging {
		out = append(out, Event{Kind: ButtonUp, Button: Left})
	}
	out = e.flushTap(out)
	e.ph, e.two, e.twoMoved, e.twoScroll = pTwo, true, false, false
	e.twoT0, e.accX, e.accY, e.remX, e.remY = t, 0, 0, 0, 0
	e.twoStart, e.twoLast = map[int]Point{}, map[int]Point{}
	for _, p := range pts {
		e.twoStart[p.ID], e.twoLast[p.ID] = p, p
	}
	return out
}

func (e *Engine) move2(pts []Point, out []Event) []Event {
	if e.ph != pTwo {
		return out
	}
	var disp [2][2]float64
	var sx, sy float64
	for i, p := range pts {
		s, ok := e.twoStart[p.ID]
		l, ok2 := e.twoLast[p.ID]
		if !ok || !ok2 { // 觸點 ID 中途換了：從這裡重新算
			s, l = p, p
			e.twoStart[p.ID] = p
		}
		disp[i] = [2]float64{p.X - s.X, p.Y - s.Y}
		sx += p.X - l.X
		sy += p.Y - l.Y
		e.twoLast[p.ID] = p
	}
	l0, l1 := math.Hypot(disp[0][0], disp[0][1]), math.Hypot(disp[1][0], disp[1][1])
	if l0 > Slop || l1 > Slop {
		e.twoMoved = true
	}
	if !e.twoScroll {
		if l0 > Slop && l1 > Slop && disp[0][0]*disp[1][0]+disp[0][1]*disp[1][1] > 0 {
			e.twoScroll = true
		}
		return out
	}
	e.accX += sx / 2
	e.accY += sy / 2
	step := e.p.TwoFingerStepPx
	wy := math.Trunc(e.accY / step)
	e.accY -= wy * step
	wx := math.Trunc(e.accX / step)
	e.accX -= wx * step
	wheel, pan := int(-wy), int(wx)
	if e.p.ScrollInvert {
		wheel, pan = -wheel, -pan
	}
	if wheel != 0 || pan != 0 {
		out = append(out, Event{Kind: Scroll, Wheel: wheel, Pan: pan})
	}
	return out
}

func (e *Engine) allUp(t time.Duration, out []Event) []Event {
	switch e.ph {
	case pUndecided:
		if t-e.t0 < TapMax {
			if e.second {
				e.pendingTap = false
				out = click(click(out, Left), Left)
			} else {
				e.pendingTap, e.tapUpAt = true, t
			}
		} else {
			out = e.flushTap(out) // 長按不動不算輕點，但之前待定的那次輕點照樣送
		}
	case pDragging:
		out = append(out, Event{Kind: ButtonUp, Button: Left})
	case pTwo, pWaitAllUp:
		if e.two && !e.twoMoved && t-e.twoT0 <= TwoTapWindow {
			out = click(out, Right)
		}
	}
	e.ph, e.second, e.two = pIdle, false, false
	return out
}
