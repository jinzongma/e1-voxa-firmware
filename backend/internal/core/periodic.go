package core

import (
	"context"
	"time"

	"e1d/internal/audio"
	"e1d/internal/state"
)

// Run 跑所有定時工作，直到 ctx 結束（設計文件 §7.4、§9）。
func (c *Core) Run(ctx context.Context) {
	c.pollBattery()
	c.refreshFree()
	c.d.HW.SyncRTC(c.d.Now())
	tTouch := time.NewTicker(10 * time.Millisecond)
	tAudio := time.NewTicker(100 * time.Millisecond)
	tStorage := time.NewTicker(5 * time.Second)
	tPoll := time.NewTicker(30 * time.Second)
	tFree := time.NewTicker(time.Minute)
	tRTC := time.NewTicker(time.Hour)
	tVoxa := time.NewTicker(500 * time.Millisecond)
	defer func() {
		for _, t := range []*time.Ticker{tTouch, tAudio, tStorage, tPoll, tFree, tRTC, tVoxa} {
			t.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tTouch.C:
			c.touchTick()
		case <-tAudio.C:
			c.SyncAudio()
		case <-tStorage.C:
			c.checkStorage()
		case <-tPoll.C:
			c.pollBattery()
		case <-tFree.C:
			c.refreshFree()
		case <-tRTC.C:
			c.d.HW.SyncRTC(c.d.Now())
		case <-tVoxa.C:
			c.voxaTick()
		}
	}
}

// pollBattery：更新電量；從 ≥10% 降到 <10% 提示一次，<3% 且在錄音就停止並保存（設計文件 §7.1）。
func (c *Core) pollBattery() {
	pct, charging, err := c.d.HW.Battery()
	if err != nil {
		return
	}
	c.d.Store.Update(func(s *state.State) { s.Battery = state.Battery{Pct: pct, Charging: charging} })
	if c.d.OnBattery != nil {
		c.d.OnBattery(pct)
	}
	c.mu.Lock()
	prev := c.prevPct
	c.prevPct = pct
	c.mu.Unlock()
	if st, _, _ := c.d.Rec.Status(); pct < 3 && st != "idle" {
		c.stopRec("电量低，录音已保存", true)
		return
	}
	if prev >= 10 && pct < 10 {
		c.d.Store.Toast("电量低", true, state.ToastDefault)
	}
}

// checkStorage：錄音中每 5 秒檢查剩餘空間（設計文件 §7.1）。
func (c *Core) checkStorage() {
	if st, _, _ := c.d.Rec.Status(); st == "idle" {
		return
	}
	free, err := c.d.Lib.Free()
	if err != nil {
		return
	}
	perSec := uint64(c.rate * 2)
	if free < perSec*30 {
		c.stopRec("存储已满，录音已保存", true)
		return
	}
	if free < perSec*3600 {
		c.mu.Lock()
		warned := c.storageWarned
		c.storageWarned = true
		c.mu.Unlock()
		if !warned {
			c.d.Store.Toast("存储快满了", true, state.ToastDefault)
		}
	}
}

func (c *Core) refreshFree() {
	free, err := c.d.Lib.Free()
	if err != nil {
		return
	}
	h := audio.FreeHours(free, c.rate)
	c.d.Store.Update(func(s *state.State) { s.Rec.FreeHours = h })
}

func (c *Core) stopRec(toast string, urgent bool) {
	if file, ok := c.d.Rec.Stop(); ok {
		c.d.Logf("rec: 自動停止並保存 %s（%s）", file, toast)
		c.d.Store.Toast(toast, urgent, state.ToastDefault)
		c.refreshFree()
		c.SyncAudio()
	}
}

// Shutdown 在 e1d 結束前呼叫：保存錄音、停止播放、放開所有鍵。
func (c *Core) Shutdown() {
	c.mu.Lock()
	c.endSessionLocked("e1d 結束")
	c.mu.Unlock()
	if file, ok := c.d.Rec.Stop(); ok {
		c.d.Logf("rec: 結束前保存 %s", file)
	}
	c.d.Player.Pause()
	c.d.HID.ReleaseAll()
}
