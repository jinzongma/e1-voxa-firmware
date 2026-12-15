// Package config 讀取設定檔 config.json（設計文件 §8.7）和自動記住的 settings.json（§8.6）。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"e1d/internal/fsx"
)

// Labels 是會話中 E1 左下角和右下角顯示的字，由 Voxa 寫回（E1 接入 Voxa 設計 §6.4、§7.1）。
type Labels struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

// KeyAction 是一個實體鍵的設定。Type 是 "mouse"（用 Button）或 "key"（用 Usage、Mods）。
type KeyAction struct {
	Label  string   `json:"label"`
	Type   string   `json:"type"`
	Button string   `json:"button,omitempty"`
	Usage  string   `json:"usage,omitempty"`
	Mods   []string `json:"mods,omitempty"`
}

type Keys struct {
	Left  KeyAction `json:"left"`
	Right KeyAction `json:"right"`
}

type Config struct {
	Keys            Keys    `json:"keys"`
	PointerSpeed    float64 `json:"pointerSpeed"`
	AccelMin        float64 `json:"accelMin"`    // 慢速移動的倍率
	AccelMax        float64 `json:"accelMax"`    // 快速移動的倍率
	VelSmoothMs     int     `json:"velSmoothMs"` // 手指速度的平滑時間常數，0 表示不平滑
	ScrollInvert    bool    `json:"scrollInvert"`
	RingInvert      bool    `json:"ringInvert"`
	TwoFingerStepPx float64 `json:"twoFingerStepPx"`
	RecRate         int     `json:"recRate"`
	MicChannel      int     `json:"micChannel"`
	MicGain         float64 `json:"micGain"`
	HighpassHz      float64 `json:"highpassHz"`
	Labels          Labels  `json:"labels"`
	StreamRate      int     `json:"streamRate"` // Wi-Fi 推流的取樣率（E1 接入 Voxa 設計 §7.1）
	// WifiEnabled 關掉就不啟動 Wi-Fi（wpa_supplicant 不起來）。Wi-Fi 和藍牙共用 2.4 GHz 的組合晶片，
	// 沒用到 Voxa 的推流時可以關掉避免干擾觸控板。只能改設定檔，Voxa 不能寫（不在 Patch／Writable 裡）。
	WifiEnabled bool `json:"wifiEnabled"`
}

// DefaultRightUsage 是右鍵預設送出的鍵：Fn 實驗（設計文件 §5.7）的結果。
// macOS 不理非 Apple 設備的 Apple 專用 Fn（fn），但接受標準的 Consumer「切換鍵盤配置」（globe），Typeless 會開始聽寫。
const DefaultRightUsage = "globe"

func Default() Config {
	return Config{
		Keys: Keys{
			Left:  KeyAction{Label: "右键", Type: "mouse", Button: "right"},
			Right: KeyAction{Label: "听写", Type: "key", Usage: DefaultRightUsage, Mods: []string{}},
		},
		PointerSpeed:    1.0,
		AccelMin:        1.5,
		AccelMax:        6,
		VelSmoothMs:     40,
		TwoFingerStepPx: 10,
		RecRate:         48000,
		MicChannel:      0,
		MicGain:         4,
		HighpassHz:      100,
		Labels:          Labels{Left: "右键", Right: "麦克风"},
		StreamRate:      48000,
		WifiEnabled:     true,
	}
}

// Load 讀設定檔：
//   - 檔案不存在：預設值，沒有錯誤；
//   - JSON 壞掉：全部用預設值，並回傳錯誤；
//   - 缺欄位：補預設值；
//   - 數值超出範圍：那些欄位改回預設值，並回傳錯誤說明是哪些欄位。
//
// 左右鍵的 type、button、usage 合不合法由 keys.ResolveAll 檢查。
func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), fmt.Errorf("config: %s 格式錯誤，全部用預設值：%v", path, err)
	}
	return c, c.fix()
}

func (c *Config) fix() error {
	d := Default()
	var bad []string
	if c.PointerSpeed <= 0 || c.PointerSpeed > 10 {
		bad, c.PointerSpeed = append(bad, "pointerSpeed"), d.PointerSpeed
	}
	if c.AccelMin <= 0 || c.AccelMin > 20 {
		bad, c.AccelMin = append(bad, "accelMin"), d.AccelMin
	}
	if c.AccelMax < c.AccelMin || c.AccelMax > 30 {
		bad, c.AccelMax = append(bad, "accelMax"), d.AccelMax
	}
	if c.VelSmoothMs < 0 || c.VelSmoothMs > 500 {
		bad, c.VelSmoothMs = append(bad, "velSmoothMs"), d.VelSmoothMs
	}
	if c.TwoFingerStepPx < 1 || c.TwoFingerStepPx > 100 {
		bad, c.TwoFingerStepPx = append(bad, "twoFingerStepPx"), d.TwoFingerStepPx
	}
	if c.RecRate != 48000 && c.RecRate != 16000 {
		bad, c.RecRate = append(bad, "recRate"), d.RecRate
	}
	if c.MicChannel < 0 || c.MicChannel > 5 {
		bad, c.MicChannel = append(bad, "micChannel"), d.MicChannel
	}
	if c.MicGain <= 0 || c.MicGain > 64 {
		bad, c.MicGain = append(bad, "micGain"), d.MicGain
	}
	if c.HighpassHz < 0 || c.HighpassHz > 1000 {
		bad, c.HighpassHz = append(bad, "highpassHz"), d.HighpassHz
	}
	if !ValidStreamRate(c.StreamRate) {
		bad, c.StreamRate = append(bad, "streamRate"), d.StreamRate
	}
	if !validLabel(c.Labels.Left) || !validLabel(c.Labels.Right) {
		bad, c.Labels = append(bad, "labels"), d.Labels
	}
	if len(bad) > 0 {
		return fmt.Errorf("config: 超出範圍，改用預設值：%s", strings.Join(bad, ", "))
	}
	return nil
}

// Patch 是 Voxa 經藍牙寫回的設定（E1 接入 Voxa 設計 §7.1）；nil 的欄位不改。
type Patch struct {
	Labels       *Labels  `json:"labels,omitempty"`
	PointerSpeed *float64 `json:"pointerSpeed,omitempty"`
	ScrollInvert *bool    `json:"scrollInvert,omitempty"`
	RingInvert   *bool    `json:"ringInvert,omitempty"`
	StreamRate   *int     `json:"streamRate,omitempty"`
	Keys         *Keys    `json:"keys,omitempty"`
}

// FieldError 指出 Patch 裡哪個欄位不合法（回給 Voxa 的 ack 會帶上 Field）。
type FieldError struct{ Field string }

func (e *FieldError) Error() string { return "config: 欄位不合法：" + e.Field }

// ValidStreamRate：推流只支援 48k、96k、192k（設計 §7.1）。
func ValidStreamRate(r int) bool { return r == 48000 || r == 96000 || r == 192000 }

// validLabel：E1 螢幕底下的字 1–4 個字（設計 §7.1）。
func validLabel(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= 4
}

// Apply 回傳套用 p 之後的設定；有任何欄位不合法就整個不套用，回傳 *FieldError。
// 左右鍵的 type、button、usage 合不合法由呼叫者用 keys.ResolveAll 檢查（keys 套件依賴 config，這裡不能反過來用它）。
func (c Config) Apply(p Patch) (Config, error) {
	n := c
	if p.Labels != nil {
		if !validLabel(p.Labels.Left) {
			return c, &FieldError{"labels.left"}
		}
		if !validLabel(p.Labels.Right) {
			return c, &FieldError{"labels.right"}
		}
		n.Labels = *p.Labels
	}
	if p.PointerSpeed != nil {
		if *p.PointerSpeed <= 0 || *p.PointerSpeed > 10 {
			return c, &FieldError{"pointerSpeed"}
		}
		n.PointerSpeed = *p.PointerSpeed
	}
	if p.ScrollInvert != nil {
		n.ScrollInvert = *p.ScrollInvert
	}
	if p.RingInvert != nil {
		n.RingInvert = *p.RingInvert
	}
	if p.StreamRate != nil {
		if !ValidStreamRate(*p.StreamRate) {
			return c, &FieldError{"streamRate"}
		}
		n.StreamRate = *p.StreamRate
	}
	if p.Keys != nil {
		if !validLabel(p.Keys.Left.Label) {
			return c, &FieldError{"keys.left.label"}
		}
		if !validLabel(p.Keys.Right.Label) {
			return c, &FieldError{"keys.right.label"}
		}
		n.Keys = *p.Keys
	}
	return n, nil
}

// Writable 是 config 特徵回傳的內容：目前生效、Voxa 能寫回的欄位（設計 §7.1）。
func (c Config) Writable() Patch {
	return Patch{Labels: &c.Labels, PointerSpeed: &c.PointerSpeed, ScrollInvert: &c.ScrollInvert,
		RingInvert: &c.RingInvert, StreamRate: &c.StreamRate, Keys: &c.Keys}
}

// Save 把整份設定寫回 path（暫存檔再改名，設計 §7.1），縮排兩格方便用 adb 看。
func Save(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(path, append(b, '\n'))
}

// Settings 是自動記住的模式和音量（設計文件 §8.6）。
type Settings struct {
	Mode   string  `json:"mode"`
	Volume float64 `json:"volume"`
}

func DefaultSettings() Settings { return Settings{Mode: "external", Volume: 0.6} }

// LoadSettings 讀回上次的模式和音量；檔案不存在、壞掉或值不合法時用預設值。
func LoadSettings(path string) Settings {
	d := DefaultSettings()
	b, err := os.ReadFile(path)
	if err != nil {
		return d
	}
	t := d
	if json.Unmarshal(b, &t) != nil {
		return d
	}
	s := d
	if t.Mode == "external" || t.Mode == "recorder" {
		s.Mode = t.Mode
	}
	if t.Volume >= 0 && t.Volume <= 1 {
		s.Volume = t.Volume
	}
	return s
}

// Saver 在最後一次 Save 之後 delay 才真正寫檔，避免拖音量條時每 0.1 秒寫一次 /oem。
type Saver struct {
	path  string
	delay time.Duration
	onErr func(error)

	mu      sync.Mutex
	t       *time.Timer
	pending Settings
	dirty   bool
}

func NewSaver(path string, delay time.Duration, onErr func(error)) *Saver {
	return &Saver{path: path, delay: delay, onErr: onErr}
}

func (s *Saver) Save(v Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending, s.dirty = v, true
	if s.t != nil {
		s.t.Stop()
	}
	s.t = time.AfterFunc(s.delay, s.Flush)
}

// Flush 立刻寫入還沒寫的設定（結束程式前呼叫）。寫檔時持有鎖，保證先存的不會蓋掉後存的。
func (s *Saver) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return
	}
	s.dirty = false
	if s.t != nil {
		s.t.Stop()
	}
	b, _ := json.Marshal(s.pending)
	if err := fsx.WriteFileAtomic(s.path, b); err != nil && s.onErr != nil {
		s.onErr(err)
	}
}
