package core

import (
	"math"

	"e1d/internal/state"
)

// OnBTConn：藍牙連線狀態改變（設計文件 §5.6）。
func (c *Core) OnBTConn(st, host string) {
	c.mu.Lock()
	was := c.btConnected
	c.btConnected = st == "connected"
	c.regateLocked()
	if was && !c.btConnected { // 只在 connected → 非 connected 時結束，debug 會話不會被 none→paired 之類的更新誤結束
		c.endSessionLocked("藍牙斷線")
	}
	c.mu.Unlock()
	c.d.Store.Update(func(s *state.State) { s.Conn.BT, s.Conn.BTHost = st, host })
	if was && st != "connected" {
		c.d.Store.Toast("蓝牙已断开", false, state.ToastDefault)
	}
	c.d.Logf("bt: %s %s", st, host)
}

// OnBTPair：有配對請求（req 非 nil）或請求結束（req 為 nil）（設計文件 §5.4）。
func (c *Core) OnBTPair(req PairRequest, host, code string) {
	c.mu.Lock()
	c.pair = req
	c.mu.Unlock()
	c.d.Store.Update(func(s *state.State) {
		if req == nil {
			s.Pair = nil
		} else {
			s.Pair = &state.Pair{Kind: "bt", Host: host, Code: code}
		}
	})
}

// OnBTPaired：配對成功，發出「已连接」，顯示 0.8 秒（設計文件 §5.4）。
func (c *Core) OnBTPaired(host string) {
	c.d.Store.Toast("已连接", false, state.ToastConnected)
}

// OnRecError：arecord 意外結束，錄音器已經保存了錄好的部分（設計文件 §7.1）。
func (c *Core) OnRecError(file string, err error) {
	c.d.Logf("rec: 擷取中斷，已保存 %s：%v", file, err)
	c.d.Store.Toast("录音出错，已保存", false, state.ToastDefault)
	c.refreshFree()
	c.SyncAudio()
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// SyncAudio 把錄音器和播放器的狀態抄進 state；值沒變就不會加版本號。不拿 Core.mu。
func (c *Core) SyncAudio() {
	rs, el, marks := c.d.Rec.Status()
	ps := c.d.Player.Status()
	c.d.Store.Update(func(s *state.State) {
		s.Rec.State, s.Rec.Elapsed, s.Rec.Marks = rs, round1(el), marks
		if ps.File == "" {
			s.Player = nil
			return
		}
		s.Player = &state.Player{File: ps.File, State: ps.State, Pos: round1(ps.Pos), Dur: round1(ps.Dur), Marks: ps.Marks}
	})
}
