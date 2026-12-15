package audio

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const testRate = 1000 // 每塊 20ms = 20 幀 = 640 位元組

type recRig struct {
	t     *testing.T
	rec   *Recorder
	dir   string
	pw    *io.PipeWriter
	chunk chan struct{}
	mu    sync.Mutex
	errs  []string
}

func newRecRig(t *testing.T) *recRig {
	g := &recRig{t: t, dir: t.TempDir(), chunk: make(chan struct{}, 100)}
	capture := func(rate, ch int) (io.ReadCloser, error) {
		if rate != testRate || ch != CaptureChannels {
			t.Fatalf("擷取參數 %d %d", rate, ch)
		}
		pr, pw := io.Pipe()
		g.pw = pw
		return pr, nil
	}
	g.rec = NewRecorder(capture, Library{Dir: g.dir}, RecorderConfig{Rate: testRate, Channel: 0, Gain: 1},
		func(file string, err error) {
			g.mu.Lock()
			g.errs = append(g.errs, file)
			g.mu.Unlock()
		})
	g.rec.chunkDone = func() { g.chunk <- struct{}{} }
	return g
}

// send 送 frames 幀（必須是 20 的倍數），第 0 聲道的值是 v；每塊都等錄音器處理完才送下一塊。
func (g *recRig) send(frames int, v float64) {
	for f := 0; f < frames; f += 20 {
		b := make([]byte, 20*CaptureChannels*4)
		for i := 0; i < 20; i++ {
			binary.LittleEndian.PutUint32(b[i*CaptureChannels*4:], uint32(int32(v*2147483647)))
		}
		if _, err := g.pw.Write(b); err != nil {
			g.t.Fatal(err)
		}
		select {
		case <-g.chunk:
		case <-time.After(time.Second):
			g.t.Fatal("錄音器沒有處理資料")
		}
	}
}

func TestRecordPauseResumeMarkStop(t *testing.T) {
	g := newRecRig(t)
	if err := g.rec.Start(time.Date(2026, 11, 14, 20, 0, 0, 0, time.Local)); err != nil {
		t.Fatal(err)
	}
	g.send(500, 0.25)
	if !g.rec.Pause() {
		t.Fatal("Pause")
	}
	g.send(200, 0.9) // 暫停中的資料要丟掉
	if st, el, _ := g.rec.Status(); st != "paused" || el != 0.5 {
		t.Fatalf("%s %v", st, el)
	}
	g.rec.Resume()
	g.send(300, 0.25)
	if !g.rec.Mark() {
		t.Fatal("Mark")
	}
	file, ok := g.rec.Stop()
	if !ok || file != "20261114-200000.wav" {
		t.Fatalf("%s %v", file, ok)
	}
	if st, _, marks := g.rec.Status(); st != "idle" || marks != 0 {
		t.Fatalf("停止後狀態 %s、標記 %d", st, marks)
	}
	tr, err := Library{Dir: g.dir}.Open(file)
	if err != nil || tr.Dur != 0.8 || tr.Format != (Format{Rate: testRate, Channels: 1}) {
		t.Fatalf("%+v %v", tr, err)
	}
	if len(tr.Marks) != 1 || tr.Marks[0] != 0.8 {
		t.Fatalf("標記 %v", tr.Marks)
	}
	b, _ := os.ReadFile(tr.Path)
	if binary.LittleEndian.Uint32(b[40:]) != 1600 {
		t.Fatal("停止時檔頭長度沒更新")
	}
	for i := HeaderSize; i < len(b); i += 2 {
		if s := int16(binary.LittleEndian.Uint16(b[i:])); s != 8192 {
			t.Fatalf("第 %d 個取樣是 %d，暫停中的資料混進來了？", (i-HeaderSize)/2, s)
		}
	}
}

func TestHeaderFlushedWhileRecording(t *testing.T) {
	g := newRecRig(t)
	g.rec.FlushEvery = 0
	g.rec.Start(time.Now())
	g.send(40, 0.1)
	files, _ := filepath.Glob(filepath.Join(g.dir, "*.wav"))
	b, _ := os.ReadFile(files[0])
	if got := binary.LittleEndian.Uint32(b[40:]); got != 80 {
		t.Fatalf("錄音中檔頭長度 = %d，應該是 80", got)
	}
	g.rec.Stop()
}

func TestCaptureDeathSavesAndReports(t *testing.T) {
	g := newRecRig(t)
	g.rec.Start(time.Now())
	g.send(100, 0.1)
	g.pw.CloseWithError(errors.New("arecord 掛了"))
	deadline := time.Now().Add(time.Second)
	for {
		g.mu.Lock()
		n := len(g.errs)
		g.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("擷取結束後沒有呼叫 onError")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st, _, _ := g.rec.Status(); st != "idle" {
		t.Fatalf("狀態 %s", st)
	}
	tr, err := Library{Dir: g.dir}.Open(g.errs[0])
	if err != nil || tr.Dur != 0.1 {
		t.Fatalf("已錄的部分沒保存：%+v %v", tr, err)
	}
}

func TestStartTwiceAndStopIdle(t *testing.T) {
	g := newRecRig(t)
	if _, ok := g.rec.Stop(); ok {
		t.Fatal("idle 時 Stop 應該回傳 false")
	}
	g.rec.Start(time.Now())
	g.rec.Start(time.Now().Add(2 * time.Second))
	files, _ := filepath.Glob(filepath.Join(g.dir, "*.wav"))
	if len(files) != 1 {
		t.Fatalf("錄音中再 Start 不該開新檔：%v", files)
	}
	g.rec.Stop()
}
