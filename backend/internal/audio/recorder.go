package audio

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// CaptureFunc 開始擷取：回傳 channels 聲道、S32_LE、rate 取樣率的原始資料流；Close 結束擷取。
type CaptureFunc func(rate, channels int) (io.ReadCloser, error)

// CaptureChannels：PDM 麥克風一次讀 8 聲道（設計文件 §3、§7.1）。
const CaptureChannels = 8

type RecorderConfig struct {
	Rate       int
	Channel    int
	Gain       float64
	HighpassHz float64
}

// Recorder 是錄音狀態機：idle → recording ⇄ paused → idle（設計文件 §7.1）。
type Recorder struct {
	capture CaptureFunc
	lib     Library
	cfg     RecorderConfig
	onError func(file string, err error)

	// FlushEvery：多久把檔頭長度寫回並 fsync 一次。
	FlushEvery time.Duration
	// chunkDone 只給測試用：每處理完一塊資料呼叫一次。
	chunkDone func()

	mu       sync.Mutex
	state    string
	w        *Writer
	marks    []float64
	src      io.ReadCloser
	stopping bool
	done     chan struct{}
}

func NewRecorder(capture CaptureFunc, lib Library, cfg RecorderConfig, onError func(file string, err error)) *Recorder {
	return &Recorder{capture: capture, lib: lib, cfg: cfg, onError: onError, FlushEvery: 5 * time.Second, state: "idle"}
}

func (r *Recorder) Rate() int { return r.cfg.Rate }

// Start 只在 idle 時有效；開檔或啟動擷取失敗就回傳錯誤、不留下空檔。
func (r *Recorder) Start(now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != "idle" {
		return nil
	}
	path, err := r.lib.NewPath(now)
	if err != nil {
		return err
	}
	w, err := Create(path, Format{Rate: r.cfg.Rate, Channels: 1})
	if err != nil {
		return err
	}
	src, err := r.capture(r.cfg.Rate, CaptureChannels)
	if err != nil {
		w.Close()
		os.Remove(path)
		return err
	}
	r.w, r.src, r.marks, r.stopping = w, src, []float64{}, false
	r.state = "recording"
	r.done = make(chan struct{})
	go r.loop(w, src, r.done)
	return nil
}

// loop 讀擷取資料、轉換、寫檔；暫停中讀到的資料直接丟掉，所以繼續錄音時沒有延遲。
func (r *Recorder) loop(w *Writer, src io.Reader, done chan struct{}) {
	defer close(done)
	cond := NewConditioner(r.cfg.Channel, CaptureChannels, r.cfg.Gain, r.cfg.HighpassHz, r.cfg.Rate)
	frame := CaptureChannels * 4
	buf := make([]byte, frame*r.cfg.Rate/50) // 20ms
	var rest []byte
	lastFlush := time.Now()
	for {
		n, err := src.Read(buf)
		if n > 0 {
			data := append(rest, buf[:n]...)
			full := len(data) / frame * frame
			pcm := cond.Convert(data[:full])
			rest = append([]byte(nil), data[full:]...)
			r.mu.Lock()
			if r.state == "recording" {
				if werr := w.Write(pcm); werr != nil && err == nil {
					err = werr
				}
			}
			if time.Since(lastFlush) >= r.FlushEvery {
				w.Flush()
				lastFlush = time.Now()
			}
			r.mu.Unlock()
			if r.chunkDone != nil {
				r.chunkDone()
			}
		}
		if err != nil {
			r.mu.Lock()
			stopping := r.stopping
			r.mu.Unlock()
			if !stopping {
				r.fail(err)
			}
			return
		}
	}
}

// fail：擷取程序意外結束（或寫檔失敗）。保存已錄的部分，再通知呼叫者。
func (r *Recorder) fail(err error) {
	r.mu.Lock()
	if r.state == "idle" {
		r.mu.Unlock()
		return
	}
	src := r.src
	file := r.finishLocked()
	r.mu.Unlock()
	src.Close() // 回收擷取程序
	if r.onError != nil {
		r.onError(file, err)
	}
}

// finishLocked 寫完檔頭和標記、回到 idle，回傳檔名。呼叫者持有鎖。
func (r *Recorder) finishLocked() string {
	path := r.w.Path()
	r.w.Close()
	WriteMarks(path, r.marks)
	r.state, r.w, r.src, r.marks = "idle", nil, nil, nil
	return filepath.Base(path)
}

// Stop 結束錄音並保存，回傳檔名；不在錄音中時回傳 false。
func (r *Recorder) Stop() (string, bool) {
	r.mu.Lock()
	if r.state == "idle" {
		r.mu.Unlock()
		return "", false
	}
	r.stopping = true
	src, done := r.src, r.done
	r.mu.Unlock()
	src.Close() // 結束 arecord；讀取迴圈會因讀取錯誤而結束
	<-done
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == "idle" {
		return "", false
	}
	return r.finishLocked(), true
}

func (r *Recorder) Pause() bool  { return r.swap("recording", "paused") }
func (r *Recorder) Resume() bool { return r.swap("paused", "recording") }

func (r *Recorder) swap(from, to string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != from {
		return false
	}
	r.state = to
	return true
}

// Mark 記下目前的時長，並立刻寫進標記檔（設計文件 §7.1）。
func (r *Recorder) Mark() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == "idle" {
		return false
	}
	r.marks = append(r.marks, r.elapsedLocked())
	WriteMarks(r.w.Path(), r.marks)
	return true
}

func (r *Recorder) Status() (state string, elapsed float64, marks int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, r.elapsedLocked(), len(r.marks)
}

func (r *Recorder) elapsedLocked() float64 {
	if r.w == nil {
		return 0
	}
	return float64(r.w.Frames()) / float64(r.cfg.Rate)
}

type proc struct {
	cmd *exec.Cmd
	io.Reader
}

func (p *proc) Close() error {
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
	p.cmd.Wait()
	return nil
}

// ArecordCapture 從 PDM 麥克風（hw:2,0）擷取原始資料。
func ArecordCapture(rate, channels int) (io.ReadCloser, error) {
	cmd := exec.Command("arecord", "-q", "-D", "hw:2,0", "-c", strconv.Itoa(channels),
		"-f", "S32_LE", "-r", strconv.Itoa(rate), "-t", "raw")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &proc{cmd: cmd, Reader: out}, nil
}

// ArecordCaptureLowLatency 和 ArecordCapture 一樣，但每 5ms 交一次資料（-F 5000），Wi-Fi 推流用（E1 接入 Voxa 設計 §8.1）。
func ArecordCaptureLowLatency(rate, channels int) (io.ReadCloser, error) {
	cmd := exec.Command("arecord", "-q", "-D", "hw:2,0", "-c", strconv.Itoa(channels),
		"-f", "S32_LE", "-r", strconv.Itoa(rate), "-F", "5000", "-t", "raw")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &proc{cmd: cmd, Reader: out}, nil
}
