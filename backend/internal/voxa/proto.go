// Package voxa 是 E1 和 Voxa 之間藍牙控制通道的訊息格式和會話（E1 接入 Voxa 設計 §5）。
package voxa

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"e1d/internal/config"
)

const (
	Proto       = 1
	MaxValue    = 512 // 每則 JSON 的上限（設計 §5.1）
	PingTimeout = 3 * time.Second
)

var ErrBadCmd = errors.New("voxa: 指令格式錯誤")

// Cmd 是 cmd 特徵收到的一則指令（設計 §5.2）。
type Cmd struct {
	ID     int64         `json:"id"`
	Do     string        `json:"do"`
	Host   string        `json:"host,omitempty"`
	App    string        `json:"app,omitempty"`
	Proto  int           `json:"proto,omitempty"`
	State  string        `json:"state,omitempty"`
	From   *uint32       `json:"from,omitempty"`
	TailMs *int          `json:"tailMs,omitempty"`
	Config *config.Patch `json:"config,omitempty"`
	SSID   string        `json:"ssid,omitempty"` // 十六進位
	PSK    string        `json:"psk,omitempty"`  // 64 個十六進位字元；開放網路省略
	Hidden bool          `json:"hidden,omitempty"`
	Left   []string      `json:"left,omitempty"` // tiles 指令（螢幕捷徑頁設計 §5.1）；驗證在 core，結果用 ack 回報
	Right  []string      `json:"right,omitempty"`
}

var known = map[string]bool{"hello": true, "ping": true, "bye": true, "mic": true, "config": true,
	"wifi.scan": true, "wifi.join": true, "wifi.forget": true, "tiles": true}

func ParseCmd(b []byte) (Cmd, error) {
	var c Cmd
	if len(b) > MaxValue || json.Unmarshal(b, &c) != nil {
		return Cmd{}, ErrBadCmd
	}
	if !known[c.Do] {
		return Cmd{}, fmt.Errorf("%w：不認得的 do %q", ErrBadCmd, c.Do)
	}
	switch c.Do {
	case "mic":
		if c.State != "on" && c.State != "ptt" && c.State != "off" {
			return Cmd{}, fmt.Errorf("%w：mic.state %q", ErrBadCmd, c.State)
		}
	case "config":
		if c.Config == nil {
			return Cmd{}, fmt.Errorf("%w：config 沒有內容", ErrBadCmd)
		}
	case "wifi.join", "wifi.forget":
		if s, err := hex.DecodeString(c.SSID); err != nil || len(s) == 0 || len(s) > 32 {
			return Cmd{}, fmt.Errorf("%w：ssid 要是 1–32 位元組的十六進位", ErrBadCmd)
		}
		if c.PSK != "" {
			if _, err := hex.DecodeString(c.PSK); err != nil || len(c.PSK) != 64 {
				return Cmd{}, fmt.Errorf("%w：psk 要是 64 個十六進位字元", ErrBadCmd)
			}
		}
	}
	return c, nil
}

func (c Cmd) SSIDBytes() []byte {
	b, _ := hex.DecodeString(c.SSID)
	return b
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // 只會是程式寫錯
	}
	return b
}

type keyEvent struct {
	T string `json:"t"`
	K string `json:"k"`
	D bool   `json:"d"`
	S uint32 `json:"s"`
}

// KeyEvent：k 是 "left"、"right"、"volup" 或 "voldown"，seq 是這次會話裡的按鍵流水號（設計 §5.3）。
func KeyEvent(k string, down bool, seq uint32) []byte { return mustJSON(keyEvent{"key", k, down, seq}) }

type simple struct {
	T string `json:"t"`
}

// Simple 是只有種類的事件：{"t":"info"}、{"t":"wifi"}。
func Simple(t string) []byte { return mustJSON(simple{t}) }

type tileEvent struct {
	T string `json:"t"`
	P string `json:"p"`
	I int    `json:"i"`
}

// TileEvent：捷徑頁 page（"left"／"right"）第 i 格被點了（螢幕捷徑頁設計 §5.2）。
func TileEvent(page string, i int) []byte { return mustJSON(tileEvent{"tile", page, i}) }

type ack struct {
	T     string `json:"t"`
	ID    int64  `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Field string `json:"field,omitempty"`
}

// Ack 是指令的非同步結果；code 空字串表示成功。
func Ack(id int64, code, field string) []byte {
	return mustJSON(ack{T: "ack", ID: id, OK: code == "", Error: code, Field: field})
}

type WifiInfo struct {
	State string `json:"state"`
	SSID  string `json:"ssid"`
	RSSI  int    `json:"rssi"`
}

// Info 是 info 特徵的內容（設計 §5.4）。
type Info struct {
	Proto     int      `json:"proto"`
	FW        string   `json:"fw"`
	Mode      string   `json:"mode"`
	IP        string   `json:"ip"`
	AudioPort int      `json:"audioPort"`
	Key       string   `json:"key"`
	Rate      int      `json:"rate"`
	Wifi      WifiInfo `json:"wifi"`
}

func (i Info) Marshal() []byte { return mustJSON(i) }

type SavedNet struct {
	SSID    string `json:"ssid"` // 十六進位
	Current bool   `json:"current"`
}

type ScanNet struct {
	SSID string `json:"ssid"` // 十六進位
	RSSI int    `json:"rssi"`
	Sec  string `json:"sec"`
}

// WifiList 是 wifi 特徵的內容（設計 §7.3）。
type WifiList struct {
	Saved []SavedNet `json:"saved"`
	Scan  []ScanNet  `json:"scan"`
}

// Marshal：目前的網路排第一、掃描結果依訊號排序；超過 limit 位元組就先從最弱的掃描結果捨去，再捨已存的。
func (l WifiList) Marshal(limit int) []byte {
	saved := append([]SavedNet{}, l.Saved...)
	scan := append([]ScanNet{}, l.Scan...)
	sort.SliceStable(saved, func(i, j int) bool { return saved[i].Current && !saved[j].Current })
	sort.SliceStable(scan, func(i, j int) bool { return scan[i].RSSI > scan[j].RSSI })
	for {
		b := mustJSON(WifiList{Saved: saved, Scan: scan})
		switch {
		case len(b) <= limit:
			return b
		case len(scan) > 0:
			scan = scan[:len(scan)-1]
		case len(saved) > 0:
			saved = saved[:len(saved)-1]
		default:
			return b
		}
	}
}
