package hid

import (
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
)

type Button uint8

const (
	BtnLeft   Button = 1
	BtnRight  Button = 2
	BtnMiddle Button = 4
)

// MouseReport：按鍵、X、Y（int16 LE）、滾輪、水平捲動（設計文件 §5.5）。
func MouseReport(buttons uint8, dx, dy int16, wheel, pan int8) []byte {
	b := make([]byte, 7)
	b[0] = buttons
	binary.LittleEndian.PutUint16(b[1:], uint16(dx))
	binary.LittleEndian.PutUint16(b[3:], uint16(dy))
	b[5], b[6] = byte(wheel), byte(pan)
	return b
}

// KeyboardReport：修飾鍵、保留、最多 6 個按鍵碼。
func KeyboardReport(mods uint8, codes []uint8) []byte {
	b := make([]byte, 8)
	b[0] = mods
	copy(b[2:], codes)
	return b
}

func FnReport(bits uint8) []byte { return []byte{bits} }

// Key 是鍵盤上的一個鍵：Usage 是 Keyboard page 的按鍵碼，Mods 是修飾鍵位元，FnBit 是報告 3 的位元。
type Key struct {
	Usage uint8
	Mods  uint8
	FnBit uint8
}

var ErrBadUsage = errors.New("bad usage")

var modBits = map[string]uint8{"ctrl": 0x01, "shift": 0x02, "alt": 0x04, "cmd": 0x08, "ralt": 0x40}

// ParseKey 解析設定檔裡的 usage 和 mods（設計文件 §8.7）。
func ParseKey(usage string, mods []string) (Key, error) {
	var k Key
	switch u := strings.ToLower(usage); u {
	case "fn":
		k.FnBit = 1
	case "globe":
		k.FnBit = 2
	default:
		code, ok := keyUsage(u)
		if !ok {
			return Key{}, ErrBadUsage
		}
		k.Usage = code
	}
	for _, m := range mods {
		bit, ok := modBits[strings.ToLower(m)]
		if !ok {
			return Key{}, ErrBadUsage
		}
		k.Mods |= bit
	}
	return k, nil
}

func keyUsage(u string) (uint8, bool) {
	switch {
	case len(u) == 1 && u[0] >= 'a' && u[0] <= 'z':
		return 0x04 + u[0] - 'a', true
	case len(u) == 1 && u[0] >= '1' && u[0] <= '9':
		return 0x1E + u[0] - '1', true
	case u == "0":
		return 0x27, true
	case u == "enter":
		return 0x28, true
	case u == "esc":
		return 0x29, true
	case u == "tab":
		return 0x2B, true
	case u == "space":
		return 0x2C, true
	case len(u) >= 2 && u[0] == 'f':
		n, err := strconv.Atoi(u[1:])
		if err != nil {
			return 0, false
		}
		if n >= 1 && n <= 12 {
			return uint8(0x3A + n - 1), true
		}
		if n >= 13 && n <= 24 {
			return uint8(0x68 + n - 13), true
		}
	}
	return 0, false
}
