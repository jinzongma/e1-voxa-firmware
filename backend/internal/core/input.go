package core

import (
	"math"
	"time"

	"e1d/internal/gesture"
	"e1d/internal/hid"
	"e1d/internal/keys"
)

// gateLocked：設計文件 §6.1 的前三個條件（第四個「喚醒的那一下」在各輸入函式裡處理）。
func (c *Core) gateLocked() bool { return c.mode == "external" && c.btConnected && !c.overlay }

// regateLocked 在條件改變時收尾：關閉時重置手勢、放開所有鍵；打開時如果還有手指按著，要等全部抬起。
func (c *Core) regateLocked() bool {
	open := c.gateLocked()
	if !open && c.wasOpen {
		c.eng.Reset()
		c.d.HID.ReleaseAll()
		c.releaseVoxaKeysLocked()
	}
	if open && !c.wasOpen {
		c.eng.Reset()
		c.blockTouch = c.fingers > 0
	}
	c.wasOpen = open
	return open
}

// OnTouch 收一幀觸控；f.T 必須用 Clock() 的時間基準。
func (c *Core) OnTouch(f gesture.Frame) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(f.Points)
	if dt := f.T - c.lastFrame; n > 0 && c.fingers > 0 && dt > 0 && dt < 100*time.Millisecond {
		if c.frameDT == 0 {
			c.frameDT = dt.Seconds()
		}
		c.frameDT += 0.1 * (dt.Seconds() - c.frameDT)
	}
	c.lastFrame = f.T
	if c.fingers == 0 && n > 0 && c.brightness == 0 {
		c.swallowTouch = true // 喚醒的那一下：到所有手指抬起為止都不送
	}
	c.fingers = n
	open := c.regateLocked()
	if !open || c.blockTouch || c.swallowTouch {
		if n == 0 {
			c.blockTouch, c.swallowTouch = false, false
		}
		return
	}
	if evs := c.eng.Feed(f); len(evs) > 0 {
		c.emitLocked(evs)
		c.d.HID.Flush() // 每幀立刻送出：輸出跟著觸控面板的節奏，不和 15ms 定時器互相錯拍
	}
}

// touchTick 每 10ms 呼叫一次，處理手勢的計時（待定輕點、頂部觀望）。
func (c *Core) touchTick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gateLocked() && c.wasOpen && !c.blockTouch && !c.swallowTouch {
		c.emitLocked(c.eng.Tick(c.Clock()))
	}
}

// OnKey：左右鍵直通（設計文件 §6.4）。螢幕熄滅時的那一下按下和對應的放開都不送。
func (c *Core) OnKey(e keys.Edge) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := int(e.Which)
	if e.Down && c.brightness == 0 {
		c.swallowKey[i] = true
		return
	}
	if !e.Down && c.swallowKey[i] {
		c.swallowKey[i] = false
		return
	}
	open := c.regateLocked()
	if e.Which == keys.VolUp || e.Which == keys.VolDown {
		c.onVolumeKeyLocked(e, open)
		return
	}
	if !open {
		return
	}
	if e.Down {
		c.keyTo[i] = routeHID
		if c.sess.Active {
			c.keyTo[i] = routeVoxa // 會話有效時左右鍵交給 Voxa（E1 接入 Voxa 設計 §6.1）
		}
	}
	to := c.keyTo[i]
	if !e.Down {
		c.keyTo[i] = routeNone
		if to == routeNone {
			to = routeHID // 第一期的行為：沒記到按下的放開也送 HID（放開沒按著的鍵不會怎樣）
		}
	}
	switch to {
	case routeVoxa:
		if c.sess.Active {
			c.sendVoxaKeyLocked(e.Which, e.Down)
		}
	case routeHID:
		act := c.left
		if e.Which == keys.Right {
			act = c.right
		}
		c.sendHIDLocked(act, e.Down)
	}
}

// volumeStep 是每按一下音量鍵調整的幅度（E1 喇叭音量 0–1 的 10%）。
const volumeStep = 0.1

// onVolumeKeyLocked 處理音量加／減：外接模式、藍牙連著、有 Voxa 會話時像左右鍵一樣
// 把按下和放開送給 Voxa；其他情況按下時調整 E1 喇叭音量，放開不做事（長按不連發）。
// 音量鍵沒有 HID 動作，放開時沒記到路線就什麼都不送。
func (c *Core) onVolumeKeyLocked(e keys.Edge, open bool) {
	i := int(e.Which)
	if e.Down {
		if open && c.sess.Active {
			c.keyTo[i] = routeVoxa
			c.sendVoxaKeyLocked(e.Which, true)
			return
		}
		c.keyTo[i] = routeNone
		step := volumeStep
		if e.Which == keys.VolDown {
			step = -volumeStep
		}
		v := math.Round((c.volume+step)*100) / 100 // 取到小數 2 位，避免浮點誤差累積
		v = math.Max(0, math.Min(1, v))
		if v != c.volume { // 已在 0 或 1 就不必重寫設定、也不更新狀態
			c.setVolumeLocked(v)
		}
		return
	}
	to := c.keyTo[i]
	c.keyTo[i] = routeNone
	if to == routeVoxa && c.sess.Active {
		c.sendVoxaKeyLocked(e.Which, false)
	}
}

func (c *Core) emitLocked(evs []gesture.Event) {
	for _, e := range evs {
		switch e.Kind {
		case gesture.Move:
			c.d.HID.Move(e.DX, e.DY)
		case gesture.Scroll:
			c.d.HID.Scroll(e.Wheel, e.Pan)
		case gesture.ButtonDown, gesture.ButtonUp:
			b := hid.BtnLeft
			if e.Button == gesture.Right {
				b = hid.BtnRight
			}
			c.d.HID.Button(b, e.Kind == gesture.ButtonDown)
		}
	}
}
