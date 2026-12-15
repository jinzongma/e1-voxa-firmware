package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"e1d/internal/config"
	"e1d/internal/hid"
	"e1d/internal/keys"
	"e1d/internal/voxa"
	"e1d/internal/wifi"
)

func (r *rig) cmd(s string) error { return r.c.OnVoxaCmd([]byte(s)) }

// hello：藍牙連上、Wi-Fi 有 IP，Voxa 開始會話。
func (r *rig) hello(t *testing.T) {
	t.Helper()
	r.connect()
	r.c.OnWifi(r.wifi.st)
	if err := r.cmd(`{"id":1,"do":"hello","host":"MacBook Pro","app":"2.3.0","proto":1}`); err != nil {
		t.Fatal(err)
	}
}

func TestVoxaHelloStartsSession(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	s := r.st.Snapshot()
	if s.Conn.App != "connected" || s.Conn.AppHost != "MacBook Pro" {
		t.Fatalf("%+v", s.Conn)
	}
	if s.Keys.Left != "右键" || s.Keys.Right != "麦克风" {
		t.Fatalf("會話中顯示 labels：%+v", s.Keys)
	}
	if !bytes.Equal(r.stream.key, bytes.Repeat([]byte{9}, 32)) || !r.stream.capture {
		t.Fatal("會話開始要給推流金鑰，Wi-Fi 有 IP 就開始擷取")
	}
	if got := r.link.all(); !slices.Contains(got, `{"t":"info"}`) || !slices.Contains(got, `{"t":"ack","id":1,"ok":true}`) {
		t.Fatalf("%v", got)
	}
	var info voxa.Info
	if err := json.Unmarshal(r.c.VoxaInfo(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Key != base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)) || info.IP != "192.168.5.123" ||
		info.AudioPort != 7710 || info.Rate != 48000 || info.Mode != "external" || info.Wifi.SSID != "Xiaomi" || info.Proto != 1 || info.FW != "test" {
		t.Fatalf("%+v", info)
	}
}

func TestVoxaCommandsNeedSession(t *testing.T) {
	r := newRig(t)
	for _, c := range []string{`{"id":2,"do":"ping"}`, `{"id":3,"do":"mic","state":"on"}`, `{"id":4,"do":"config","config":{}}`} {
		if err := r.cmd(c); err == nil {
			t.Errorf("沒有會話時 %s 要失敗", c)
		}
	}
	if r.cmd(`{"id":5,"do":"nope"}`) == nil || r.cmd(`{"id":6,`) == nil {
		t.Error("不認得的 do、壞掉的 JSON 要失敗")
	}
	var info voxa.Info
	json.Unmarshal(r.c.VoxaInfo(), &info)
	if info.Key != "" {
		t.Fatal("沒有會話時 key 是空字串")
	}
}

func TestVoxaKeysGoToVoxaDuringSession(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	r.hid.reset()
	for _, e := range []keys.Edge{{Which: keys.Right, Down: true}, {Which: keys.Right}, {Which: keys.Left, Down: true}, {Which: keys.Left}} {
		r.c.OnKey(e)
	}
	want := []string{`{"t":"key","k":"right","d":true,"s":1}`, `{"t":"key","k":"right","d":false,"s":2}`,
		`{"t":"key","k":"left","d":true,"s":3}`, `{"t":"key","k":"left","d":false,"s":4}`}
	if got := r.link.all(); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if len(r.hid.all()) != 0 {
		t.Fatalf("會話中左右鍵不送 HID：%v", r.hid.all())
	}
	if !slices.Contains(r.stream.all(), "mark 1") {
		t.Fatal("右鍵按下要記下取樣編號")
	}
}

func TestVoxaKeysFallBackToHIDWithoutSession(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"bye"}`)
	r.hid.reset()
	r.link.reset()
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.Right})
	if r.hid.count("key") != 2 || len(r.link.all()) != 0 {
		t.Fatalf("hid %v link %v", r.hid.all(), r.link.all())
	}
	if s := r.st.Snapshot(); s.Conn.App != "none" || s.Keys.Left != "右键" || s.Keys.Right != "听写" {
		t.Fatalf("會話結束改回備用按鍵的名字：%+v", s)
	}
}

func TestVoxaReleaseAfterSessionEnds(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true})
	r.cmd(`{"id":2,"do":"bye"}`)
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Left})
	// 第一期的行為：沒記到按下的放開照樣送 HID 放開（放開沒按著的鍵不會怎樣）
	if got := r.hid.all(); len(got) != 1 || got[0] != fmt.Sprintf("btn %d false", hid.BtnRight) {
		t.Fatalf("%v", got)
	}
}

func TestVoxaPingTimeoutEndsSession(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"mic","state":"on","from":1}`)
	r.now = r.now.Add(2 * time.Second)
	r.cmd(`{"id":3,"do":"ping"}`)
	r.now = r.now.Add(2900 * time.Millisecond)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("ping 後 2.9 秒還不算逾時")
	}
	r.now = r.now.Add(200 * time.Millisecond)
	r.c.voxaTick()
	s := r.st.Snapshot()
	if s.Conn.App != "none" || s.Mic.State != "off" {
		t.Fatalf("%+v", s)
	}
	if r.toast() != "电脑已断开" {
		t.Fatalf("麥克風開著時斷了要提示：%q", r.toast())
	}
	if r.stream.key != nil || r.stream.capture {
		t.Fatal("會話結束要停推流")
	}
}

func TestVoxaSessionEndsOnUnsubscribeAndBTDisconnect(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnVoxaSubscribe(false)
	if r.st.Snapshot().Conn.App != "none" {
		t.Fatal("取消訂閱要結束會話")
	}
	if r.toast() == "电脑已断开" {
		t.Fatal("麥克風關著時不提示")
	}
	r.hello(t)
	r.c.OnBTConn("paired", "MacBook Pro")
	if r.st.Snapshot().Conn.App != "none" {
		t.Fatal("藍牙斷了要結束會話")
	}
}

func TestVoxaMic(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"mic","state":"on","from":7}`)
	if r.st.Snapshot().Mic.State != "on" {
		t.Fatal("mic on")
	}
	r.cmd(`{"id":3,"do":"mic","state":"ptt"}`)
	if r.st.Snapshot().Mic.State != "ptt" {
		t.Fatal("mic ptt")
	}
	r.cmd(`{"id":4,"do":"mic","state":"off","tailMs":150}`)
	r.cmd(`{"id":5,"do":"mic","state":"on"}`)
	r.cmd(`{"id":6,"do":"mic","state":"off","tailMs":5000}`)
	if got := r.stream.micCalls(); !slices.Equal(got, []string{"on 7 true", "off 150", "on 0 false", "off 1000"}) {
		t.Fatalf("on→ptt 不重開；tailMs 最多 1000：%v", got)
	}
	r.c.OnMicLevel(0.456, 1.24)
	if m := r.st.Snapshot().Mic; m.Level != 0 {
		t.Fatal("關麥時不更新音量")
	}
	r.cmd(`{"id":7,"do":"mic","state":"on"}`)
	r.c.OnMicLevel(0.456, 1.24)
	if m := r.st.Snapshot().Mic; m.Level != 0.46 || m.Elapsed != 1.2 {
		t.Fatalf("%+v", m)
	}
}

func TestVoxaRecorderModeTakesMic(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"mic","state":"on"}`)
	r.link.reset()
	mustOK(t, r.do("setMode", "mode", "recorder"))
	if r.stream.capture || r.st.Snapshot().Mic.State != "off" {
		t.Fatal("錄音筆模式要讓出麥克風")
	}
	if !slices.Contains(r.link.all(), `{"t":"info"}`) {
		t.Fatal("模式變了要通知 Voxa 重讀 info")
	}
	r.cmd(`{"id":3,"do":"mic","state":"on"}`)
	if r.st.Snapshot().Mic.State != "off" || !slices.Equal(r.stream.micCalls(), []string{"on 0 false", "off 0"}) { // 切模式時多一個 MicOff，之後不能再開麥
		t.Fatalf("錄音筆模式不開麥：%v", r.stream.micCalls())
	}
}

func TestVoxaConfigPatch(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	err := r.cmd(`{"id":9,"do":"config","config":{"labels":{"left":"回车","right":"麦克风"},"pointerSpeed":2,"scrollInvert":true,` +
		`"streamRate":96000,"keys":{"left":{"label":"回车","type":"key","usage":"enter"},"right":{"label":"听写","type":"key","usage":"globe"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.savedCfg) != 1 || r.savedCfg[0].PointerSpeed != 2 || r.savedCfg[0].StreamRate != 96000 || r.savedCfg[0].MicGain != config.Default().MicGain {
		t.Fatalf("%+v", r.savedCfg)
	}
	if !slices.Contains(r.link.all(), `{"t":"ack","id":9,"ok":true}`) {
		t.Fatalf("%v", r.link.all())
	}
	if r.st.Snapshot().Keys.Left != "回车" {
		t.Fatal("E1 左下角要換成新的 labels")
	}
	if r.stream.cfg.Rate != 96000 {
		t.Fatal("推流的取樣率")
	}
	if rep := r.do("debug.pointer"); rep["speed"] != 2.0 {
		t.Fatalf("指針速度要立刻生效：%v", rep)
	}
	var got config.Patch
	json.Unmarshal(r.c.VoxaConfig(), &got)
	if !*got.ScrollInvert || got.Keys.Left.Usage != "enter" {
		t.Fatalf("config 特徵回傳生效的值：%s", r.c.VoxaConfig())
	}
	r.cmd(`{"id":10,"do":"bye"}`)
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true})
	if r.hid.last() != "key 40/0 true" {
		t.Fatalf("沒有會話時左鍵送新的備用動作（回車）：%v", r.hid.all())
	}
}

func TestVoxaConfigRejectsBadField(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	r.cmd(`{"id":3,"do":"config","config":{"streamRate":44100}}`)
	r.cmd(`{"id":4,"do":"config","config":{"keys":{"left":{"label":"x","type":"key","usage":"nope"},"right":{"label":"听写","type":"key","usage":"globe"}}}}`)
	r.saveErr = fmt.Errorf("唯讀")
	r.cmd(`{"id":5,"do":"config","config":{"pointerSpeed":3}}`)
	want := []string{`{"t":"ack","id":3,"ok":false,"error":"invalid","field":"streamRate"}`,
		`{"t":"ack","id":4,"ok":false,"error":"invalid","field":"keys.left"}`, `{"t":"ack","id":5,"ok":false,"error":"failed"}`}
	if got := r.link.all(); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if rep := r.do("debug.pointer"); rep["speed"] != 1.0 {
		t.Fatal("寫檔失敗就不套用")
	}
}

func TestVoxaWifiJoinAck(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	r.wifi.joinErr = wifi.ErrAuth
	psk := strings.Repeat("ab", 32)
	if err := r.cmd(`{"id":5,"do":"wifi.join","ssid":"e6898be69cba","psk":"` + psk + `"}`); err != nil {
		t.Fatal(err)
	}
	r.link.waitFor(t, `{"t":"ack","id":5,"ok":false,"error":"auth"}`)
	r.link.waitFor(t, `{"t":"wifi"}`)
	r.wifi.mu.Lock()
	joined := string(r.wifi.joined[0])
	r.wifi.mu.Unlock()
	if joined != "手机" {
		t.Fatal(joined)
	}
	for _, l := range r.logs {
		if strings.Contains(l, psk) {
			t.Fatalf("日誌不能有 psk：%s", l)
		}
	}
}

func TestVoxaWifiChangesCaptureAndInfo(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	r.c.OnWifi(wifi.Status{State: "disconnected"})
	if r.stream.capture || r.st.Snapshot().Conn.Wifi != "" {
		t.Fatal("沒有 IP 時不擷取，conn.wifi 是空字串")
	}
	if !slices.Contains(r.link.all(), `{"t":"info"}`) {
		t.Fatal("Wi-Fi 變了要通知")
	}
	r.c.OnWifi(wifi.Status{State: "connected", SSID: []byte("手机"), IP: "192.168.43.20"})
	if !r.stream.capture || r.st.Snapshot().Conn.Wifi != "手机" {
		t.Fatal("有 IP 了恢復擷取")
	}
}

func TestVoxaWifiList(t *testing.T) {
	r := newRig(t)
	r.wifi.saved = []wifi.Saved{{ID: 1, SSID: []byte("Xiaomi"), Current: true}}
	r.wifi.scan = []wifi.AP{{SSID: []byte("手机"), RSSI: -60, Sec: "wpa2"}}
	want := `{"saved":[{"ssid":"5869616f6d69","current":true}],"scan":[{"ssid":"e6898be69cba","rssi":-60,"sec":"wpa2"}]}`
	if got := string(r.c.VoxaWifi()); got != want {
		t.Fatal(got)
	}
}

func TestDebugVoxaSession(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.c.OnWifi(r.wifi.st)
	rep := r.do("debug.voxaSession")
	if rep["ok"] != true || rep["key"] != base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)) || rep["port"] != AudioPort {
		t.Fatalf("%v", rep)
	}
	r.now = r.now.Add(time.Minute)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("除錯會話不檢查心跳")
	}
	mustOK(t, r.do("debug.voxaMic", "state", "on"))
	mustOK(t, r.do("debug.voxaMic", "state", "off", "tailMs", 20))
	if got := r.stream.micCalls(); !slices.Equal(got, []string{"on 0 false", "off 20"}) {
		t.Fatalf("%v", got)
	}
	mustOK(t, r.do("debug.voxaSession", "end", true))
	if r.st.Snapshot().Conn.App != "none" {
		t.Fatal("end")
	}
	if rep := r.do("debug.voxaMic", "state", "on"); rep["ok"] != false {
		t.Fatal("沒有會話時 debug.voxaMic 失敗")
	}
}

func TestOverlayReleasesVoxaKeys(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	r.link.reset()
	mustOK(t, r.do("ui.overlay", "open", true))
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"key","k":"right","d":false,"s":2}`}) {
		t.Fatalf("條件關閉時要給 Voxa 補放開：%v", got)
	}
}

// 控制者裁定：壞的按鍵動作整個寫入失敗，不存檔、不套用。
func TestVoxaConfigRejectsBadKeyAction(t *testing.T) {
	for _, c := range []struct{ patch, field string }{
		{`{"keys":{"left":{"label":"x","type":"key","usage":"nope"},"right":{"label":"听写","type":"key","usage":"globe"}}}`, "keys.left"},
		{`{"keys":{"left":{"label":"右键","type":"mouse","button":"right"},"right":{"label":"x","type":"mouse","button":"nope"}}}`, "keys.right"},
		{`{"keys":{"left":{"label":"右键","type":"weird"},"right":{"label":"听写","type":"key","usage":"globe"}}}`, "keys.left"},
	} {
		r := newRig(t)
		r.hello(t)
		r.link.reset()
		r.cmd(`{"id":3,"do":"config","config":` + c.patch + `}`)
		want := fmt.Sprintf(`{"t":"ack","id":3,"ok":false,"error":"invalid","field":%q}`, c.field)
		if got := r.link.all(); !slices.Equal(got, []string{want}) {
			t.Fatalf("%s：%v", c.field, got)
		}
		if len(r.savedCfg) != 0 {
			t.Fatalf("壞的按鍵動作不能存檔：%+v", r.savedCfg)
		}
		if !reflect.DeepEqual(r.c.d.Cfg.Keys, config.Default().Keys) {
			t.Fatal("設定不能被改")
		}
	}
}

// 控制者裁定：config 特徵要放得進 512 位元組。
func TestVoxaConfigRejectsOversized(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	mods := strings.TrimSuffix(strings.Repeat(`"ctrl",`, 45), ",")
	r.cmd(`{"id":3,"do":"config","config":{"keys":{"left":{"label":"右键","type":"key","usage":"enter","mods":[` + mods + `]},` +
		`"right":{"label":"听写","type":"key","usage":"globe"}}}}`)
	want := `{"t":"ack","id":3,"ok":false,"error":"invalid","field":"keys"}`
	if got := r.link.all(); !slices.Equal(got, []string{want}) {
		t.Fatalf("%v", got)
	}
	if len(r.savedCfg) != 0 || len(r.c.d.Cfg.Keys.Left.Mods) != 0 {
		t.Fatal("不能存檔、不能套用")
	}
}

func TestBTNonConnectedUpdateKeepsDebugSession(t *testing.T) {
	r := newRig(t)
	r.c.OnWifi(r.wifi.st)
	mustOK(t, r.do("debug.voxaSession"))
	r.c.OnBTConn("paired", "MacBook Pro") // 沒連過就變 paired：不是 connected → 斷線
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("非斷線的藍牙更新不能結束會話")
	}
	r.connect()
	r.c.OnBTConn("paired", "MacBook Pro")
	if r.st.Snapshot().Conn.App != "none" {
		t.Fatal("connected → 其他才結束")
	}
}

func TestKeyPressedBeforeHelloReleasesToHID(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true})
	r.c.OnWifi(r.wifi.st)
	r.cmd(`{"id":1,"do":"hello","host":"MacBook Pro","app":"2.3.0","proto":1}`)
	r.link.reset()
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Left})
	if got := r.hid.all(); len(got) != 1 || got[0] != fmt.Sprintf("btn %d false", hid.BtnRight) {
		t.Fatalf("%v", got)
	}
	if len(r.link.all()) != 0 {
		t.Fatalf("不能送給 Voxa：%v", r.link.all())
	}
}

func TestConfigPatchWhileHIDKeyHeldReleasesOldAction(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"bye"}`)
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true}) // 預設左鍵 = 滑鼠右鍵
	r.hid.reset()
	r.cmd(`{"id":3,"do":"hello","host":"MacBook Pro"}`)
	r.cmd(`{"id":4,"do":"config","config":{"keys":{"left":{"label":"回车","type":"key","usage":"enter"},"right":{"label":"听写","type":"key","usage":"globe"}}}}`)
	if got := r.hid.all(); len(got) == 0 || got[0] != fmt.Sprintf("btn %d false", hid.BtnRight) {
		t.Fatalf("要用舊動作放開：%v", got)
	}
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.Left})
	// 已經用舊動作放開過；之後實體放開依第一期行為照送 HID 放開（對沒按著的鍵無害），但絕不能有按下
	if r.hid.count("key") != 1 || strings.Contains(strings.Join(r.hid.all(), ","), " true") {
		t.Fatalf("放開不能再按下新動作：%v", r.hid.all())
	}
}

func TestBTDisconnectReleasesVoxaKey(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true})
	r.link.reset()
	r.c.OnBTConn("paired", "MacBook Pro")
	if got := r.link.all(); !slices.Contains(got, `{"t":"key","k":"left","d":false,"s":2}`) {
		t.Fatalf("藍牙斷線要給 Voxa 補放開：%v", got)
	}
}

func TestVoxaWifiScanBusy(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	r.wifi.scanErr = wifi.ErrBusy
	r.cmd(`{"id":8,"do":"wifi.scan"}`)
	r.link.waitFor(t, `{"t":"ack","id":8,"ok":false,"error":"busy"}`)
}

// Voxa 每次會話開始都把整份設定推一次：和目前一樣就不存檔、不套用（不放開 HID 按著的鍵），照樣 ack ok（I2a）。
func TestVoxaIdenticalConfigPatchSkipsSaveAndApply(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"bye"}`)
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true}) // 沒有會話：左鍵走 HID，按著
	r.cmd(`{"id":3,"do":"hello","host":"MacBook Pro"}`)
	r.hid.reset()
	r.link.reset()
	if err := r.cmd(`{"id":4,"do":"config","config":` + string(r.c.VoxaConfig()) + `}`); err != nil {
		t.Fatal(err)
	}
	if len(r.savedCfg) != 0 {
		t.Fatalf("一樣的設定不能存檔：%+v", r.savedCfg)
	}
	if got := r.hid.all(); len(got) != 0 {
		t.Fatalf("一樣的設定不能放開 HID 按著的鍵：%v", got)
	}
	r.link.waitFor(t, `{"t":"ack","id":4,"ok":true}`)
	if slices.Contains(r.link.all(), `{"t":"info"}`) {
		t.Fatalf("沒有套用就不必通知 info：%v", r.link.all())
	}
}

// SaveConfig 在寫檔的時候不能擋住觸控和按鍵（I2b）；ack 在存檔之後才送。
func TestVoxaConfigSaveDoesNotBlockInput(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	entered, release := make(chan struct{}), make(chan struct{})
	r.c.d.SaveConfig = func(n config.Config) error {
		close(entered)
		<-release
		return nil
	}
	r.link.reset()
	done := make(chan error, 1)
	go func() { done <- r.cmd(`{"id":7,"do":"config","config":{"pointerSpeed":3}}`) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("沒有開始存檔")
	}
	input := make(chan struct{})
	go func() {
		r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
		r.c.OnKey(keys.Edge{Which: keys.Right})
		close(input)
	}()
	select {
	case <-input:
	case <-time.After(2 * time.Second):
		t.Fatal("存檔的時候按鍵被擋住了")
	}
	if slices.Contains(r.link.all(), `{"t":"ack","id":7,"ok":true}`) {
		t.Fatal("ack 要等存檔完成")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.link.waitFor(t, `{"t":"ack","id":7,"ok":true}`)
	if r.c.d.Cfg.PointerSpeed != 3 {
		t.Fatal("存完要套用")
	}
}

// 除錯會話超過 10 分鐘沒有任何 debug.* 動作就自動結束；每個 debug.* 動作都重新計時（I3）。
func TestDebugVoxaSessionExpiresWhenIdle(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.c.OnWifi(r.wifi.st)
	mustOK(t, r.do("debug.voxaSession"))
	r.now = r.now.Add(9 * time.Minute)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("9 分鐘還不能結束")
	}
	r.do("debug.pointer") // 任何 debug.* 都重新計時
	r.now = r.now.Add(9 * time.Minute)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("debug.* 動作要重新計時")
	}
	r.now = r.now.Add(2 * time.Minute)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "none" {
		t.Fatal("超過 10 分鐘沒有 debug.* 動作要結束除錯會話")
	}
}

// 一般會話不受除錯會話的閒置規則影響（只看心跳）。
func TestRealSessionIgnoresDebugIdleRule(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	for i := 0; i < 30; i++ {
		r.now = r.now.Add(time.Second)
		r.cmd(`{"id":2,"do":"ping"}`)
		r.c.voxaTick()
	}
	r.now = r.now.Add(time.Second)
	r.cmd(`{"id":2,"do":"ping"}`)
	r.now = r.now.Add(11 * time.Minute)
	r.cmd(`{"id":2,"do":"ping"}`)
	r.c.voxaTick()
	if r.st.Snapshot().Conn.App != "connected" {
		t.Fatal("有心跳的會話不能被除錯閒置規則結束")
	}
}

// Wi-Fi 操作失敗要把底層錯誤記進日誌（M7）。
func TestVoxaWifiFailureLogsCause(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.wifi.joinErr = errors.New("wpa_cli set_network 2 psk ***：FAIL")
	r.cmd(`{"id":8,"do":"wifi.join","ssid":"6162","psk":"` + strings.Repeat("ab", 32) + `"}`)
	r.link.waitFor(t, `{"t":"ack","id":8,"ok":false,"error":"failed"}`)
	r.c.mu.Lock()
	logs := strings.Join(r.logs, "\n")
	r.c.mu.Unlock()
	if !strings.Contains(logs, "wpa_cli set_network 2 psk ***：FAIL") || strings.Contains(logs, strings.Repeat("ab", 32)) {
		t.Fatalf("日誌要有底層錯誤、不能有 psk：%s", logs)
	}
}

// 麥開著時切到錄音筆模式、或會話結束：推流那邊也要收到 MicOff（N1），不然擷取中斷再回來會偷偷開一句。
func TestForcedMicOffReachesStream(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(`{"id":2,"do":"mic","state":"on"}`)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	if got := r.stream.micCalls(); !slices.Equal(got, []string{"on 0 false", "off 0"}) {
		t.Fatalf("切模式要 MicOff：%v", got)
	}
	r2 := newRig(t)
	r2.hello(t)
	r2.cmd(`{"id":2,"do":"mic","state":"on"}`)
	r2.cmd(`{"id":3,"do":"bye"}`)
	if got := r2.stream.micCalls(); !slices.Equal(got, []string{"on 0 false", "off 0"}) {
		t.Fatalf("會話結束要 MicOff：%v", got)
	}
}

func TestVoxaVolumeKeysGoToVoxaDuringSession(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	vol := r.st.Snapshot().Volume
	r.link.reset()
	r.hid.reset()
	for _, e := range []keys.Edge{{Which: keys.VolUp, Down: true}, {Which: keys.VolUp}, {Which: keys.Left, Down: true},
		{Which: keys.Left}, {Which: keys.VolDown, Down: true}, {Which: keys.VolDown}} {
		r.c.OnKey(e)
	}
	want := []string{`{"t":"key","k":"volup","d":true,"s":1}`, `{"t":"key","k":"volup","d":false,"s":2}`,
		`{"t":"key","k":"left","d":true,"s":3}`, `{"t":"key","k":"left","d":false,"s":4}`,
		`{"t":"key","k":"voldown","d":true,"s":5}`, `{"t":"key","k":"voldown","d":false,"s":6}`}
	if got := r.link.all(); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if len(r.hid.all()) != 0 || r.st.Snapshot().Volume != vol {
		t.Fatalf("會話中音量鍵不送 HID、不調音量：%v 音量 %v", r.hid.all(), r.st.Snapshot().Volume)
	}
}

func TestVolumeKeysAdjustWithoutSession(t *testing.T) {
	r := newRig(t)
	r.connect()
	mustOK(t, r.do("setVolume", "value", 0.5))
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	if v := r.st.Snapshot().Volume; math.Abs(v-0.6) > 1e-9 || math.Abs(r.pl.vol-0.6) > 1e-9 ||
		math.Abs(r.saved[len(r.saved)-1].Volume-0.6) > 1e-9 {
		t.Fatalf("音量 %v 播放器 %v", v, r.pl.vol)
	}
	r.c.OnKey(keys.Edge{Which: keys.VolDown, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.VolDown})
	if v := r.st.Snapshot().Volume; math.Abs(v-0.5) > 1e-9 {
		t.Fatalf("音量 %v", v)
	}
	mustOK(t, r.do("setVolume", "value", 0.95))
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	if r.st.Snapshot().Volume != 1 {
		t.Fatal("上限夾在 1")
	}
	mustOK(t, r.do("setVolume", "value", 0.05))
	r.c.OnKey(keys.Edge{Which: keys.VolDown, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.VolDown})
	if r.st.Snapshot().Volume != 0 {
		t.Fatal("下限夾在 0")
	}
	if len(r.hid.all()) != 0 || len(r.link.all()) != 0 {
		t.Fatalf("沒會話時音量鍵不送 HID 也不送 Voxa：%v %v", r.hid.all(), r.link.all())
	}
}

func TestVolumeKeysAdjustInRecorderMode(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	mustOK(t, r.do("setVolume", "value", 0.5))
	r.link.reset()
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	if v := r.st.Snapshot().Volume; math.Abs(v-0.6) > 1e-9 {
		t.Fatalf("錄音筆模式要調音量：%v", v)
	}
	for _, s := range r.link.all() {
		if strings.Contains(s, `"t":"key"`) {
			t.Fatalf("錄音筆模式不送音量鍵給 Voxa：%v", r.link.all())
		}
	}
}

func TestVoxaVolumeKeyReleaseAfterSessionEndsSendsNothing(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	mustOK(t, r.do("setVolume", "value", 0.5))
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	r.cmd(`{"id":2,"do":"bye"}`)
	r.link.reset()
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	if len(r.hid.all()) != 0 || len(r.link.all()) != 0 || r.st.Snapshot().Volume != 0.5 {
		t.Fatalf("會話結束後放開：不補送、不送 HID、不調音量：hid %v link %v 音量 %v",
			r.hid.all(), r.link.all(), r.st.Snapshot().Volume)
	}
}

func TestVolumeKeyPressWithoutSessionThenSessionStartsReleaseDoesNothing(t *testing.T) {
	r := newRig(t)
	r.connect()
	r.c.OnWifi(r.wifi.st)
	mustOK(t, r.do("setVolume", "value", 0.5))
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true}) // 沒會話：調音量到 0.6
	r.hello(t)
	r.link.reset()
	r.hid.reset()
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	for _, s := range r.link.all() {
		if strings.Contains(s, `"t":"key"`) {
			t.Fatalf("按下時沒會話，放開不該送給 Voxa：%v", r.link.all())
		}
	}
	if len(r.hid.all()) != 0 || math.Abs(r.st.Snapshot().Volume-0.6) > 1e-9 {
		t.Fatalf("hid %v 音量 %v", r.hid.all(), r.st.Snapshot().Volume)
	}
}

func TestVolumeKeyWithOverlayAdjustsVolumeAndReleasesVoxaKey(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	mustOK(t, r.do("setVolume", "value", 0.5))
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true}) // 送給 Voxa（s=1）
	r.link.reset()
	mustOK(t, r.do("ui.overlay", "open", true))
	r.c.OnKey(keys.Edge{Which: keys.VolDown, Down: true}) // 選單打開：先補放開，再調 E1 音量
	r.c.OnKey(keys.Edge{Which: keys.VolDown})
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"key","k":"volup","d":false,"s":2}`}) {
		t.Fatalf("要先補送被按住的音量加放開，且不送 voldown：%v", got)
	}
	if v := r.st.Snapshot().Volume; math.Abs(v-0.4) > 1e-9 {
		t.Fatalf("選單打開時音量鍵調 E1 音量：%v", v)
	}
}

func TestVolumeKeyWhileScreenOffOnlyWakes(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	mustOK(t, r.do("setVolume", "value", 0.5))
	mustOK(t, r.do("screen.brightness", "value", 0))
	r.link.reset()
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	mustOK(t, r.do("screen.brightness", "value", 165)) // 介面點亮螢幕
	r.c.OnKey(keys.Edge{Which: keys.VolUp})
	if len(r.link.all()) != 0 || r.st.Snapshot().Volume != 0.5 {
		t.Fatalf("螢幕熄滅時只喚醒：link %v 音量 %v", r.link.all(), r.st.Snapshot().Volume)
	}
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true}) // 點亮後正常送給 Voxa
	if got := r.link.all(); len(got) != 1 || !strings.Contains(got[0], `"k":"volup","d":true`) {
		t.Fatalf("%v", got)
	}
}

func TestVolumeKeyAtLimitDoesNotSave(t *testing.T) {
	r := newRig(t)
	r.connect()
	mustOK(t, r.do("setVolume", "value", 1))
	n := len(r.saved)
	r.c.OnKey(keys.Edge{Which: keys.VolUp, Down: true})
	if len(r.saved) != n {
		t.Fatal("已在上限不該再存設定")
	}
	mustOK(t, r.do("setVolume", "value", 0))
	n = len(r.saved)
	r.c.OnKey(keys.Edge{Which: keys.VolDown, Down: true})
	if len(r.saved) != n {
		t.Fatal("已在下限不該再存設定")
	}
}

func TestVoxaVolumeKeyReleaseSentOnBTDisconnect(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnKey(keys.Edge{Which: keys.VolDown, Down: true})
	r.link.reset()
	r.c.OnBTConn("disconnected", "")
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true}) // 觸發重新檢查條件
	if got := r.link.all(); len(got) == 0 || got[0] != `{"t":"key","k":"voldown","d":false,"s":2}` {
		t.Fatalf("藍牙斷線要補送音量鍵放開：%v", got)
	}
}

// 會話中按錄音鍵（右鍵）：推流先 KeyDown（立刻開麥克風）再 MarkKey；放開 KeyUp。左鍵不算。
func TestVoxaRecordKeyArmsStream(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	if got := r.stream.keyCalls(); !slices.Equal(got, []string{"keydown", "mark 1"}) {
		t.Fatalf("按下要先 KeyDown 再 MarkKey：%v", got)
	}
	r.c.OnKey(keys.Edge{Which: keys.Right})
	r.c.OnKey(keys.Edge{Which: keys.Left, Down: true})
	r.c.OnKey(keys.Edge{Which: keys.Left})
	if got := r.stream.keyCalls(); !slices.Equal(got, []string{"keydown", "mark 1", "keyup"}) {
		t.Fatalf("放開要 KeyUp；左鍵不碰推流：%v", got)
	}
}

// 只有真的送給 Voxa 的錄音鍵才算：沒會話、螢幕關著被吃掉、選單打開、錄音筆模式都不能 KeyDown。
func TestRecordKeyNotSentToVoxaDoesNotArmStream(t *testing.T) {
	press := func(r *rig) {
		r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
		r.c.OnKey(keys.Edge{Which: keys.Right})
	}
	r := newRig(t) // 沒會話：走 HID
	r.connect()
	r.c.OnWifi(r.wifi.st)
	press(r)
	if got := r.stream.keyCalls(); len(got) != 0 {
		t.Fatalf("沒會話：%v", got)
	}

	r = newRig(t) // 螢幕關著：那一下只喚醒
	r.hello(t)
	mustOK(t, r.do("screen.brightness", "value", 0))
	r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
	mustOK(t, r.do("screen.brightness", "value", 165))
	r.c.OnKey(keys.Edge{Which: keys.Right})
	if got := r.stream.keyCalls(); len(got) != 0 {
		t.Fatalf("螢幕關著被吃掉的按鍵：%v", got)
	}

	r = newRig(t) // 選單打開
	r.hello(t)
	mustOK(t, r.do("ui.overlay", "open", true))
	press(r)
	if got := r.stream.keyCalls(); len(got) != 0 {
		t.Fatalf("選單打開：%v", got)
	}

	r = newRig(t) // 錄音筆模式
	r.hello(t)
	mustOK(t, r.do("setMode", "mode", "recorder"))
	press(r)
	if got := r.stream.keyCalls(); len(got) != 0 {
		t.Fatalf("錄音筆模式：%v", got)
	}
}

// 錄音鍵按著時藍牙斷線、選單打開（補放開）或會話結束：推流都要回到「沒按著」。
func TestRecordKeyReleasedToStreamWhenConditionsEnd(t *testing.T) {
	for name, end := range map[string]func(*rig){
		"藍牙斷線": func(r *rig) { r.c.OnBTConn("paired", "MacBook Pro") },
		"選單打開": func(r *rig) { mustOK(t, r.do("ui.overlay", "open", true)) },
		"bye":  func(r *rig) { r.cmd(`{"id":2,"do":"bye"}`) },
		"心跳逾時": func(r *rig) { r.now = r.now.Add(4 * time.Second); r.c.voxaTick() },
	} {
		r := newRig(t)
		r.hello(t)
		r.c.OnKey(keys.Edge{Which: keys.Right, Down: true})
		end(r)
		if got := r.stream.keyCalls(); !slices.Equal(got, []string{"keydown", "mark 1", "keyup"}) {
			t.Fatalf("%s：推流要收到 KeyUp：%v", name, got)
		}
		r.c.OnKey(keys.Edge{Which: keys.Right}) // 實體放開：不能再 KeyUp 一次
		if got := r.stream.keyCalls(); !slices.Equal(got, []string{"keydown", "mark 1", "keyup"}) {
			t.Fatalf("%s：之後的實體放開不能再碰推流：%v", name, got)
		}
	}
}
