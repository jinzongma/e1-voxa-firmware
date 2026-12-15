package logx

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRotatingRenamesOldFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e1d.log")
	w, err := Open(p, 100)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("a", 59) + "\n" // 60 位元組
	w.Write([]byte(line))
	w.Write([]byte(line)) // 加起來超過 100 → 先輪替再寫
	old, _ := os.ReadFile(p + ".1")
	cur, _ := os.ReadFile(p)
	if len(old) != 60 || len(cur) != 60 {
		t.Fatalf("舊檔 %d 位元組、新檔 %d 位元組", len(old), len(cur))
	}
}

func TestGoRestartsAfterPanic(t *testing.T) {
	RestartDelay = 10 * time.Millisecond
	var n atomic.Int32
	done := make(chan struct{})
	Go("test", func() {
		if n.Add(1) == 1 {
			panic("boom")
		}
		close(done)
	})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("panic 之後沒有重跑")
	}
	if n.Load() != 2 {
		t.Fatalf("跑了 %d 次", n.Load())
	}
}
