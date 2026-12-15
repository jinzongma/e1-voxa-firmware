// Package keys：實體鍵事件解析，以及左右鍵對應到的 HID 動作（設計文件 §6.4、§8.7）。
package keys

import (
	"fmt"

	"e1d/internal/config"
	"e1d/internal/evdev"
	"e1d/internal/hid"
)

// event3 上的鍵碼（設計文件 §3）。中鍵和電源鍵歸介面處理。
const (
	CodeLeft    = 2
	CodeMiddle  = 3
	CodeRight   = 4
	CodeVolUp   = 5 // 左側音量加
	CodeVolDown = 6 // 左側音量減
)

type Which int

const (
	Left Which = iota
	Right
	VolUp
	VolDown
)

// NumWhich 是實體鍵的數量（Which 的個數），給按鍵狀態陣列定大小。
const NumWhich = 4

type Edge struct {
	Which Which
	Down  bool
}

// Parse 認左鍵、右鍵和兩顆音量鍵的按下（1）與放開（0）；自動重複（2）忽略。
func Parse(ev evdev.Event) (Edge, bool) {
	if ev.Type != evdev.EvKey || (ev.Value != 0 && ev.Value != 1) {
		return Edge{}, false
	}
	switch ev.Code {
	case CodeLeft:
		return Edge{Left, ev.Value == 1}, true
	case CodeRight:
		return Edge{Right, ev.Value == 1}, true
	case CodeVolUp:
		return Edge{VolUp, ev.Value == 1}, true
	case CodeVolDown:
		return Edge{VolDown, ev.Value == 1}, true
	}
	return Edge{}, false
}

// Action 是一個鍵對應到的動作：Mouse 不是 0 就是滑鼠鍵，否則是鍵盤鍵 Key。
type Action struct {
	Mouse hid.Button
	Key   hid.Key
}

func Resolve(a config.KeyAction) (Action, error) {
	switch a.Type {
	case "mouse":
		switch a.Button {
		case "left":
			return Action{Mouse: hid.BtnLeft}, nil
		case "right":
			return Action{Mouse: hid.BtnRight}, nil
		case "middle":
			return Action{Mouse: hid.BtnMiddle}, nil
		}
		return Action{}, fmt.Errorf("不認得的 button %q", a.Button)
	case "key":
		k, err := hid.ParseKey(a.Usage, a.Mods)
		if err != nil {
			return Action{}, fmt.Errorf("不認得的 usage %q 或 mods %v", a.Usage, a.Mods)
		}
		return Action{Key: k}, nil
	}
	return Action{}, fmt.Errorf("不認得的 type %q", a.Type)
}

// ResolveAll 解析左右鍵；解析失敗的鍵改用預設值，錯誤回傳給呼叫者記日誌。
func ResolveAll(k config.Keys) (left, right Action, errs []error) {
	d := config.Default().Keys
	var err error
	if left, err = Resolve(k.Left); err != nil {
		errs = append(errs, fmt.Errorf("左鍵：%w", err))
		left, _ = Resolve(d.Left)
	}
	if right, err = Resolve(k.Right); err != nil {
		errs = append(errs, fmt.Errorf("右鍵：%w", err))
		right, _ = Resolve(d.Right)
	}
	return left, right, errs
}
