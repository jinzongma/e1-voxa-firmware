package core

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"time"

	"e1d/internal/api"
	"e1d/internal/config"
	"e1d/internal/keys"
	"e1d/internal/logx"
	"e1d/internal/state"
	"e1d/internal/stream"
	"e1d/internal/voxa"
	"e1d/internal/wifi"
)

// Streamer 是 Wi-Fi 推流（stream.Streamer）。
type Streamer interface {
	SetSession(key []byte)
	SetCapture(on bool)
	SetConfig(c stream.Config)
	KeyDown() // 錄音鍵（右鍵）按下並送給了 Voxa：立刻開麥克風
	KeyUp()   // 錄音鍵放開：寬限 1 秒後沒開麥就關麥克風
	MarkKey(seq uint32)
	MicOn(seq uint32, hasSeq bool)
	MicOff(tailMs int)
}

// Wifi 是 Wi-Fi 管理（wifi.Manager）。Scan、Join、Forget 要好幾秒，core 在背景 goroutine 呼叫。
type Wifi interface {
	Status() wifi.Status
	Saved() []wifi.Saved
	LastScan() []wifi.AP
	Scan() error
	Join(ssid []byte, psk string, hidden bool) error
	Forget(ssid []byte) error
}

// VoxaLink 是藍牙「E1 Voxa」服務的 events 特徵（bt.Service）。
type VoxaLink interface {
	NotifyVoxa(b []byte) error
}

// AudioPort 是推流的 TCP 埠（E1 接入 Voxa 設計 §8.1）。
const AudioPort = 7710

const (
	defaultTailMs = 150
	maxTailMs     = 1000
)

var errNoSession = errors.New("voxa: 沒有會話，要先 hello")

type route uint8

const (
	routeNone route = iota
	routeHID
	routeVoxa
)

func randomKey() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
}

// StreamConfig 是設定檔裡推流要用的值。
func StreamConfig(n config.Config) stream.Config {
	return stream.Config{Rate: n.StreamRate, Channel: n.MicChannel, Gain: n.MicGain, HighpassHz: n.HighpassHz}
}

// OnVoxaCmd 處理 cmd 特徵的一次寫入（設計 §5.2）。回傳錯誤時這次寫入失敗。
func (c *Core) OnVoxaCmd(b []byte) error {
	cmd, err := voxa.ParseCmd(b)
	if err != nil {
		c.d.Logf("voxa: %v", err)
		return err
	}
	if cmd.Do == "tiles" { // 存檔在鎖外做（螢幕捷徑頁設計 §5.1）
		return c.applyTiles(cmd)
	}
	var patch *config.Patch
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		patch, err = c.voxaCmdLocked(cmd)
	}()
	if patch != nil { // 存檔會等磁碟，不能在 Core.mu 裡做（觸控和按鍵要用同一把鎖）
		c.applyConfig(cmd.ID, *patch)
	}
	return err
}

// voxaCmdLocked 處理 cmd 的內容；config 指令回傳要套用的 patch，由呼叫者在鎖外處理。
func (c *Core) voxaCmdLocked(cmd voxa.Cmd) (*config.Patch, error) {
	if cmd.Do != "ping" {
		c.d.Logf("voxa: %s id=%d", cmd.Do, cmd.ID) // 不記參數：wifi.join 帶著 psk
	}
	if cmd.Do == "hello" {
		c.startSessionLocked(cmd.Host, false)
		c.notifyLocked(voxa.Ack(cmd.ID, "", ""))
		return nil, nil
	}
	if !c.sess.Active {
		return nil, errNoSession
	}
	switch cmd.Do {
	case "ping":
		c.sess.Ping(c.d.Now())
	case "bye":
		c.endSessionLocked("Voxa 送了 bye")
	case "mic":
		c.micLocked(cmd.State, cmd.From, cmd.TailMs)
	case "config":
		return cmd.Config, nil
	case "wifi.scan":
		c.goWifi(cmd, c.d.Wifi.Scan)
	case "wifi.join":
		ssid, psk, hidden := cmd.SSIDBytes(), cmd.PSK, cmd.Hidden
		c.goWifi(cmd, func() error { return c.d.Wifi.Join(ssid, psk, hidden) })
	case "wifi.forget":
		ssid := cmd.SSIDBytes()
		c.goWifi(cmd, func() error { return c.d.Wifi.Forget(ssid) })
	}
	return nil, nil
}

// goWifi 用 logx.Go 在背景跑一次性的 Wi-Fi 操作。logx.Go 在 panic 後會重跑，所以用 ran 擋住：
// panic 只記日誌，不會再加入或刪除一次網路。
func (c *Core) goWifi(cmd voxa.Cmd, job func() error) {
	ran := false
	logx.Go("voxa."+cmd.Do, func() {
		if ran {
			return
		}
		ran = true
		c.wifiJob(cmd.ID, job)
	})
}

// wifiJob 在背景跑一個 Wi-Fi 操作，做完回 ack，並通知 wifi 特徵更新了。
func (c *Core) wifiJob(id int64, job func() error) {
	code := ""
	err := job()
	if err != nil {
		code = wifi.Code(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil { // 錯誤字串裡的 psk 已經被 wifi 遮掉
		c.d.Logf("voxa: wifi 操作失敗（%s）：%v", code, err)
	}
	if !c.sess.Active {
		return
	}
	c.notifyLocked(voxa.Ack(id, code, ""))
	c.notifyLocked(voxa.Simple("wifi"))
}

// OnVoxaSubscribe：Voxa 訂閱或取消訂閱 events；取消訂閱就結束會話（設計 §5.5）。
func (c *Core) OnVoxaSubscribe(on bool) {
	if on {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endSessionLocked("Voxa 取消訂閱")
}

func (c *Core) startSessionLocked(host string, debug bool) {
	if c.sess.Active {
		c.endSessionLocked("新的 hello")
	}
	key := c.d.NewKey()
	c.sess.Start(host, key, c.d.Now(), debug)
	c.keySeq = 0
	c.d.Stream.SetSession(key)
	c.syncCaptureLocked()
	labels := c.labelsLocked()
	c.d.Store.Update(func(s *state.State) { s.Conn.App, s.Conn.AppHost, s.Keys = "connected", host, labels })
	c.notifyLocked(voxa.Simple("info"))
	c.d.Logf("voxa: 會話開始（%s）", host)
}

// endSessionLocked：關麥、停推流、作廢金鑰、conn.app = none、左右鍵改回備用設定（設計 §5.5）。
func (c *Core) endSessionLocked(why string) {
	if !c.sess.Active {
		return
	}
	micWasOn := c.micState != "off"
	if micWasOn {
		c.d.Stream.MicOff(0)
	}
	if c.keyTo[keys.Right] == routeVoxa { // 錄音鍵還按著：推流回到「沒按著」（Voxa 那邊會話已經結束，不補送放開）
		c.d.Stream.KeyUp()
	}
	c.sess.End()
	c.micState = "off"
	for i := range c.keyTo {
		if c.keyTo[i] == routeVoxa {
			c.keyTo[i] = routeNone
		}
	}
	c.d.Stream.SetSession(nil)
	c.syncCaptureLocked()
	labels := c.labelsLocked()
	c.d.Store.Update(func(s *state.State) {
		s.Conn.App, s.Conn.AppHost, s.Keys = "none", "", labels
		s.Mic = state.Mic{State: "off"}
	})
	if micWasOn {
		c.d.Store.Toast("电脑已断开", false, state.ToastDefault)
	}
	c.d.Logf("voxa: 會話結束（%s）", why)
}

// voxaTick 每 500ms 檢查一次心跳（設計 §5.5）。
func (c *Core) voxaTick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess.Expired(c.d.Now()) {
		c.endSessionLocked("超過 3 秒沒有 ping")
	} else if c.sess.Active && c.sess.Debug && c.d.Now().Sub(c.debugAt) > debugSessionTTL {
		c.endSessionLocked("除錯會話閒置超過 10 分鐘")
	}
}

// syncCaptureLocked：會話有效、外接模式、Wi-Fi 有 IP 時才佔用麥克風（設計 §8.1）。
func (c *Core) syncCaptureLocked() {
	c.d.Stream.SetCapture(c.sess.Active && c.mode == "external" && c.wifiSt.IP != "")
}

func (c *Core) notifyLocked(b []byte) {
	c.d.Voxa.NotifyVoxa(b) // 藍牙沒就緒時送不出去，Voxa 重連後會重讀
}

// labelsLocked：會話有效時 E1 底下顯示 Voxa 寫回的 labels，否則顯示備用按鍵的 label（設計 §6.4）。
func (c *Core) labelsLocked() state.Keys {
	if c.sess.Active {
		return state.Keys{Left: c.d.Cfg.Labels.Left, Right: c.d.Cfg.Labels.Right}
	}
	return state.Keys{Left: c.d.Cfg.Keys.Left.Label, Right: c.d.Cfg.Keys.Right.Label}
}

func (c *Core) micLocked(st string, from *uint32, tailMs *int) {
	if c.mode != "external" {
		return
	}
	switch st {
	case "on", "ptt":
		if c.micState == "off" {
			var seq uint32
			if from != nil {
				seq = *from
			}
			c.d.Stream.MicOn(seq, from != nil)
		}
	case "off":
		if c.micState != "off" {
			tail := defaultTailMs
			if tailMs != nil {
				tail = max(0, min(*tailMs, maxTailMs))
			}
			c.d.Stream.MicOff(tail)
		}
	}
	c.micState = st
	c.d.Store.Update(func(s *state.State) {
		s.Mic.State = st
		if st == "off" {
			s.Mic.Level, s.Mic.Elapsed = 0, 0
		}
	})
}

// OnMicLevel：推流算出的音量和時長（設計 §6.4）；麥克風關著時不理。不拿 Core.mu。
func (c *Core) OnMicLevel(peak, elapsed float64) {
	c.d.Store.Update(func(s *state.State) {
		if s.Mic.State != "off" {
			s.Mic.Level, s.Mic.Elapsed = math.Round(peak*100)/100, round1(elapsed)
		}
	})
}

// applyConfig 處理 Voxa 寫回的設定。存檔（寫入、fsync、改名）不能在 Core.mu 裡做：
//  1. 在 Core.mu 裡驗證並算出新設定，放掉鎖；
//  2. 在專用的 saveMu 裡存檔（觸控、按鍵照常進來）；
//  3. 再拿鎖，目前的設定還是算新設定時用的那份才套用，否則重算一次；
//  4. ack 在存檔之後送。
//
// 新設定和目前的一樣（Voxa 每次會話開始都會把整份設定推一次）就不存檔、不套用，也不放開 HID 按著的鍵。
func (c *Core) applyConfig(id int64, p config.Patch) {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	code, field := "failed", ""
	for attempt := 0; attempt < 2; attempt++ {
		var base config.Config
		var n config.Config
		var code1, field1 string
		func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			base = c.d.Cfg
			n, code1, field1 = c.computeConfigLocked(base, p)
		}()
		if code1 != "" {
			code, field = code1, field1
			break
		}
		if sameConfig(n, base) {
			code = ""
			break
		}
		if err := c.d.SaveConfig(n); err != nil {
			c.d.Logf("config: 寫入失敗：%v", err)
			code = "failed"
			break
		}
		if done := func() bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !sameConfig(c.d.Cfg, base) {
				return false // 存檔的時候設定被別的地方換掉了：重算一次
			}
			c.useConfigLocked(n)
			return true
		}(); done {
			code = ""
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess.Active {
		c.notifyLocked(voxa.Ack(id, code, field))
	}
}

// sameConfig：兩份設定的內容一樣。JSON 來回一趟會把 nil 的 mods 變成空 slice，兩者視為相同。
func sameConfig(a, b config.Config) bool {
	norm := func(c config.Config) config.Config {
		if len(c.Keys.Left.Mods) == 0 {
			c.Keys.Left.Mods = []string{}
		}
		if len(c.Keys.Right.Mods) == 0 {
			c.Keys.Right.Mods = []string{}
		}
		return c
	}
	return reflect.DeepEqual(norm(a), norm(b))
}

// computeConfigLocked 驗證 patch，算出套用後的設定；不存檔、不改任何狀態。
func (c *Core) computeConfigLocked(base config.Config, p config.Patch) (n config.Config, code, field string) {
	n, err := base.Apply(p)
	var fe *config.FieldError
	if errors.As(err, &fe) {
		return base, "invalid", fe.Field
	}
	if err != nil {
		return base, "failed", ""
	}
	if p.Keys != nil { // Apply 不檢查 type、button、usage：壞的整個寫入失敗，不能存檔後被預設值悄悄取代
		if _, err := keys.Resolve(n.Keys.Left); err != nil {
			return base, "invalid", "keys.left"
		}
		if _, err := keys.Resolve(n.Keys.Right); err != nil {
			return base, "invalid", "keys.right"
		}
	}
	if b, _ := json.Marshal(n.Writable()); len(b) > voxa.MaxValue { // config 特徵一則 JSON 不能超過 512 位元組
		return base, "invalid", "keys"
	}
	return n, "", ""
}

// useConfigLocked 立刻套用新設定（設計 §7.1：不重啟）。
func (c *Core) useConfigLocked(n config.Config) {
	c.releaseHIDKeysLocked()
	c.d.Cfg = n
	var errs []error
	c.left, c.right, errs = keys.ResolveAll(n.Keys)
	for _, e := range errs {
		c.d.Logf("config: %v，改用預設值", e)
	}
	p := c.eng.Params()
	p.PointerSpeed, p.ScrollInvert, p.RingInvert = n.PointerSpeed, n.ScrollInvert, n.RingInvert
	c.eng.SetParams(p)
	c.d.Stream.SetConfig(StreamConfig(n))
	labels := c.labelsLocked()
	c.d.Store.Update(func(s *state.State) { s.Keys = labels })
	c.notifyLocked(voxa.Simple("info"))
}

// releaseHIDKeysLocked：換按鍵設定前，先用舊的動作放開經 HID 按著的鍵，免得卡住。
func (c *Core) releaseHIDKeysLocked() {
	for i, to := range c.keyTo {
		if to != routeHID {
			continue
		}
		act := c.left
		if keys.Which(i) == keys.Right {
			act = c.right
		}
		c.sendHIDLocked(act, false)
		c.keyTo[i] = routeNone
	}
}

// releaseVoxaKeysLocked：條件關閉（錄音筆模式、藍牙斷、選單打開）時，給 Voxa 補上還按著的鍵的放開。
func (c *Core) releaseVoxaKeysLocked() {
	for i, to := range c.keyTo {
		if to == routeVoxa && c.sess.Active {
			c.sendVoxaKeyLocked(keys.Which(i), false)
		}
		c.keyTo[i] = routeNone
	}
}

func (c *Core) sendHIDLocked(act keys.Action, down bool) {
	if act.Mouse != 0 {
		c.d.HID.Button(act.Mouse, down)
	} else {
		c.d.HID.Key(act.Key, down)
	}
}

func (c *Core) sendVoxaKeyLocked(w keys.Which, down bool) {
	c.keySeq++
	k := "left"
	switch w {
	case keys.VolUp:
		k = "volup"
	case keys.VolDown:
		k = "voldown"
	}
	if w == keys.Right {
		k = "right"
	}
	// 先把按鍵送出去：啟動 arecord 要幾毫秒，不讓 Voxa 晚收到按鍵
	c.notifyLocked(voxa.KeyEvent(k, down, c.keySeq))
	if w == keys.Right { // 錄音鍵：按下先開麥克風再記下取樣編號（編號才會落在這次擷取裡），放開開始寬限
		if down {
			c.d.Stream.KeyDown()
			c.d.Stream.MarkKey(c.keySeq)
		} else {
			c.d.Stream.KeyUp()
		}
	}
}

// OnWifi：Wi-Fi 狀態變了（wifi.Manager.Run 呼叫，設計 §7.3）。
func (c *Core) OnWifi(st wifi.Status) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wifiSt = st
	ssid := ""
	if st.State == "connected" {
		ssid = string(st.SSID)
	}
	c.d.Store.Update(func(s *state.State) { s.Conn.Wifi = ssid })
	c.syncCaptureLocked()
	if c.sess.Active {
		c.notifyLocked(voxa.Simple("info"))
	}
}

// VoxaInfo 是 info 特徵的內容（設計 §5.4）。
func (c *Core) VoxaInfo() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.d.Wifi.Status()
	key := ""
	if c.sess.Active {
		key = base64.StdEncoding.EncodeToString(c.sess.Key)
	}
	return voxa.Info{Proto: voxa.Proto, FW: c.d.Version, Mode: c.mode, IP: st.IP, AudioPort: AudioPort, Key: key,
		Rate: c.d.Cfg.StreamRate, Wifi: voxa.WifiInfo{State: st.State, SSID: string(st.SSID), RSSI: st.RSSI}}.Marshal()
}

// VoxaConfig 是 config 特徵的內容：目前生效、Voxa 能寫回的設定（設計 §7.1）。
func (c *Core) VoxaConfig() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, _ := json.Marshal(c.d.Cfg.Writable())
	return b
}

// VoxaWifi 是 wifi 特徵的內容（設計 §7.3）。
func (c *Core) VoxaWifi() []byte {
	l := voxa.WifiList{Saved: []voxa.SavedNet{}, Scan: []voxa.ScanNet{}}
	for _, s := range c.d.Wifi.Saved() {
		l.Saved = append(l.Saved, voxa.SavedNet{SSID: hex.EncodeToString(s.SSID), Current: s.Current})
	}
	for _, a := range c.d.Wifi.LastScan() {
		l.Scan = append(l.Scan, voxa.ScanNet{SSID: hex.EncodeToString(a.SSID), RSSI: a.RSSI, Sec: a.Sec})
	}
	return l.Marshal(voxa.MaxValue)
}

// debugSessionTTL：除錯會話超過這麼久沒有收到任何 debug.* 動作就自動結束
// （它不檢查心跳，忘了結束的話實體按鍵會一直送去 Voxa）。每個 debug.* 動作都會重新計時。
const debugSessionTTL = 10 * time.Minute

// debugVoxaSession：整合測試用，不經藍牙建立會話（不檢查心跳），帶 end 結束（設計 §11.3）。
func (c *Core) debugVoxaSession(a api.Args) api.Reply {
	if end, _ := a.Bool("end"); end {
		c.endSessionLocked("debug")
		return api.OK()
	}
	c.startSessionLocked("debug", true)
	return api.Reply{"ok": true, "key": base64.StdEncoding.EncodeToString(c.sess.Key), "port": AudioPort}
}

func (c *Core) debugVoxaMic(a api.Args) api.Reply {
	st, _ := a.String("state")
	if !c.sess.Active {
		return api.Fail("no session")
	}
	if st != "on" && st != "ptt" && st != "off" {
		return api.Fail("bad request")
	}
	var tail *int
	if v, ok := a.Float("tailMs"); ok {
		t := int(v)
		tail = &t
	}
	c.micLocked(st, nil, tail)
	return api.OK()
}
