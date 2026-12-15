package audio

import (
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Sink 是播放輸出（aplay 的標準輸入）。Drain：關掉輸入、等它播完；Kill：立刻結束。
type Sink interface {
	io.Writer
	Drain() error
	Kill()
}

type SinkFunc func(rate int) (Sink, error)

// PlayerStatus 是播放器狀態；沒打開過檔案時 File 是空字串。
type PlayerStatus struct {
	File  string
	State string // "playing" 或 "paused"
	Pos   float64
	Dur   float64
	Marks []float64
}

// Player 依實際時間的節奏餵資料給 Sink，最多超前 Lead，所以調音量、暫停、拖進度都在約 0.1 秒內生效（設計文件 §7.3）。
type Player struct {
	open     SinkFunc
	onChange func()
	Chunk    time.Duration
	Lead     time.Duration

	mu       sync.Mutex
	tr       *Track
	state    string
	pos      float64 // 暫停時的位置
	startPos float64 // 這次開始播放的位置
	startAt  time.Time
	written  float64 // 這次已送出的秒數
	gain     float64
	stop     chan struct{}
	done     chan struct{}
}

func NewPlayer(open SinkFunc, onChange func()) *Player {
	return &Player{open: open, onChange: onChange, Chunk: 20 * time.Millisecond, Lead: 100 * time.Millisecond, gain: VolumeGain(0.6)}
}

func (p *Player) SetVolume(v float64) {
	p.mu.Lock()
	p.gain = VolumeGain(v)
	p.mu.Unlock()
}

// Open 停掉原本的播放，從頭播放新檔案。
func (p *Player) Open(t Track) error {
	p.halt()
	p.mu.Lock()
	p.tr, p.pos = &t, 0
	p.mu.Unlock()
	return p.Play()
}

// Play：已經在播就什麼都不做；位置在結尾就從頭開始。
func (p *Player) Play() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tr == nil || p.state == "playing" {
		return nil
	}
	if p.pos >= p.tr.Dur {
		p.pos = 0
	}
	sink, err := p.open(p.tr.Format.Rate)
	if err != nil {
		p.state = "paused"
		return err
	}
	p.state, p.startPos, p.startAt, p.written = "playing", p.pos, time.Now(), 0
	p.stop, p.done = make(chan struct{}), make(chan struct{})
	go p.feed(*p.tr, p.startPos, sink, p.stop, p.done)
	return nil
}

func (p *Player) Pause() { p.halt() }

// halt 停止送資料並結束 aplay，位置停在當下。
func (p *Player) halt() {
	p.mu.Lock()
	if p.state != "playing" {
		p.mu.Unlock()
		return
	}
	p.pos = p.curPosLocked()
	p.state = "paused"
	stop, done := p.stop, p.done
	p.mu.Unlock()
	close(stop)
	<-done
}

// Seek 限制在 0 到結尾之間；播放中就從新位置重開（拖到結尾則停在結尾）。
func (p *Player) Seek(pos float64) {
	p.mu.Lock()
	if p.tr == nil {
		p.mu.Unlock()
		return
	}
	pos = math.Max(0, math.Min(pos, p.tr.Dur))
	playing, dur := p.state == "playing", p.tr.Dur
	p.mu.Unlock()
	if playing {
		p.halt()
	}
	p.mu.Lock()
	p.pos = pos
	p.mu.Unlock()
	if playing && pos < dur {
		p.Play()
	}
}

func (p *Player) PrevMark() {
	st := p.Status()
	if st.File == "" {
		return
	}
	p.Seek(PrevMarkPos(st.Pos, st.Marks))
}

// PrevMarkPos：跳到 pos−1 秒以前的最後一個標記；沒有就後退 10 秒，最少到 0（設計文件 §7.3）。
func PrevMarkPos(pos float64, marks []float64) float64 {
	best := -1.0
	for _, m := range marks {
		if m < pos-1 && m > best {
			best = m
		}
	}
	if best >= 0 {
		return best
	}
	return math.Max(0, pos-10)
}

func (p *Player) Status() PlayerStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tr == nil {
		return PlayerStatus{}
	}
	return PlayerStatus{File: p.tr.File, State: p.state, Pos: p.curPosLocked(), Dur: p.tr.Dur,
		Marks: append([]float64{}, p.tr.Marks...)}
}

// curPosLocked：播放中 = 開始位置 + 經過的實際時間，上限是已送出的長度和結尾。
func (p *Player) curPosLocked() float64 {
	if p.state != "playing" {
		return p.pos
	}
	el := time.Since(p.startAt).Seconds()
	if el > p.written {
		el = p.written
	}
	return math.Min(p.startPos+el, p.tr.Dur)
}

func (p *Player) feed(t Track, from float64, sink Sink, stop, done chan struct{}) {
	defer close(done)
	f, err := os.Open(t.Path)
	if err != nil {
		sink.Kill()
		p.ended(done, false)
		return
	}
	defer f.Close()
	bpf := t.Format.BytesPerFrame()
	f.Seek(HeaderSize+int64(from*float64(t.Format.Rate))*int64(bpf), io.SeekStart)
	chunk := make([]byte, int(float64(t.Format.Rate)*p.Chunk.Seconds())*bpf)
	start := time.Now()
	sent := 0.0
	for {
		select {
		case <-stop:
			sink.Kill()
			return
		default:
		}
		n, rerr := io.ReadFull(f, chunk)
		n -= n % bpf
		if n > 0 {
			p.mu.Lock()
			g := p.gain
			p.mu.Unlock()
			buf := append([]byte(nil), chunk[:n]...)
			ScaleS16(buf, g)
			if t.Format.Channels == 1 {
				buf = MonoToStereo(buf)
			}
			for sent-time.Since(start).Seconds() > p.Lead.Seconds() { // 最多超前 Lead
				select {
				case <-stop:
					sink.Kill()
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
			if _, werr := sink.Write(buf); werr != nil {
				sink.Kill()
				p.ended(done, false)
				return
			}
			sent += float64(n/bpf) / float64(t.Format.Rate)
			p.mu.Lock()
			if p.done == done {
				p.written = sent
			}
			p.mu.Unlock()
		}
		if rerr != nil { // io.EOF 或 io.ErrUnexpectedEOF：資料送完了
			sink.Drain()
			p.ended(done, true)
			return
		}
	}
}

// ended：這次播放自己結束了（播完或出錯）。期間如果沒被 halt，狀態改成 paused 並通知。
func (p *Player) ended(done chan struct{}, finished bool) {
	p.mu.Lock()
	if p.done != done || p.state != "playing" {
		p.mu.Unlock()
		return
	}
	pos := p.curPosLocked()
	if finished {
		pos = p.tr.Dur
	}
	p.state, p.pos = "paused", pos
	p.mu.Unlock()
	if p.onChange != nil {
		p.onChange()
	}
}

type aplay struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}

func (a *aplay) Write(b []byte) (int, error) { return a.in.Write(b) }

func (a *aplay) Drain() error {
	a.in.Close()
	return a.cmd.Wait()
}

func (a *aplay) Kill() {
	a.in.Close()
	terminate(a.cmd, time.Second)
}

// terminate 先送 SIGTERM 讓程序自己關好音效裝置，grace 之後還沒結束才 SIGKILL，並等它真的結束。
// aplay 被 SIGKILL 時，dshare 的聲道綁定要過約 50ms 才釋放，這段期間開新的 aplay 會失敗
// （"destination channel specified in bindings is already used"），播放中拖進度就會變成暫停。
func terminate(cmd *exec.Cmd, grace time.Duration) {
	if cmd.Process == nil {
		return
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(grace):
		cmd.Process.Kill()
		<-exited
	}
}

// AplaySink 送到機身喇叭：plug:real_playback 是直接到 codec 的那條路（設計文件 §3）。
func AplaySink(rate int) (Sink, error) {
	cmd := exec.Command("aplay", "-q", "-D", "plug:real_playback", "-t", "raw", "-f", "S16_LE",
		"-c", "2", "-r", strconv.Itoa(rate))
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &aplay{cmd: cmd, in: in}, nil
}
