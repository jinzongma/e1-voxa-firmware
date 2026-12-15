// Package state 是後台唯一的狀態（設計文件 §8.1）和版本號（§8.2）。
package state

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"time"

	"e1d/internal/tiles"
)

const (
	ToastDefault   = 3 * time.Second
	ToastConnected = 800 * time.Millisecond
)

type Mic struct {
	State   string  `json:"state"`
	Level   float64 `json:"level"`
	Elapsed float64 `json:"elapsed"`
}

type Rec struct {
	State     string  `json:"state"`
	Elapsed   float64 `json:"elapsed"`
	Marks     int     `json:"marks"`
	FreeHours int     `json:"freeHours"`
}

type Player struct {
	File  string    `json:"file"`
	State string    `json:"state"`
	Pos   float64   `json:"pos"`
	Dur   float64   `json:"dur"`
	Marks []float64 `json:"marks"`
}

type Conn struct {
	BT      string `json:"bt"`
	BTHost  string `json:"btHost"`
	App     string `json:"app"`
	AppHost string `json:"appHost"`
	Wifi    string `json:"wifi"`
}

type Pair struct {
	Kind string `json:"kind"`
	Host string `json:"host"`
	Code string `json:"code"`
}

type Battery struct {
	Pct      int  `json:"pct"`
	Charging bool `json:"charging"`
}

type Keys struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type State struct {
	V           int64       `json:"v"`
	Mode        string      `json:"mode"`
	Mic         Mic         `json:"mic"`
	Rec         Rec         `json:"rec"`
	Player      *Player     `json:"player"`
	Conn        Conn        `json:"conn"`
	Pair        *Pair       `json:"pair"`
	Battery     Battery     `json:"battery"`
	Volume      float64     `json:"volume"`
	Keys        Keys        `json:"keys"`
	Toast       *string     `json:"toast"`
	ToastUrgent bool        `json:"toastUrgent"`
	Tiles       tiles.Tiles `json:"tiles"` // 捷徑頁的名字（螢幕捷徑頁設計 §6.2）
}

func (s State) clone() State {
	c := s
	if s.Player != nil {
		p := *s.Player
		p.Marks = append([]float64{}, s.Player.Marks...)
		c.Player = &p
	}
	if s.Pair != nil {
		p := *s.Pair
		c.Pair = &p
	}
	if s.Toast != nil {
		t := *s.Toast
		c.Toast = &t
	}
	c.Tiles = s.Tiles.Clone()
	return c
}

// body 是去掉版本號後的 JSON，用來判斷狀態有沒有真的改變。
func body(s State) []byte {
	s.V = 0
	b, _ := json.Marshal(s)
	return b
}

// Store 保存狀態；所有修改都在同一把鎖裡進行。
type Store struct {
	mu       sync.Mutex
	s        State
	last     []byte
	changed  chan struct{} // 狀態改變時關閉並換一個新的，用來喚醒長輪詢
	toastGen int
}

func New(initial State) *Store {
	st := &Store{s: initial.clone(), changed: make(chan struct{})}
	st.normalize()
	st.last = body(st.s)
	return st
}

// normalize：player.marks 永遠序列化成陣列，不會是 null。
func (st *Store) normalize() {
	if st.s.Player != nil && st.s.Player.Marks == nil {
		st.s.Player.Marks = []float64{}
	}
}

func (st *Store) Snapshot() State {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.clone()
}

// Update 在鎖裡修改狀態；真的有改變才把版本號加 1 並喚醒長輪詢（設計文件 §8.2）。
func (st *Store) Update(fn func(s *State)) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.updateLocked(fn)
}

func (st *Store) updateLocked(fn func(s *State)) bool {
	fn(&st.s)
	st.normalize()
	b := body(st.s)
	if bytes.Equal(b, st.last) {
		return false
	}
	st.last = b
	st.s.V++
	close(st.changed)
	st.changed = make(chan struct{})
	return true
}

// Wait 實作長輪詢（UI 規格 §7.4）：since 不等於目前版本就立刻回傳；相等時最多等 max，期間改變就提早回傳。
func (st *Store) Wait(ctx context.Context, since int64, max time.Duration) State {
	st.mu.Lock()
	if st.s.V != since {
		s := st.s.clone()
		st.mu.Unlock()
		return s
	}
	ch := st.changed
	st.mu.Unlock()
	t := time.NewTimer(max)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
	return st.Snapshot()
}

// Toast 顯示一條提示，d 之後自動清掉；新的提示會蓋掉舊的（設計文件 §8.5）。
func (st *Store) Toast(text string, urgent bool, d time.Duration) {
	st.mu.Lock()
	st.toastGen++
	gen := st.toastGen
	st.updateLocked(func(s *State) {
		t := text
		s.Toast, s.ToastUrgent = &t, urgent
	})
	st.mu.Unlock()
	time.AfterFunc(d, func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.toastGen != gen {
			return
		}
		st.updateLocked(func(s *State) { s.Toast, s.ToastUrgent = nil, false })
	})
}
