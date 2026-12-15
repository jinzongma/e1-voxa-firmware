package hid

import (
	"context"
	"sync"
	"time"
)

// Sender 把一個報告送出去（藍牙層實作；沒連上時回傳錯誤，Out 直接忽略）。
type Sender interface {
	Send(report int, data []byte) error
}

// Out 累積指針移動和捲動，定時送出；按鍵改變則立刻送（設計文件 §5.5「送出節奏」）。
type Out struct {
	mu                 sync.Mutex
	s                  Sender
	buttons            uint8
	dx, dy, wheel, pan int
	held               []Key
}

func NewOut(s Sender) *Out { return &Out{s: s} }

func (o *Out) send(id int, data []byte) {
	if o.s != nil {
		o.s.Send(id, data)
	}
}

func (o *Out) Move(dx, dy int) {
	o.mu.Lock()
	o.dx += dx
	o.dy += dy
	o.mu.Unlock()
}

func (o *Out) Scroll(wheel, pan int) {
	o.mu.Lock()
	o.wheel += wheel
	o.pan += pan
	o.mu.Unlock()
}

func (o *Out) Flush() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.flushLocked()
}

func clampInt(v, lim int) int {
	if v > lim {
		return lim
	}
	if v < -lim {
		return -lim
	}
	return v
}

// flushLocked 送出一個累積報告；超出 int16／int8 範圍的部分留到下一次。
func (o *Out) flushLocked() {
	if o.dx == 0 && o.dy == 0 && o.wheel == 0 && o.pan == 0 {
		return
	}
	x, y := clampInt(o.dx, 32767), clampInt(o.dy, 32767)
	w, p := clampInt(o.wheel, 127), clampInt(o.pan, 127)
	o.dx, o.dy, o.wheel, o.pan = o.dx-x, o.dy-y, o.wheel-w, o.pan-p
	o.send(ReportMouse, MouseReport(o.buttons, int16(x), int16(y), int8(w), int8(p)))
}

// Button：先送出累積中的移動，再送按鍵狀態；狀態沒變就不送。
func (o *Out) Button(b Button, down bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.flushLocked()
	nb := o.buttons
	if down {
		nb |= uint8(b)
	} else {
		nb &^= uint8(b)
	}
	if nb == o.buttons {
		return
	}
	o.buttons = nb
	o.send(ReportMouse, MouseReport(o.buttons, 0, 0, 0, 0))
}

func (o *Out) Key(k Key, down bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if down {
		o.held = append(o.held, k)
	} else {
		for i, h := range o.held {
			if h == k {
				o.held = append(o.held[:i], o.held[i+1:]...)
				break
			}
		}
	}
	o.sendKeysLocked(k.FnBit != 0, k.Usage != 0 || k.Mods != 0)
}

func (o *Out) sendKeysLocked(fn, kb bool) {
	var mods, bits uint8
	var codes []uint8
	for _, h := range o.held {
		mods |= h.Mods
		bits |= h.FnBit
		if h.Usage != 0 && len(codes) < 6 {
			codes = append(codes, h.Usage)
		}
	}
	if fn {
		o.send(ReportFn, FnReport(bits))
	}
	if kb {
		o.send(ReportKeyboard, KeyboardReport(mods, codes))
	}
}

// ReleaseAll 放開所有按著的滑鼠鍵和鍵盤鍵，並丟掉累積中的移動（設計文件 §11「不卡鍵」）。
func (o *Out) ReleaseAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.dx, o.dy, o.wheel, o.pan = 0, 0, 0, 0
	if o.buttons != 0 {
		o.buttons = 0
		o.send(ReportMouse, MouseReport(0, 0, 0, 0, 0))
	}
	var fn, kb bool
	for _, h := range o.held {
		fn = fn || h.FnBit != 0
		kb = kb || h.Usage != 0 || h.Mods != 0
	}
	o.held = nil
	o.sendKeysLocked(fn, kb)
}

// Run 每 every 呼叫一次 Flush，直到 ctx 結束（正式用 15ms）。
func (o *Out) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			o.Flush()
		}
	}
}
