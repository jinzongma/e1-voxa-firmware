// Package evdev 讀 Linux 輸入裝置（/dev/input/eventN）的原始事件。
package evdev

import (
	"context"
	"encoding/binary"
	"os"
	"time"
)

const (
	EvSyn     = 0
	EvKey     = 1
	EvAbs     = 3
	SynReport = 0
	// Size 是 arm64 上 struct input_event 的大小：timeval（16）+ type（2）+ code（2）+ value（4）。
	Size = 24
)

type Event struct {
	Sec, Usec  int64
	Type, Code uint16
	Value      int32
}

func Decode(b []byte) Event {
	le := binary.LittleEndian
	return Event{
		Sec: int64(le.Uint64(b[0:])), Usec: int64(le.Uint64(b[8:])),
		Type: le.Uint16(b[16:]), Code: le.Uint16(b[18:]), Value: int32(le.Uint32(b[20:])),
	}
}

// Read 打開裝置並逐一回呼事件，直到讀取失敗。evdev 允許多個讀者，這裡不 grab，Qt 介面照樣收得到。
func Read(path string, fn func(Event)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, Size*64)
	for {
		n, err := f.Read(buf)
		for i := 0; i+Size <= n; i += Size {
			fn(Decode(buf[i : i+Size]))
		}
		if err != nil {
			return err
		}
	}
}

// Loop 一直重試 Read：打不開或讀取失敗時 1 秒後再試，直到 ctx 結束。
func Loop(ctx context.Context, path string, fn func(Event), logf func(string, ...any)) {
	for ctx.Err() == nil {
		err := Read(path, fn)
		logf("evdev: %s：%v，1 秒後重試", path, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
