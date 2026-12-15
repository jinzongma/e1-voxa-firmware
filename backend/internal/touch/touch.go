// Package touch 把觸控螢幕的 MT 協定 B 事件組成觸控幀（設計文件 §6.2）。
package touch

import (
	"e1d/internal/evdev"
	"e1d/internal/gesture"
)

const (
	absMtSlot       = 0x2f
	absMtX          = 0x35
	absMtY          = 0x36
	absMtTrackingID = 0x39
	maxSlots        = 10
)

type slot struct {
	id     int
	x, y   float64
	active bool
}

// Parser 追蹤每個 slot 的觸點；零值可直接使用。
type Parser struct {
	cur int
	s   [maxSlots]slot
}

// Feed 處理一個事件；遇到 SYN_REPORT 回傳一幀（座標直接是像素，範圍 0–320；T 由呼叫者填）。
func (p *Parser) Feed(ev evdev.Event) (gesture.Frame, bool) {
	switch ev.Type {
	case evdev.EvAbs:
		switch ev.Code {
		case absMtSlot:
			if ev.Value >= 0 && ev.Value < maxSlots {
				p.cur = int(ev.Value)
			}
		case absMtTrackingID:
			if ev.Value < 0 {
				p.s[p.cur].active = false
			} else {
				p.s[p.cur].id, p.s[p.cur].active = int(ev.Value), true
			}
		case absMtX:
			p.s[p.cur].x = float64(ev.Value)
		case absMtY:
			p.s[p.cur].y = float64(ev.Value)
		}
	case evdev.EvSyn:
		if ev.Code == evdev.SynReport {
			var f gesture.Frame
			for _, s := range p.s {
				if s.active {
					f.Points = append(f.Points, gesture.Point{ID: s.id, X: s.x, Y: s.y})
				}
			}
			return f, true
		}
	}
	return gesture.Frame{}, false
}
