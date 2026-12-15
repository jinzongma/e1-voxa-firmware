package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c.RecRate != 48000 || c.Keys.Left.Button != "right" || c.Keys.Right.Usage != "globe" ||
		c.Keys.Right.Label != "听写" || c.Keys.Left.Label != "右键" {
		t.Fatalf("預設值不對：%+v", c)
	}
}

func TestLoadPartialKeepsOtherDefaults(t *testing.T) {
	c, err := Load(write(t, `{"pointerSpeed":2,"keys":{"right":{"usage":"f18"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.PointerSpeed != 2 || c.Keys.Right.Usage != "f18" {
		t.Fatalf("沒讀到檔案裡的值：%+v", c)
	}
	if c.Keys.Right.Label != "听写" || c.Keys.Right.Type != "key" || c.Keys.Left.Button != "right" || c.MicGain != 4 {
		t.Fatalf("缺的欄位沒補預設值：%+v", c)
	}
}

func TestLoadBrokenJSONFallsBackEntirely(t *testing.T) {
	c, err := Load(write(t, `{"pointerSpeed":3,`))
	if err == nil {
		t.Fatal("壞掉的 JSON 應該回傳錯誤")
	}
	if c.PointerSpeed != 1 {
		t.Fatalf("壞掉時應該全部用預設值：%+v", c)
	}
}

func TestLoadOutOfRangeFieldsReset(t *testing.T) {
	c, err := Load(write(t, `{"recRate":44100,"micChannel":7,"pointerSpeed":1.5}`))
	if err == nil || !strings.Contains(err.Error(), "recRate") || !strings.Contains(err.Error(), "micChannel") {
		t.Fatalf("錯誤沒說明是哪些欄位：%v", err)
	}
	if c.RecRate != 48000 || c.MicChannel != 0 || c.PointerSpeed != 1.5 {
		t.Fatalf("%+v", c)
	}
}

func TestPointerAccelFields(t *testing.T) {
	c, _ := Load(filepath.Join(t.TempDir(), "none.json"))
	if c.AccelMin != 1.5 || c.AccelMax != 6 || c.VelSmoothMs != 40 {
		t.Fatalf("加速預設值不對：%+v", c)
	}
	c, _ = Load(write(t, `{"accelMin":1,"accelMax":3,"velSmoothMs":0}`))
	if c.AccelMin != 1 || c.AccelMax != 3 || c.VelSmoothMs != 0 {
		t.Fatalf("沒讀到加速設定：%+v", c)
	}
	c, err := Load(write(t, `{"accelMin":4,"accelMax":2,"velSmoothMs":900}`))
	if err == nil || !strings.Contains(err.Error(), "accelMax") || !strings.Contains(err.Error(), "velSmoothMs") {
		t.Fatalf("錯誤沒說明是哪些欄位：%v", err)
	}
	if c.AccelMin != 4 || c.AccelMax != 6 || c.VelSmoothMs != 40 {
		t.Fatalf("最大倍率小於最小倍率、平滑時間超出範圍時要改回預設：%+v", c)
	}
}

func TestSettingsDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	if s := LoadSettings(filepath.Join(dir, "none")); s != DefaultSettings() {
		t.Fatalf("%+v", s)
	}
	p := filepath.Join(dir, "s.json")
	os.WriteFile(p, []byte(`{"mode":"recorder"}`), 0o644)
	if s := LoadSettings(p); s.Mode != "recorder" || s.Volume != 0.6 {
		t.Fatalf("缺 volume 時應該用預設值：%+v", s)
	}
	os.WriteFile(p, []byte(`{"mode":"x","volume":3}`), 0o644)
	if s := LoadSettings(p); s != DefaultSettings() {
		t.Fatalf("不合法的值應該用預設值：%+v", s)
	}
}

func TestSaverDebouncesAndFlushes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	s := NewSaver(p, 40*time.Millisecond, func(err error) { t.Error(err) })
	s.Save(Settings{Mode: "recorder", Volume: 0.1})
	s.Save(Settings{Mode: "recorder", Volume: 0.2})
	if _, err := os.Stat(p); err == nil {
		t.Fatal("還沒到時間就寫檔了")
	}
	time.Sleep(120 * time.Millisecond)
	if got := LoadSettings(p); got.Volume != 0.2 {
		t.Fatalf("寫入的不是最後一次的值：%+v", got)
	}
	s.Save(Settings{Mode: "external", Volume: 0.3})
	s.Flush()
	if got := LoadSettings(p); got.Mode != "external" || got.Volume != 0.3 {
		t.Fatalf("Flush 沒有立刻寫入：%+v", got)
	}
}

func ptr[T any](v T) *T { return &v }

func TestDefaultHasVoxaFields(t *testing.T) {
	d := Default()
	if d.Labels != (Labels{Left: "右键", Right: "麦克风"}) || d.StreamRate != 48000 {
		t.Fatalf("labels %+v streamRate %d", d.Labels, d.StreamRate)
	}
}

func TestLoadFixesStreamRateAndLabels(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"streamRate":44100,"labels":{"left":"太长的标签","right":""}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "streamRate") || !strings.Contains(err.Error(), "labels") {
		t.Fatalf("錯誤要說出 streamRate 和 labels：%v", err)
	}
	if c.StreamRate != 48000 || c.Labels != Default().Labels {
		t.Fatalf("%+v", c)
	}
}

func TestApplyPatch(t *testing.T) {
	n, err := Default().Apply(Patch{
		Labels:       &Labels{Left: "回车", Right: "麦克风"},
		PointerSpeed: ptr(2.5), ScrollInvert: ptr(true), StreamRate: ptr(96000),
		Keys: &Keys{Left: KeyAction{Label: "回车", Type: "key", Usage: "enter"}, Right: Default().Keys.Right},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Labels.Left != "回车" || n.PointerSpeed != 2.5 || !n.ScrollInvert || n.RingInvert || n.StreamRate != 96000 || n.Keys.Left.Usage != "enter" {
		t.Fatalf("%+v", n)
	}
	if n.MicGain != Default().MicGain || n.AccelMax != Default().AccelMax {
		t.Fatal("Patch 沒帶的欄位不能變")
	}
}

func TestApplyRejectsWholePatch(t *testing.T) {
	good := ptr(3.0)
	right := Default().Keys.Right
	for _, tc := range []struct {
		name  string
		p     Patch
		field string
	}{
		{"取樣率", Patch{PointerSpeed: good, StreamRate: ptr(44100)}, "streamRate"},
		{"指針速度", Patch{PointerSpeed: ptr(0.0)}, "pointerSpeed"},
		{"左邊超過 4 個字", Patch{PointerSpeed: good, Labels: &Labels{Left: "五个字标签", Right: "麦克风"}}, "labels.left"},
		{"右邊空的", Patch{PointerSpeed: good, Labels: &Labels{Left: "右键", Right: ""}}, "labels.right"},
		{"備用左鍵沒有名字", Patch{PointerSpeed: good, Keys: &Keys{Left: KeyAction{Type: "mouse", Button: "right"}, Right: right}}, "keys.left.label"},
	} {
		n, err := Default().Apply(tc.p)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != tc.field {
			t.Errorf("%s：錯誤 %v，要 %s", tc.name, err, tc.field)
			continue
		}
		if n.PointerSpeed != Default().PointerSpeed {
			t.Errorf("%s：有一個欄位錯就整個不套用", tc.name)
		}
	}
}

func TestWritableJSON(t *testing.T) {
	b, err := json.Marshal(Default().Writable())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"labels":{"left":"右键","right":"麦克风"},"pointerSpeed":1,"scrollInvert":false,"ringInvert":false,"streamRate":48000,` +
		`"keys":{"left":{"label":"右键","type":"mouse","button":"right"},"right":{"label":"听写","type":"key","usage":"globe"}}}`
	if string(b) != want {
		t.Fatalf("\n得到 %s\n要   %s", b, want)
	}
	if len(b) > 512 {
		t.Fatal("config 特徵超過 512 位元組")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	c, _ := Default().Apply(Patch{PointerSpeed: ptr(1.7), StreamRate: ptr(192000)})
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("讀回 %+v（%v），要 %+v", got, err, c)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasSuffix(string(b), "}\n") || !strings.Contains(string(b), "\n  \"keys\"") {
		t.Fatalf("要縮排兩格、以換行結尾：%q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("不能留下暫存檔：%v", ents)
	}
}

// wifiEnabled：預設 true，設定檔可以關；Voxa 不能寫（不在 Writable 裡）（I5）。
func TestWifiEnabledDefaultAndLoad(t *testing.T) {
	if !Default().WifiEnabled {
		t.Fatal("預設要啟動 Wi-Fi")
	}
	c, err := Load(write(t, `{"pointerSpeed":2}`))
	if err != nil || !c.WifiEnabled {
		t.Fatalf("沒寫這個欄位就是 true：%v %v", c.WifiEnabled, err)
	}
	c, err = Load(write(t, `{"wifiEnabled":false}`))
	if err != nil || c.WifiEnabled {
		t.Fatalf("寫 false 就關：%v %v", c.WifiEnabled, err)
	}
	b, _ := json.Marshal(Default().Writable())
	if strings.Contains(string(b), "wifiEnabled") {
		t.Fatalf("Voxa 不能寫 wifiEnabled：%s", b)
	}
	n, err := Default().Apply(Patch{})
	if err != nil || !n.WifiEnabled {
		t.Fatal("Apply 要保留 wifiEnabled")
	}
}
