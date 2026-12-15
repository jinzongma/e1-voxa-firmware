package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"e1d/internal/api"
	"e1d/internal/audio"
	"e1d/internal/config"
	"e1d/internal/gesture"
	"e1d/internal/hid"
	"e1d/internal/keys"
	"e1d/internal/state"
	"e1d/internal/stream"
	"e1d/internal/tiles"
	"e1d/internal/wifi"
)

type fakeHW struct {
	bright   []int
	vib      int
	pct      int
	charging bool
	ssid     string
}

func (f *fakeHW) SetBrightness(v int) error   { f.bright = append(f.bright, v); return nil }
func (f *fakeHW) Vibrate(ms int) error        { f.vib++; return nil }
func (f *fakeHW) Battery() (int, bool, error) { return f.pct, f.charging, nil }
func (f *fakeHW) WifiSSID() string            { return f.ssid }
func (f *fakeHW) SyncRTC(time.Time) bool      { return true }

type fakeRec struct {
	state    string
	elapsed  float64
	marks    int
	stopped  int
	startErr error
}

func (f *fakeRec) Start(time.Time) error {
	if f.state != "idle" {
		return nil
	}
	if f.startErr != nil {
		return f.startErr
	}
	f.state, f.elapsed, f.marks = "recording", 0, 0
	return nil
}

func (f *fakeRec) Pause() bool {
	if f.state != "recording" {
		return false
	}
	f.state = "paused"
	return true
}

func (f *fakeRec) Resume() bool {
	if f.state != "paused" {
		return false
	}
	f.state = "recording"
	return true
}

func (f *fakeRec) Mark() bool {
	if f.state == "idle" {
		return false
	}
	f.marks++
	return true
}

func (f *fakeRec) Stop() (string, bool) {
	if f.state == "idle" {
		return "", false
	}
	f.state = "idle"
	f.stopped++
	return "20261114-200000.wav", true
}

func (f *fakeRec) Status() (string, float64, int) { return f.state, f.elapsed, f.marks }

type fakePlayer struct {
	st  audio.PlayerStatus
	vol float64
}

func (f *fakePlayer) Open(t audio.Track) error {
	f.st = audio.PlayerStatus{File: t.File, State: "playing", Dur: t.Dur, Marks: t.Marks}
	return nil
}

func (f *fakePlayer) Play() error {
	if f.st.File != "" {
		f.st.State = "playing"
	}
	return nil
}

func (f *fakePlayer) Pause() {
	if f.st.State == "playing" {
		f.st.State = "paused"
	}
}

func (f *fakePlayer) Seek(p float64)             { f.st.Pos = p }
func (f *fakePlayer) PrevMark()                  { f.st.Pos = audio.PrevMarkPos(f.st.Pos, f.st.Marks) }
func (f *fakePlayer) SetVolume(v float64)        { f.vol = v }
func (f *fakePlayer) Status() audio.PlayerStatus { return f.st }

type fakeLib struct{ free uint64 }

func (f *fakeLib) List() []audio.Item { return []audio.Item{{File: "a.wav", Dur: 10, Marks: 1}} }

func (f *fakeLib) Open(file string) (audio.Track, error) {
	switch file {
	case "a.wav":
		return audio.Track{File: "a.wav", Dur: 10, Format: audio.Format{Rate: 8000, Channels: 1}}, nil
	case "bad.wav":
		return audio.Track{}, audio.ErrUnsupported
	}
	return audio.Track{}, audio.ErrNoSuchFile
}

func (f *fakeLib) Free() (uint64, error) { return f.free, nil }

type fakeHID struct {
	mu      sync.Mutex
	calls   []string
	flushes int
}

func (f *fakeHID) add(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeHID) Move(dx, dy int)                { f.add(fmt.Sprintf("move %d %d", dx, dy)) }
func (f *fakeHID) Scroll(w, p int)                { f.add(fmt.Sprintf("scroll %d %d", w, p)) }
func (f *fakeHID) Button(b hid.Button, down bool) { f.add(fmt.Sprintf("btn %d %v", b, down)) }
func (f *fakeHID) Key(k hid.Key, down bool) {
	f.add(fmt.Sprintf("key %d/%d %v", k.Usage, k.FnBit, down))
}
func (f *fakeHID) ReleaseAll() { f.add("release") }
func (f *fakeHID) Flush() {
	f.mu.Lock()
	f.flushes++
	f.mu.Unlock()
}

func (f *fakeHID) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeHID) count(prefix string) int {
	n := 0
	for _, c := range f.all() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeHID) last() string {
	a := f.all()
	if len(a) == 0 {
		return ""
	}
	return a[len(a)-1]
}

func (f *fakeHID) reset() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

type fakePair struct{ accepted, rejected int }

func (f *fakePair) Accept() { f.accepted++ }
func (f *fakePair) Reject() { f.rejected++ }

type fakeStream struct {
	mu      sync.Mutex
	calls   []string
	key     []byte
	capture bool
	cfg     stream.Config
}

func (f *fakeStream) add(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeStream) SetSession(key []byte) {
	f.mu.Lock()
	f.key = key
	f.mu.Unlock()
}
func (f *fakeStream) SetCapture(on bool) { f.mu.Lock(); f.capture = on; f.mu.Unlock() }
func (f *fakeStream) SetConfig(c stream.Config) {
	f.mu.Lock()
	f.cfg = c
	f.mu.Unlock()
}
func (f *fakeStream) KeyDown()                      { f.add("keydown") }
func (f *fakeStream) KeyUp()                        { f.add("keyup") }
func (f *fakeStream) MarkKey(seq uint32)            { f.add(fmt.Sprintf("mark %d", seq)) }
func (f *fakeStream) MicOn(seq uint32, hasSeq bool) { f.add(fmt.Sprintf("on %d %v", seq, hasSeq)) }
func (f *fakeStream) MicOff(tailMs int)             { f.add(fmt.Sprintf("off %d", tailMs)) }
func (f *fakeStream) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// keyCalls：錄音鍵相關的呼叫（keydown、keyup、mark）。
func (f *fakeStream) keyCalls() []string {
	var out []string
	for _, c := range f.all() {
		if c == "keydown" || c == "keyup" || strings.HasPrefix(c, "mark ") {
			out = append(out, c)
		}
	}
	return out
}
func (f *fakeStream) micCalls() []string {
	var out []string
	for _, c := range f.all() {
		if strings.HasPrefix(c, "on ") || strings.HasPrefix(c, "off ") {
			out = append(out, c)
		}
	}
	return out
}

type fakeWifi struct {
	mu      sync.Mutex
	st      wifi.Status
	saved   []wifi.Saved
	scan    []wifi.AP
	joinErr error
	scanErr error
	joined  [][]byte
}

func (f *fakeWifi) Status() wifi.Status { return f.st }
func (f *fakeWifi) Saved() []wifi.Saved { return f.saved }
func (f *fakeWifi) LastScan() []wifi.AP { return f.scan }
func (f *fakeWifi) Scan() error         { return f.scanErr }
func (f *fakeWifi) Forget([]byte) error { return nil }
func (f *fakeWifi) Join(ssid []byte, psk string, hidden bool) error {
	f.mu.Lock()
	f.joined = append(f.joined, ssid)
	f.mu.Unlock()
	return f.joinErr
}

type fakeLink struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeLink) NotifyVoxa(b []byte) error {
	f.mu.Lock()
	f.sent = append(f.sent, string(b))
	f.mu.Unlock()
	return nil
}
func (f *fakeLink) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}
func (f *fakeLink) reset() { f.mu.Lock(); f.sent = nil; f.mu.Unlock() }
func (f *fakeLink) waitFor(t *testing.T, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Contains(f.all(), msg) {
		if time.Now().After(deadline) {
			t.Fatalf("等不到 %s：%v", msg, f.all())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type rig struct {
	c     *Core
	st    *state.Store
	hw    *fakeHW
	rec   *fakeRec
	pl    *fakePlayer
	lib   *fakeLib
	hid   *fakeHID
	saved []config.Settings
	power chan string
	batt  int
	logs  []string

	stream       *fakeStream
	wifi         *fakeWifi
	link         *fakeLink
	now          time.Time
	savedCfg     []config.Config
	saveErr      error
	savedTiles   []tiles.Tiles
	saveTilesErr error
}

func newRigCfg(t *testing.T, cfg config.Config) *rig {
	r := &rig{hw: &fakeHW{pct: 50, ssid: "Xiaomi"}, rec: &fakeRec{state: "idle"}, pl: &fakePlayer{},
		lib: &fakeLib{free: 1 << 40}, hid: &fakeHID{}, power: make(chan string, 1),
		stream: &fakeStream{}, link: &fakeLink{},
		wifi: &fakeWifi{st: wifi.Status{State: "connected", SSID: []byte("Xiaomi"), IP: "192.168.5.123", RSSI: -50}},
		now:  time.Date(2026, 11, 14, 20, 0, 0, 0, time.Local)}
	set := config.DefaultSettings()
	r.st = state.New(InitialState(cfg, set, time.Unix(1700000000, 0)))
	r.c = New(Deps{
		Store: r.st, Cfg: cfg, HW: r.hw, Rec: r.rec, Player: r.pl, Lib: r.lib, HID: r.hid,
		SaveSettings: func(s config.Settings) { r.saved = append(r.saved, s) },
		Power:        func(cmd string) { r.power <- cmd },
		OnBattery:    func(pct int) { r.batt = pct },
		Now:          func() time.Time { return r.now },
		Logf:         func(format string, args ...any) { r.logs = append(r.logs, fmt.Sprintf(format, args...)) },
		Stream:       r.stream, Wifi: r.wifi, Voxa: r.link, Version: "test",
		SaveConfig: func(n config.Config) error { r.savedCfg = append(r.savedCfg, n); return r.saveErr },
		NewKey:     func() []byte { return bytes.Repeat([]byte{9}, 32) },
		SaveTiles:  func(t tiles.Tiles) error { r.savedTiles = append(r.savedTiles, t.Clone()); return r.saveTilesErr },
	}, set)
	return r
}

func newRig(t *testing.T) *rig { return newRigCfg(t, config.Default()) }

func (r *rig) do(name string, kv ...any) api.Reply {
	m := map[string]any{"do": name}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	var a api.Args
	json.Unmarshal(b, &a)
	return r.c.Do(name, a)
}

func mustOK(t *testing.T, rep api.Reply) {
	t.Helper()
	if rep["ok"] != true {
		t.Fatalf("回覆不是 ok：%v", rep)
	}
}

func (r *rig) toast() string {
	if s := r.st.Snapshot(); s.Toast != nil {
		return *s.Toast
	}
	return ""
}

func (r *rig) urgent() bool { return r.st.Snapshot().ToastUrgent }

func (r *rig) frame(ms int, pts ...gesture.Point) {
	r.c.OnTouch(gesture.Frame{T: time.Duration(ms) * time.Millisecond, Points: pts})
}

// touchMove 從圓心做一次單指移動（條件成立時一定會送出指針位移）。
func (r *rig) touchMove(t0 int) {
	r.frame(t0, gesture.Point{ID: 1, X: 160, Y: 160})
	r.frame(t0+16, gesture.Point{ID: 1, X: 175, Y: 160})
	r.frame(t0+33, gesture.Point{ID: 1, X: 180, Y: 160})
	r.frame(t0 + 50)
}

func (r *rig) connect() { r.c.OnBTConn("connected", "MacBook Pro") }

func TestInitialState(t *testing.T) {
	s := InitialState(config.Default(), config.Settings{Mode: "recorder", Volume: 0.3}, time.Unix(1700000000, 0))
	if s.V != 1700000000 || s.Mode != "recorder" || s.Volume != 0.3 || s.Keys != (state.Keys{Left: "右键", Right: "听写"}) ||
		s.Conn.BT != "none" || s.Conn.App != "none" || s.Mic.State != "off" || s.Rec.State != "idle" || s.Toast != nil {
		t.Fatalf("%+v", s)
	}
}

func TestSetModeValidatesAndPersists(t *testing.T) {
	r := newRig(t)
	if rep := r.do("setMode", "mode", "x"); rep["ok"] != false || rep["error"] != "bad mode" {
		t.Fatalf("%v", rep)
	}
	mustOK(t, r.do("setMode", "mode", "recorder"))
	if s := r.st.Snapshot(); s.Mode != "recorder" {
		t.Fatal(s.Mode)
	}
	if len(r.saved) == 0 || r.saved[len(r.saved)-1].Mode != "recorder" {
		t.Fatalf("沒記住模式：%v", r.saved)
	}
	v := r.st.Snapshot().V
	mustOK(t, r.do("setMode", "mode", "recorder"))
	if r.st.Snapshot().V != v {
		t.Fatal("同一個模式不該加版本號")
	}
}

func TestSetModeRefusedWhileRecording(t *testing.T) {
	r := newRig(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	mustOK(t, r.do("rec.start"))
	if rep := r.do("setMode", "mode", "external"); rep["ok"] != false || rep["error"] != "recording" {
		t.Fatalf("%v", rep)
	}
	mustOK(t, r.do("rec.pause"))
	if rep := r.do("setMode", "mode", "external"); rep["error"] != "recording" {
		t.Fatalf("%v", rep)
	}
	mustOK(t, r.do("rec.stop"))
	if r.toast() != "已保存" || r.urgent() {
		t.Fatalf("toast %q", r.toast())
	}
	mustOK(t, r.do("setMode", "mode", "external"))
}

func TestRecStartFailure(t *testing.T) {
	r := newRig(t)
	r.rec.startErr = errors.New("沒有記憶卡")
	if rep := r.do("rec.start"); rep["error"] != "start failed" {
		t.Fatalf("%v", rep)
	}
}

func TestPlayerFlow(t *testing.T) {
	r := newRig(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	for file, want := range map[string]string{"nope.wav": "no such file", "bad.wav": "unsupported"} {
		if rep := r.do("player.open", "file", file); rep["error"] != want {
			t.Errorf("%s：%v", file, rep)
		}
	}
	if rep := r.do("player.open"); rep["error"] != "bad request" {
		t.Fatalf("%v", rep)
	}
	mustOK(t, r.do("player.open", "file", "a.wav"))
	if p := r.st.Snapshot().Player; p == nil || p.File != "a.wav" || p.State != "playing" || p.Marks == nil {
		t.Fatalf("%+v", p)
	}
	mustOK(t, r.do("rec.start"))
	if r.pl.st.State != "paused" {
		t.Fatal("開始錄音要先停掉回放")
	}
	mustOK(t, r.do("rec.stop"))
	mustOK(t, r.do("player.play"))
	mustOK(t, r.do("player.seek", "pos", 3))
	if r.pl.st.Pos != 3 {
		t.Fatal("seek")
	}
	mustOK(t, r.do("setMode", "mode", "external"))
	if p := r.st.Snapshot().Player; p == nil || p.State != "paused" {
		t.Fatalf("切到外接時 player 保留、狀態改成 paused：%+v", p)
	}
}

func TestVolume(t *testing.T) {
	r := newRig(t)
	mustOK(t, r.do("setVolume", "value", 1.7))
	if s := r.st.Snapshot(); s.Volume != 1 || r.pl.vol != 1 || r.saved[len(r.saved)-1].Volume != 1 {
		t.Fatalf("音量 %v、播放器 %v", s.Volume, r.pl.vol)
	}
	if rep := r.do("setVolume"); rep["error"] != "bad request" {
		t.Fatalf("%v", rep)
	}
}

func TestUnknownAndList(t *testing.T) {
	r := newRig(t)
	if rep := r.do("nope"); rep["ok"] != false || rep["error"] != "unknown action" {
		t.Fatalf("%v", rep)
	}
	rep := r.do("list")
	items, _ := rep["items"].([]audio.Item)
	if rep["ok"] != true || len(items) != 1 || items[0].File != "a.wav" {
		t.Fatalf("%v", rep)
	}
}

func TestSideEffectsDoNotBumpVersion(t *testing.T) {
	r := newRig(t)
	v := r.st.Snapshot().V
	mustOK(t, r.do("ui.overlay", "open", true))
	mustOK(t, r.do("screen.brightness", "value", 26))
	mustOK(t, r.do("haptic.tick"))
	mustOK(t, r.do("list"))
	if r.st.Snapshot().V != v {
		t.Fatal("只有副作用的操作不該加版本號")
	}
	mustOK(t, r.do("screen.brightness", "value", 999))
	if fmt.Sprint(r.hw.bright) != "[26 255]" || r.hw.vib != 1 {
		t.Fatalf("背光 %v、震動 %d", r.hw.bright, r.hw.vib)
	}
}

func TestTouchOnlyWhenGateOpen(t *testing.T) {
	r := newRig(t) // 預設模式 external、藍牙沒連
	r.touchMove(0)
	if r.hid.count("move") != 0 {
		t.Fatal("藍牙沒連上時不該送指針")
	}
	r.connect()
	r.touchMove(1000)
	n := r.hid.count("move")
	if n == 0 {
		t.Fatal("條件都成立時應該送指針")
	}
	mustOK(t, r.do("ui.overlay", "open", true))
	r.touchMove(2000)
	mustOK(t, r.do("ui.overlay", "open", false))
	mustOK(t, r.do("setMode", "mode", "recorder"))
	r.touchMove(3000)
	if r.hid.count("move") != n {
		t.Fatal("浮層打開時、錄音筆模式下都不該送指針")
	}
}

func TestGateCloseReleasesAllOnce(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.hid.reset()
	mustOK(t, r.do("ui.overlay", "open", true))
	if r.hid.last() != "release" {
		t.Fatalf("%v", r.hid.all())
	}
	r.hid.reset()
	mustOK(t, r.do("ui.overlay", "open", true))
	if len(r.hid.all()) != 0 {
		t.Fatal("已經關閉時不要重複放開")
	}
}

func TestBlockTouchUntilAllUp(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.frame(0, gesture.Point{ID: 1, X: 160, Y: 160})
	mustOK(t, r.do("ui.overlay", "open", true))
	mustOK(t, r.do("ui.overlay", "open", false)) // 手指還按著
	r.frame(16, gesture.Point{ID: 1, X: 175, Y: 160})
	r.frame(33, gesture.Point{ID: 1, X: 180, Y: 160})
	r.frame(50)
	if r.hid.count("move") != 0 {
		t.Fatal("浮層關掉時手指還沒抬起，這次觸控不該送")
	}
	r.touchMove(1000)
	if r.hid.count("move") == 0 {
		t.Fatal("手指抬起後的新觸控應該正常")
	}
}

func TestWakeTouchSwallowed(t *testing.T) {
	r := newRig(t)
	r.connect()
	mustOK(t, r.do("screen.brightness", "value", 0))
	r.touchMove(0)
	if r.hid.count("move") != 0 {
		t.Fatal("螢幕熄滅時的那次觸控只用來點亮")
	}
	mustOK(t, r.do("screen.brightness", "value", 165))
	r.touchMove(1000)
	if r.hid.count("move") == 0 {
		t.Fatal("點亮後應該正常")
	}
}

func TestKeysMapping(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.hid.reset()
	for _, e := range []keys.Edge{{Which: keys.Left, Down: true}, {Which: keys.Left}, {Which: keys.Right, Down: true}, {Which: keys.Right}} {
		r.c.OnKey(e)
	}
	if got := strings.Join(r.hid.all(), ","); got != "btn 2 true,btn 2 false,key 0/2 true,key 0/2 false" {
		t.Fatal(got)
	}
}

func TestKeysIgnoredWhenGateClosed(t *testing.T) {
	r := newRig(t)
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true}) // 藍牙沒連
	r.connect()
	mustOK(t, r.do("setMode", "mode", "recorder"))
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true}) // 錄音筆模式
	if r.hid.count("key") != 0 {
		t.Fatalf("%v", r.hid.all())
	}
}

func TestWakeKeySwallowed(t *testing.T) {
	r := newRig(t)
	r.connect()
	mustOK(t, r.do("screen.brightness", "value", 0))
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	mustOK(t, r.do("screen.brightness", "value", 165)) // 介面點亮螢幕
	r.c.OnKey(keys.Edge{Which: keys.Right})
	if len(r.hid.all()) != 0 {
		t.Fatalf("喚醒的那一下不該送：%v", r.hid.all())
	}
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	if r.hid.last() != "key 0/2 true" {
		t.Fatalf("%v", r.hid.all())
	}
}

func TestBadKeyConfigFallsBack(t *testing.T) {
	cfg := config.Default()
	cfg.Keys.Right.Usage = "nope"
	r := newRigCfg(t, cfg)
	if len(r.logs) != 1 || !strings.Contains(r.logs[0], "右鍵") {
		t.Fatalf("日誌 %v", r.logs)
	}
	r.connect()
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	if r.hid.last() != "key 0/2 true" {
		t.Fatalf("壞掉的設定應該改用預設的 globe：%v", r.hid.all())
	}
}

func TestPairFlow(t *testing.T) {
	r := newRig(t)
	fp := &fakePair{}
	r.c.OnBTPair(fp, "MacBook Pro", "012345")
	if p := r.st.Snapshot().Pair; p == nil || *p != (state.Pair{Kind: "bt", Host: "MacBook Pro", Code: "012345"}) {
		t.Fatalf("%+v", p)
	}
	mustOK(t, r.do("pair.accept"))
	if fp.accepted != 1 {
		t.Fatal("pair.accept 沒有轉給藍牙層")
	}
	r.c.OnBTPair(nil, "", "")
	if r.st.Snapshot().Pair != nil {
		t.Fatal("配對請求結束後 pair 要變回 null")
	}
	mustOK(t, r.do("pair.reject"))
	r.c.OnBTPaired("MacBook Pro")
	if r.toast() != "已连接" || r.urgent() {
		t.Fatalf("toast %q", r.toast())
	}
}

func TestBTDisconnectToast(t *testing.T) {
	r := newRig(t)
	r.connect()
	if c := r.st.Snapshot().Conn; c.BT != "connected" || c.BTHost != "MacBook Pro" {
		t.Fatalf("%+v", c)
	}
	r.c.OnBTConn("paired", "MacBook Pro")
	if r.toast() != "蓝牙已断开" || r.st.Snapshot().Conn.BT != "paired" {
		t.Fatalf("toast %q", r.toast())
	}
}

func TestLowBattery(t *testing.T) {
	r := newRig(t)
	r.hw.pct = 12
	r.c.pollBattery()
	if r.toast() != "" || r.st.Snapshot().Battery.Pct != 12 || r.batt != 12 {
		t.Fatalf("toast %q", r.toast())
	}
	r.hw.pct = 9
	r.c.pollBattery()
	if r.toast() != "电量低" || !r.urgent() {
		t.Fatalf("toast %q", r.toast())
	}
	mustOK(t, r.do("setMode", "mode", "recorder"))
	mustOK(t, r.do("rec.start"))
	r.hw.pct = 2
	r.c.pollBattery()
	if r.rec.stopped != 1 || r.toast() != "电量低，录音已保存" || !r.urgent() {
		t.Fatalf("stopped %d、toast %q", r.rec.stopped, r.toast())
	}
}

func TestStorageChecks(t *testing.T) {
	r := newRig(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	mustOK(t, r.do("rec.start"))
	r.lib.free = 96000 * 600 // 剩 10 分鐘
	r.c.checkStorage()
	if r.toast() != "存储快满了" || !r.urgent() {
		t.Fatalf("toast %q", r.toast())
	}
	r.st.Toast("x", false, time.Minute)
	r.c.checkStorage()
	if r.toast() != "x" {
		t.Fatal("「存储快满了」每段錄音只提示一次")
	}
	r.lib.free = 96000 * 20 // 剩 20 秒
	r.c.checkStorage()
	if r.rec.stopped != 1 || r.toast() != "存储已满，录音已保存" || !r.urgent() {
		t.Fatalf("stopped %d、toast %q", r.rec.stopped, r.toast())
	}
}

// 觸控幀算出移動就立刻送出報告，不等 15ms 的定時器：輸入和輸出的節奏一致，指針才不會一頓一頓。
func TestTouchMoveFlushedEachFrame(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.frame(0, gesture.Point{ID: 1, X: 160, Y: 160})
	r.frame(16, gesture.Point{ID: 1, X: 175, Y: 160})
	for i, x := range []float64{180, 186, 193} {
		before := r.hid.flushes
		r.frame(33+16*i, gesture.Point{ID: 1, X: x, Y: 160})
		if r.hid.flushes != before+1 {
			t.Fatalf("第 %d 個移動幀之後沒有立刻送出", i+1)
		}
	}
}

func TestDebugPointer(t *testing.T) {
	r := newRig(t)
	rep := r.do("debug.pointer")
	mustOK(t, rep)
	if rep["speed"] != 1.0 || rep["accelMin"] != 1.5 || rep["accelMax"] != 6.0 || rep["smoothMs"] != 40.0 {
		t.Fatalf("預設值：%v", rep)
	}
	rep = r.do("debug.pointer", "speed", 2, "accelMin", 1, "accelMax", 3, "smoothMs", 0)
	mustOK(t, rep)
	if rep["speed"] != 2.0 || rep["accelMin"] != 1.0 || rep["accelMax"] != 3.0 || rep["smoothMs"] != 0.0 {
		t.Fatalf("調整後：%v", rep)
	}
	if rep := r.do("debug.pointer", "speed", 3); rep["accelMax"] != 3.0 || rep["speed"] != 3.0 {
		t.Fatalf("沒給的參數要保持原值：%v", rep)
	}
	for _, kv := range [][]any{{"accelMin", 5}, {"speed", 0}, {"smoothMs", 900}} {
		if rep := r.do("debug.pointer", kv...); rep["error"] != "bad request" {
			t.Fatalf("%v 應該被拒絕：%v", kv, rep)
		}
	}
	for i := 0; i < 30; i++ { // 觸控面板每 10ms 一幀
		r.frame(5000+10*i, gesture.Point{ID: 1, X: 160, Y: 160})
	}
	if hz, _ := r.do("debug.pointer")["touchHz"].(float64); hz < 95 || hz > 105 {
		t.Fatalf("觸控取樣頻率應該約 100Hz，得到 %v", hz)
	}
}

func TestDebugKey(t *testing.T) {
	r := newRig(t)
	if rep := r.do("debug.key", "usage", "fn"); rep["error"] != "not connected" {
		t.Fatalf("%v", rep)
	}
	r.connect()
	if rep := r.do("debug.key", "usage", "nope"); rep["error"] != "bad usage" {
		t.Fatalf("%v", rep)
	}
	r.hid.reset()
	mustOK(t, r.do("debug.key", "usage", "f18", "holdMs", 10))
	deadline := time.Now().Add(time.Second)
	for r.hid.last() != "key 109/0 false" {
		if time.Now().After(deadline) {
			t.Fatalf("%v", r.hid.all())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if r.hid.all()[0] != "key 109/0 true" {
		t.Fatalf("%v", r.hid.all())
	}
}

func TestPowerOffSavesRecordingFirst(t *testing.T) {
	r := newRig(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	mustOK(t, r.do("rec.start"))
	mustOK(t, r.do("power.off"))
	select {
	case cmd := <-r.power:
		if cmd != "poweroff" {
			t.Fatal(cmd)
		}
	case <-time.After(time.Second):
		t.Fatal("沒有呼叫關機")
	}
	if r.rec.stopped != 1 || r.toast() != "已保存" || r.hid.count("release") == 0 {
		t.Fatalf("stopped %d、toast %q、hid %v", r.rec.stopped, r.toast(), r.hid.all())
	}
	mustOK(t, r.do("power.reboot"))
	if cmd := <-r.power; cmd != "reboot" {
		t.Fatal(cmd)
	}
}

func TestSyncAudioRoundsAndReflects(t *testing.T) {
	r := newRig(t)
	r.rec.state, r.rec.elapsed, r.rec.marks = "recording", 3.14159, 2
	r.c.SyncAudio()
	if s := r.st.Snapshot().Rec; s.State != "recording" || s.Elapsed != 3.1 || s.Marks != 2 {
		t.Fatalf("%+v", s)
	}
}
