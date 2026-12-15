// Package logx：日誌檔輪替（設計文件 §11），以及不會因 panic 而停擺的背景工作。
package logx

import (
	"log"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// Rotating 是寫到檔案的 io.Writer；檔案即將超過 max 位元組時，把它改名成「原名.1」再開新檔。
type Rotating struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func Open(path string, max int64) (*Rotating, error) {
	r := &Rotating{path: path, max: max}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rotating) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, st.Size()
	return nil
}

func (r *Rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil && r.size > 0 && r.size+int64(len(p)) > r.max {
		r.f.Close()
		r.f = nil
		os.Rename(r.path, r.path+".1")
	}
	if r.f == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// RestartDelay 是 panic 之後重跑前等待的時間。
var RestartDelay = time.Second

// Go 在背景跑 fn。fn panic 時記日誌，RestartDelay 之後重跑；fn 正常返回就結束（設計文件 §11）。
func Go(name string, fn func()) {
	go func() {
		for runSafe(name, fn) {
			time.Sleep(RestartDelay)
		}
	}()
}

func runSafe(name string, fn func()) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s: panic: %v\n%s", name, r, debug.Stack())
			panicked = true
		}
	}()
	fn()
	return false
}
