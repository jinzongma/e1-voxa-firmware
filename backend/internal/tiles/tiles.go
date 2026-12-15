// Package tiles 是螢幕捷徑頁的格子名字（E1 螢幕捷徑頁設計 §5.1、§6.2）。動作存在 Voxa，E1 只存名字。
package tiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"unicode"
	"unicode/utf8"

	"e1d/internal/fsx"
)

const (
	PerPage  = 6 // 每頁 3×2
	MaxRunes = 4 // 名字最多 4 個字（以 Unicode 字元計）
)

// Tiles 是左右兩頁的格子名字，順序是由左到右、由上到下；空字串表示這格沒設定。
type Tiles struct {
	Left  []string `json:"left"`
	Right []string `json:"right"`
}

// Empty 是 12 格都沒設定。
func Empty() Tiles { return Tiles{Left: make([]string, PerPage), Right: make([]string, PerPage)} }

// Clone 複製一份，改了不影響原本的。
func (t Tiles) Clone() Tiles {
	return Tiles{Left: append([]string{}, t.Left...), Right: append([]string{}, t.Right...)}
}

// Validate 回傳第一個不合規則的欄位（"left" 或 "right"）；都合法時回傳空字串。
func (t Tiles) Validate() string {
	if !validPage(t.Left) {
		return "left"
	}
	if !validPage(t.Right) {
		return "right"
	}
	return ""
}

func validPage(p []string) bool {
	if len(p) != PerPage {
		return false
	}
	for _, s := range p {
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxRunes {
			return false
		}
		for _, r := range s {
			if unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}

// Name 回傳 page（"left"／"right"）第 i 格的名字；page 或 i 不合法時 ok 是 false。
func (t Tiles) Name(page string, i int) (name string, ok bool) {
	var p []string
	switch page {
	case "left":
		p = t.Left
	case "right":
		p = t.Right
	default:
		return "", false
	}
	if i < 0 || i >= len(p) {
		return "", false
	}
	return p[i], true
}

// Load 讀回存檔。檔案不存在時回傳 Empty() 和 nil；讀不了、壞掉或不合規則時回傳 Empty() 和錯誤（設計 §8）。
func Load(path string) (Tiles, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Empty(), nil
	}
	if err != nil {
		return Empty(), err
	}
	var t Tiles
	if err := json.Unmarshal(b, &t); err != nil {
		return Empty(), fmt.Errorf("tiles: %s 壞掉了：%w", path, err)
	}
	if f := t.Validate(); f != "" {
		return Empty(), fmt.Errorf("tiles: %s 的 %s 不合規則", path, f)
	}
	return t, nil
}

// Save 寫到 path（暫存檔再改名），縮排兩格方便用 adb 看。
func Save(path string, t Tiles) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(path, append(b, '\n'))
}
