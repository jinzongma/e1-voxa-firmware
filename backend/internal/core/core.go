// Package core 是後台的控制中心：處理 /action、把觸控和按鍵送去藍牙、定時更新狀態（設計文件第 6–9 章）。
// 它只透過介面使用硬體，所以全部邏輯都能在 Mac 上用假物件測試。
package core

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"e1d/internal/api"
	"e1d/internal/audio"
	"e1d/internal/config"
	"e1d/internal/gesture"
	"e1d/internal/hid"
	"e1d/internal/keys"
	"e1d/internal/state"
	"e1d/internal/tiles"
	"e1d/internal/voxa"
	"e1d/internal/wifi"
)

type HW interface {
	SetBrightness(v int) error
	Vibrate(ms int) error
	Battery() (pct int, charging bool, err error)
	SyncRTC(now time.Time) bool
}

type Recorder interface {
	Start(now time.Time) error
	Pause() bool
	Resume() bool
	Mark() bool
	Stop() (string, bool)
	Status() (string, float64, int)
}

type Player interface {
	Open(t audio.Track) error
	Play() error
	Pause()
	Seek(pos float64)
	PrevMark()
	SetVolume(v float64)
	Status() audio.PlayerStatus
}

type Library interface {
	List() []audio.Item
	Open(file string) (audio.Track, error)
	Free() (uint64, error)
}

type HIDOut interface {
	Move(dx, dy int)
	Scroll(wheel, pan int)
	Button(b hid.Button, down bool)
	Key(k hid.Key, down bool)
	ReleaseAll()
	Flush() // 立刻送出累積的移動和捲動
}

type PairRequest interface {
	Accept()
	Reject()
}

type Deps struct {
	Store        *state.Store
	Cfg          config.Config
	HW           HW
	Rec          Recorder
	Player       Player
	Lib          Library
	HID          HIDOut
	SaveSettings func(config.Settings)
	Power        func(cmd string) // "poweroff" 或 "reboot"
	OnBattery    func(pct int)
	Now          func() time.Time
	Logf         func(format string, args ...any)

	Stream     Streamer
	Wifi       Wifi
	Voxa       VoxaLink
	SaveConfig func(config.Config) error // 寫回 config.json（E1 接入 Voxa 設計 §7.1）
	NewKey     func() []byte             // 新會話的金鑰；nil 用 crypto/rand
	Version    string                    // info 特徵的 fw
	Tiles      tiles.Tiles               // 開機時讀到的捷徑頁名字（螢幕捷徑頁設計 §6.2）
	SaveTiles  func(tiles.Tiles) error   // 寫回 tiles.json
}

const (
	hapticMs     = 40   // haptic.tick 的震動長度（設計文件 §9）
	normalBright = 165  // 開機時假設螢幕是正常亮度；介面啟動時會再送一次 screen.brightness
	debugHoldMs  = 2000 // debug.key 預設按住的時間（設計文件 §5.7）
)

type Core struct {
	d     Deps
	start time.Time
	rate  int

	mu            sync.Mutex
	mode          string
	volume        float64
	btConnected   bool
	overlay       bool
	brightness    int
	fingers       int
	blockTouch    bool // 條件剛恢復時手指還按著：等全部抬起
	swallowTouch  bool // 喚醒螢幕的那次觸控
	swallowKey    [keys.NumWhich]bool
	wasOpen       bool
	eng           *gesture.Engine
	left, right   keys.Action
	pair          PairRequest
	prevPct       int
	storageWarned bool
	lastFrame     time.Duration // 上一個觸控幀的時間
	frameDT       float64       // 觸控幀間隔的平均（秒），debug.pointer 回報取樣頻率用
	sess          voxa.Session
	keySeq        uint32               // 這次會話裡的按鍵流水號
	keyTo         [keys.NumWhich]route // 每個鍵這次按下送去哪裡，放開送同一個地方
	micState      string               // off、on、ptt（由 Voxa 的 mic 指令決定）
	wifiSt        wifi.Status
	debugAt       time.Time   // 最近一次 debug.* 動作
	saveMu        sync.Mutex  // 序列化 config 存檔；在 Core.mu 之外拿
	tiles         tiles.Tiles // 捷徑頁的名字（螢幕捷徑頁設計 §6.2）
}

// InitialState 是開機時的狀態（設計文件 §8.1、§8.2）：版本號從目前的 Unix 秒數開始。
func InitialState(cfg config.Config, s config.Settings, now time.Time) state.State {
	return state.State{
		V: now.Unix(), Mode: s.Mode,
		Mic: state.Mic{State: "off"}, Rec: state.Rec{State: "idle"},
		Conn:   state.Conn{BT: "none", App: "none"},
		Volume: s.Volume,
		Keys:   state.Keys{Left: cfg.Keys.Left.Label, Right: cfg.Keys.Right.Label},
	}
}

func New(d Deps, s config.Settings) *Core {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	if d.NewKey == nil {
		d.NewKey = randomKey
	}
	c := &Core{
		d: d, start: time.Now(), rate: d.Cfg.RecRate,
		mode: s.Mode, micState: "off", volume: s.Volume, brightness: normalBright, prevPct: -1,
		eng: gesture.New(gesture.Params{
			PointerSpeed: d.Cfg.PointerSpeed, TwoFingerStepPx: d.Cfg.TwoFingerStepPx,
			ScrollInvert: d.Cfg.ScrollInvert, RingInvert: d.Cfg.RingInvert,
			AccelMin: d.Cfg.AccelMin, AccelMax: d.Cfg.AccelMax,
			VelSmooth: time.Duration(d.Cfg.VelSmoothMs) * time.Millisecond,
		}),
	}
	var errs []error
	c.left, c.right, errs = keys.ResolveAll(d.Cfg.Keys)
	for _, e := range errs {
		d.Logf("config: %v，改用預設值", e)
	}
	if d.Tiles.Validate() != "" {
		d.Tiles = tiles.Empty()
	}
	c.tiles = d.Tiles.Clone()
	if d.Store != nil {
		d.Store.Update(func(s *state.State) { s.Tiles = c.tiles.Clone() })
	}
	d.Player.SetVolume(s.Volume)
	return c
}

// Clock 是觸控幀和手勢計時共用的時間基準。
func (c *Core) Clock() time.Duration { return time.Since(c.start) }

// Do 處理一個 /action（設計文件 §8.4）。每個操作連同參數記一行日誌（§11）。
func (c *Core) Do(name string, a api.Args) api.Reply {
	if b, err := json.Marshal(a); err == nil {
		c.d.Logf("action: %s", b)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.HasPrefix(name, "debug.") {
		c.debugAt = c.d.Now() // 除錯會話靠它判斷閒置
	}
	switch name {
	case "setMode":
		return c.setMode(a)
	case "setVolume":
		v, ok := a.Float("value")
		if !ok {
			return api.Fail("bad request")
		}
		c.setVolumeLocked(v)
	case "rec.start":
		if st, _, _ := c.d.Rec.Status(); st == "idle" {
			c.d.Player.Pause()
			if err := c.d.Rec.Start(c.d.Now()); err != nil {
				c.d.Logf("rec: 開始錄音失敗：%v", err)
				return api.Fail("start failed")
			}
			c.storageWarned = false
			c.d.Logf("rec: 開始錄音")
		}
	case "rec.pause":
		c.d.Rec.Pause()
	case "rec.resume":
		c.d.Rec.Resume()
	case "rec.mark":
		c.d.Rec.Mark()
	case "rec.stop":
		if file, ok := c.d.Rec.Stop(); ok {
			c.d.Logf("rec: 已保存 %s", file)
			c.d.Store.Toast("已保存", false, state.ToastDefault)
			c.refreshFree()
		}
	case "list":
		return api.Reply{"ok": true, "items": c.d.Lib.List()}
	case "player.open":
		file, ok := a.String("file")
		if !ok {
			return api.Fail("bad request")
		}
		tr, err := c.d.Lib.Open(file)
		if errors.Is(err, audio.ErrNoSuchFile) {
			return api.Fail("no such file")
		}
		if err != nil {
			return api.Fail("unsupported")
		}
		if err := c.d.Player.Open(tr); err != nil {
			c.d.Logf("player: %v", err)
		}
	case "player.play":
		if err := c.d.Player.Play(); err != nil {
			c.d.Logf("player: %v", err)
		}
	case "player.pause":
		c.d.Player.Pause()
	case "player.seek":
		pos, ok := a.Float("pos")
		if !ok {
			return api.Fail("bad request")
		}
		c.d.Player.Seek(pos)
	case "player.prevMark":
		c.d.Player.PrevMark()
	case "pair.accept":
		if c.pair != nil {
			c.pair.Accept()
		}
	case "pair.reject":
		if c.pair != nil {
			c.pair.Reject()
		}
	case "power.off", "power.reboot":
		cmd := "poweroff"
		if name == "power.reboot" {
			cmd = "reboot"
		}
		if file, ok := c.d.Rec.Stop(); ok {
			c.d.Logf("rec: 關機前保存 %s", file)
			c.d.Store.Toast("已保存", false, state.ToastDefault)
		}
		c.d.HID.ReleaseAll()
		c.d.Logf("power: %s", cmd)
		go c.d.Power(cmd)
	case "ui.overlay":
		open, ok := a.Bool("open")
		if !ok {
			return api.Fail("bad request")
		}
		c.overlay = open
		c.regateLocked()
		return api.OK()
	case "screen.brightness":
		v, ok := a.Float("value")
		if !ok {
			return api.Fail("bad request")
		}
		c.brightness = int(math.Max(0, math.Min(255, math.Round(v))))
		if err := c.d.HW.SetBrightness(c.brightness); err != nil {
			c.d.Logf("hw: 背光：%v", err)
		}
		return api.OK()
	case "haptic.tick":
		c.d.HW.Vibrate(hapticMs)
		return api.OK()
	case "tile.run":
		return c.tileRunLocked(a)
	case "debug.key":
		return c.debugKey(a)
	case "debug.pointer":
		return c.debugPointer(a)
	case "debug.voxaSession":
		return c.debugVoxaSession(a)
	case "debug.voxaMic":
		return c.debugVoxaMic(a)
	default:
		return api.Fail("unknown action")
	}
	c.SyncAudio()
	return api.OK()
}

func (c *Core) setMode(a api.Args) api.Reply {
	m, _ := a.String("mode")
	if m != "external" && m != "recorder" {
		return api.Fail("bad mode")
	}
	if st, _, _ := c.d.Rec.Status(); st != "idle" {
		return api.Fail("recording")
	}
	if m == c.mode {
		return api.OK()
	}
	c.mode = m
	if m == "external" {
		c.d.Player.Pause()
	}
	c.regateLocked() // 外接 → 錄音筆時會送出「全部放開」並重置手勢
	if m == "recorder" {
		if c.micState != "off" {
			c.d.Stream.MicOff(0) // 推流那邊也要知道麥關了，不然擷取中斷再回來會偷偷開一句
		}
		c.micState = "off" // 錄音筆模式要用麥克風：推流停止（設計 §9）
	}
	c.syncCaptureLocked()
	if c.sess.Active {
		c.notifyLocked(voxa.Simple("info"))
	}
	c.d.Store.Update(func(s *state.State) {
		s.Mode = m
		s.Mic = state.Mic{State: "off"}
	})
	c.SyncAudio()
	c.save()
	c.d.Logf("mode: %s", m)
	return api.OK()
}

// debugKey：Fn 實驗用，按下 usage，holdMs 毫秒後放開（設計文件 §5.7）。
func (c *Core) debugKey(a api.Args) api.Reply {
	if !c.btConnected {
		return api.Fail("not connected")
	}
	usage, _ := a.String("usage")
	k, err := hid.ParseKey(usage, nil)
	if err != nil {
		return api.Fail("bad usage")
	}
	hold := debugHoldMs
	if v, ok := a.Float("holdMs"); ok && v > 0 {
		hold = int(v)
	}
	c.d.HID.Key(k, true)
	time.AfterFunc(time.Duration(hold)*time.Millisecond, func() { c.d.HID.Key(k, false) })
	return api.OK()
}

// debugPointer 即時調整指針參數（不寫進設定檔），回傳目前的值和觸控面板的取樣頻率。
// 參數：speed（整體係數）、accelMin／accelMax（慢速／快速倍率）、smoothMs（速度平滑時間常數）。
func (c *Core) debugPointer(a api.Args) api.Reply {
	p := c.eng.Params()
	if v, ok := a.Float("speed"); ok {
		p.PointerSpeed = v
	}
	if v, ok := a.Float("accelMin"); ok {
		p.AccelMin = v
	}
	if v, ok := a.Float("accelMax"); ok {
		p.AccelMax = v
	}
	if v, ok := a.Float("smoothMs"); ok {
		p.VelSmooth = time.Duration(v * float64(time.Millisecond))
	}
	if p.PointerSpeed <= 0 || p.PointerSpeed > 10 || p.AccelMin <= 0 || p.AccelMin > 20 ||
		p.AccelMax < p.AccelMin || p.AccelMax > 30 || p.VelSmooth < 0 || p.VelSmooth > 500*time.Millisecond {
		return api.Fail("bad request")
	}
	c.eng.SetParams(p)
	hz := 0.0
	if c.frameDT > 0 {
		hz = math.Round(1 / c.frameDT)
	}
	return api.Reply{"ok": true, "speed": p.PointerSpeed, "accelMin": p.AccelMin, "accelMax": p.AccelMax,
		"smoothMs": float64(p.VelSmooth) / float64(time.Millisecond), "touchHz": hz}
}

// setVolumeLocked 設定 E1 喇叭音量（夾在 0–1），更新播放器、狀態並存設定；
// /action setVolume 和實體音量鍵共用這一條路。
func (c *Core) setVolumeLocked(v float64) {
	c.volume = math.Max(0, math.Min(1, v))
	c.d.Player.SetVolume(c.volume)
	vol := c.volume
	c.d.Store.Update(func(s *state.State) { s.Volume = vol })
	c.save()
}

func (c *Core) save() {
	if c.d.SaveSettings != nil {
		c.d.SaveSettings(config.Settings{Mode: c.mode, Volume: c.volume})
	}
}
