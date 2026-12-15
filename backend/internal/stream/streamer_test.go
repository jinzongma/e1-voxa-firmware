package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

// fakeCapture 是假的 arecord：測試用 feed 寫入 2 聲道 S32_LE，第 0 聲道的值是 1、2、3…（放在高 24 位）。
type fakeCapture struct {
	mu    sync.Mutex
	w     *io.PipeWriter
	r     *io.PipeReader
	rates []int
	val   int32
}

func (f *fakeCapture) open(rate, channels int) (io.ReadCloser, error) {
	if channels != StreamChannels {
		return nil, errors.New("聲道數不對")
	}
	r, w := io.Pipe()
	f.mu.Lock()
	f.r, f.w, f.rates = r, w, append(f.rates, rate)
	f.mu.Unlock()
	return r, nil
}

func (f *fakeCapture) writer() *io.PipeWriter {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.w
}

func (f *fakeCapture) feed(n int) error {
	b := make([]byte, n*8)
	for i := 0; i < n; i++ {
		f.val++
		binary.LittleEndian.PutUint32(b[i*8:], uint32(f.val<<8))
	}
	_, err := f.writer().Write(b)
	return err
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("等不到：%s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type rig struct {
	s   *Streamer
	fc  *fakeCapture
	ln  net.Listener
	key []byte

	cancel context.CancelFunc
}

// newRig：會話有效、允許擷取，而且錄音鍵按著，所以擷取一直開著（多數測試直接餵取樣）。
func newRig(t *testing.T) *rig {
	t.Helper()
	r := newIdleRig(t)
	r.s.KeyDown()
	waitFor(t, "開始擷取", func() bool { return r.fc.writer() != nil })
	return r
}

// newIdleRig：會話有效、允許擷取，但錄音鍵沒按著、也沒開麥：arecord 不該開。
func newIdleRig(t *testing.T) *rig {
	t.Helper()
	fc := &fakeCapture{}
	// 背景 goroutine 在測試結束後還可能寫日誌（例如收尾時的寫入失敗），結束後就不能再呼叫 t.Logf。
	var logMu sync.Mutex
	done := false
	t.Cleanup(func() { logMu.Lock(); done = true; logMu.Unlock() })
	logf := func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		if !done {
			t.Logf(format, args...)
		}
	}
	s := New(fc.open, Config{Rate: 48000, Channel: 0, Gain: 1, HighpassHz: 0}, logf)
	s.warmupMs = 0 // 多數測試直接餵有值的取樣；歸零另有專門的測試
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(func() { s.SetSession(nil) }) // 先於 cancel 執行：關連線、停擷取，背景 goroutine 才不會拖到測試結束後
	go s.Serve(ctx, ln)
	r := &rig{s: s, fc: fc, ln: ln, key: bytes.Repeat([]byte{7}, 32), cancel: cancel}
	s.SetSession(r.key)
	s.SetCapture(true)
	return r
}

// capturing：arecord 現在開著。
func (r *rig) capturing() bool {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.src != nil
}

// opens：開過幾次 arecord。
func (r *rig) opens() int {
	r.fc.mu.Lock()
	defer r.fc.mu.Unlock()
	return len(r.fc.rates)
}

// setLinger 縮短放開錄音鍵後的寬限，測試不必等 1 秒。
func (r *rig) setLinger(d time.Duration) {
	r.s.mu.Lock()
	r.s.armLinger = d
	r.s.mu.Unlock()
}

func (r *rig) captured() uint64 {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.pump.NextIndex()
}

func (r *rig) feed(t *testing.T, n int) {
	t.Helper()
	want := r.captured() + uint64(n)
	if err := r.fc.feed(n); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "取樣進緩衝", func() bool { return r.captured() == want })
}

func (r *rig) dial(t *testing.T, resume uint64) *Client {
	t.Helper()
	c, err := Dial(r.ln.Addr().String(), r.key, resume, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// recv 一直收到 audio 的下一個編號等於 until（或收到 end）。回傳收到的封包種類和最後的編號。
func recv(t *testing.T, c *Client, next uint64, until uint64) ([]Type, uint64) {
	t.Helper()
	var types []Type
	for next < until {
		h, pl, err := c.Next(time.Second)
		if err != nil {
			t.Fatalf("收：%v（已收到 %v）", err, types)
		}
		types = append(types, h.Type)
		switch h.Type {
		case TypeStart:
			next = h.Index
		case TypeAudio:
			if h.Index != next {
				t.Fatalf("跳號：%d，要 %d", h.Index, next)
			}
			for k, v := range S24LE(pl) {
				if v != int32(next)+int32(k)+1 {
					t.Fatalf("編號 %d 的取樣是 %d", next+uint64(k), v)
				}
			}
			next += uint64(len(pl) / 3)
		case TypeEnd:
			return types, h.Index
		}
	}
	return types, next
}

func TestStreamEndToEnd(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	types, next := recv(t, c, 0, 4800)
	if types[0] != TypeStart || next != 4800 {
		t.Fatalf("%v %d", types, next)
	}
	r.feed(t, 2400)
	r.s.MicOff(10) // 再送 480 個
	r.feed(t, 1000)
	types, end := recv(t, c, next, 1<<62)
	if types[len(types)-1] != TypeEnd || end != 7200+480 {
		t.Fatalf("end 編號 %d：%v", end, types)
	}
}

func TestStreamResumeAfterDrop(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	_, next := recv(t, c, 0, 4800)
	c.Close()
	r.feed(t, 4800) // 斷線的時候還在說話
	c2 := r.dial(t, next)
	types, got := recv(t, c2, next, 9600)
	if types[0] != TypeStart || got != 9600 {
		t.Fatalf("續傳要從 %d 接著送：%v %d", next, types, got)
	}
}

func TestStreamRejectsWrongKeyAndReplacesOldConn(t *testing.T) {
	r := newRig(t)
	if _, err := Dial(r.ln.Addr().String(), make([]byte, 32), 0, time.Second); err == nil {
		t.Fatal("金鑰錯要被拒")
	}
	c1 := r.dial(t, 0)
	r.dial(t, 0)
	if _, _, err := c1.Next(2 * time.Second); err == nil {
		t.Fatal("新的連線要取代舊的：舊的應該被關掉")
	}
}

func TestStreamPingsWhenIdle(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	h, _, err := c.Next(1500 * time.Millisecond)
	if err != nil || h.Type != TypePing {
		t.Fatalf("沒開麥時每秒一個 ping：%+v %v", h, err)
	}
}

func TestStreamSessionEndClosesEverything(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.s.SetSession(nil)
	if _, _, err := c.Next(time.Second); err == nil {
		t.Fatal("會話結束要關連線")
	}
	if err := r.fc.feed(1); err == nil {
		t.Fatal("會話結束要停止擷取")
	}
	if _, err := Dial(r.ln.Addr().String(), r.key, 0, time.Second); err == nil {
		t.Fatal("沒有會話時不接受連線")
	}
}

func TestStreamRateChangeWaitsForEnd(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.feed(t, 2400)
	r.s.MicOn(0, false)
	_, next := recv(t, c, 0, 2400)
	r.s.SetConfig(Config{Rate: 96000, Gain: 1})
	r.feed(t, 240) // 開著麥：還是 48k
	r.fc.mu.Lock()
	during := slices.Clone(r.fc.rates)
	r.fc.mu.Unlock()
	if !slices.Equal(during, []int{48000}) {
		t.Fatalf("開著麥時不能換取樣率：%v", during)
	}
	r.s.MicOff(0)
	recv(t, c, next, 1<<62)
	waitFor(t, "關麥後用 96k 重開擷取", func() bool {
		r.fc.mu.Lock()
		defer r.fc.mu.Unlock()
		return slices.Equal(r.fc.rates, []int{48000, 96000})
	})
}

func TestStreamLevel(t *testing.T) {
	r := newRig(t)
	var mu sync.Mutex
	var peaks []float64
	r.s.mu.Lock()
	r.s.OnLevel = func(peak, elapsed float64) { mu.Lock(); peaks = append(peaks, peak); mu.Unlock() }
	r.s.mu.Unlock()
	r.feed(t, 480)
	r.s.MicOn(0, false)
	time.Sleep(70 * time.Millisecond)
	r.feed(t, 480)
	mu.Lock()
	defer mu.Unlock()
	if len(peaks) != 1 || peaks[0] <= 0 {
		t.Fatalf("開麥後約每 66ms 回報一次峰值：%v", peaks)
	}
}

func TestStreamCaptureRetryNotDuplicated(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	s := New(func(rate, ch int) (io.ReadCloser, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return nil, errors.New("開不起來")
	}, Config{Rate: 48000, Gain: 1}, func(string, ...any) {})
	t.Cleanup(func() { s.SetSession(nil) })
	s.SetSession(bytes.Repeat([]byte{7}, 32))
	s.SetCapture(true)
	s.KeyDown() // 按著錄音鍵才會去開擷取
	for g := 2.0; g < 5; g++ {
		s.SetConfig(Config{Rate: 48000, Gain: g})
	}
	get := func() int { mu.Lock(); defer mu.Unlock(); return calls }
	before := get()
	time.Sleep(1300 * time.Millisecond)
	if n := get() - before; n > 1 {
		t.Fatalf("擷取失敗時同時只能有一個重試計時器：1.3 秒內重試了 %d 次", n)
	}
}

func TestStreamSetCaptureFalseAppliesPendingConfig(t *testing.T) {
	r := newRig(t)
	r.feed(t, 240)
	r.s.MicOn(0, false)
	r.s.SetConfig(Config{Rate: 96000, Gain: 1})
	r.s.SetCapture(false)
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.s.cfg.Rate != 96000 || r.s.pending != nil || r.s.pump.Rate() != 96000 {
		t.Fatalf("讓出麥克風後等著的設定要套用：%+v %v", r.s.cfg, r.s.pending)
	}
}

func TestStreamNoWakeupWhenMicOff(t *testing.T) {
	r := newRig(t) // 沒有連線，沒有人消耗 wake
	r.feed(t, 480)
	if n := len(r.s.wake); n != 0 {
		t.Fatalf("沒開麥時取樣進來不該叫醒寫入迴圈")
	}
}

func TestStreamCtxCancelClosesConn(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.cancel()
	deadline := time.Now().Add(3 * time.Second)
	for { // 取消後只能收到 ping；讀逾時不算數，要讀到連線被關掉的錯誤
		_, _, err := c.Next(500 * time.Millisecond)
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("ctx 結束要關掉已驗證的連線")
		}
	}
}

// 握手途中結束 ctx 或會話：這條連線不能在之後被當成驗證過的連線裝上去（不能收到 0x01，也不能有 ping）。
func TestStreamHandshakeInFlightDroppedOnEnd(t *testing.T) {
	for name, end := range map[string]func(*rig){
		"ctx":  func(r *rig) { r.cancel() },
		"會話結束": func(r *rig) { r.s.SetSession(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			c, err := net.Dial("tcp", r.ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			nonce := make([]byte, ChallengeSize)
			if _, err := io.ReadFull(c, nonce); err != nil {
				t.Fatal(err)
			}
			end(r) // 握手卡在等 Voxa 的回應
			resp := append(AuthMAC(r.key, nonce), make([]byte, 8)...)
			c.Write(resp)
			c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			got, _ := io.ReadAll(c)
			if len(got) != 0 {
				t.Fatalf("結束之後不能再回應或送東西：%v", got)
			}
		})
	}
}

func TestStreamCaptureOffCancelsRetry(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	s := New(func(rate, ch int) (io.ReadCloser, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return nil, errors.New("開不起來")
	}, Config{Rate: 48000, Gain: 1}, func(string, ...any) {})
	t.Cleanup(func() { s.SetSession(nil) })
	s.SetSession(bytes.Repeat([]byte{7}, 32))
	s.KeyDown() // 按著錄音鍵才會去開擷取
	s.SetCapture(true)
	s.SetCapture(false)
	s.mu.Lock()
	pending := s.retry != nil
	s.mu.Unlock()
	if pending {
		t.Fatal("關掉擷取要取消等著的重試")
	}
	s.SetCapture(true) // 馬上再開：要立刻試，不能被舊的計時器擋住
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 2 {
		t.Fatalf("再開擷取要立刻試一次：%d", n)
	}
	time.Sleep(1200 * time.Millisecond)
	mu.Lock()
	n = calls
	mu.Unlock()
	if n != 3 { // 只有新的計時器響了一次；舊的已經作廢
		t.Fatalf("只該有一條重試：%d 次呼叫", n)
	}
}

// 讓出麥克風（例如 Wi-Fi 沒有 IP）不能清掉句子：連上之後還要送 u1 的 end；換會話才清。
func TestStreamSetCaptureFalseKeepsUtterancesSetSessionClears(t *testing.T) {
	r := newRig(t)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	r.s.SetCapture(false)
	r.s.mu.Lock()
	n, active := len(r.s.pump.utts), r.s.pump.Active()
	closed := n > 0 && r.s.pump.utts[n-1].hasEnd
	r.s.mu.Unlock()
	if n != 1 || !active || !closed {
		t.Fatalf("SetCapture(false) 要在目前的位置結束這一句並留著：%d 句、active %v、已關 %v", n, active, closed)
	}
	r.s.SetSession(nil)
	r.s.mu.Lock()
	n = len(r.s.pump.utts)
	r.s.mu.Unlock()
	if n != 0 {
		t.Fatalf("換會話要清掉句子：%d", n)
	}
}

// 開著麥時擷取被中斷（Wi-Fi 沒有 IP）又回來：第一句在中斷點結束，回來後接著開新的一句，
// 之後的 MicOff 才有對應的一句可以收尾（I1）。
func TestStreamMicResumesAfterCaptureInterruption(t *testing.T) {
	r := newRig(t)
	c := r.dial(t, 0)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	old := r.fc.writer()
	r.s.SetCapture(false)
	r.s.SetCapture(true)
	waitFor(t, "重新開始擷取", func() bool { return r.fc.writer() != old })
	r.feed(t, 48000)
	r.s.MicOff(0)
	var frames []Frame
	ends := 0
	for ends < 2 {
		h, pl, err := c.Next(time.Second)
		if err != nil {
			t.Fatalf("收：%v（已收到 %s）", err, wire(frames))
		}
		frames = append(frames, Frame{Type: h.Type, Index: h.Index, Payload: pl})
		if h.Type == TypeEnd {
			ends++
		}
	}
	expectWire(t, frames, "S2400 A2400-4800 E4800 S4800 A4800-52800 E52800")
}

// 麥已經關了（MicOff）才中斷：擷取回來不能多開一句。
func TestStreamNoMicResumeAfterMicOff(t *testing.T) {
	r := newRig(t)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	r.s.MicOff(0)
	r.s.SetCapture(false)
	r.s.SetCapture(true)
	r.s.mu.Lock()
	n := len(r.s.pump.utts)
	r.s.mu.Unlock()
	if n != 1 {
		t.Fatalf("麥關了就不該接著開新的一句：%d 句", n)
	}
}

// 每次擷取開始的前 25ms 取樣歸零（arecord 的啟動瞬變，真機量到只有 10–15ms），編號照算（M2）。
func TestStreamWarmupSamplesZeroed(t *testing.T) {
	r := newRig(t)
	r.s.mu.Lock()
	r.s.warmupMs = warmupMs
	r.s.mu.Unlock()
	old := r.fc.writer()
	r.s.SetCapture(false)
	r.s.SetCapture(true)
	waitFor(t, "重新開始擷取", func() bool { return r.fc.writer() != old })
	r.fc.val = 1000
	r.feed(t, 4800) // 前 1200 個（25ms）要變成 0
	r.s.mu.Lock()
	buf := make([]int32, 4800)
	r.s.pump.ring.Read(0, buf)
	r.s.mu.Unlock()
	for i, v := range buf {
		if i < 1200 && v != 0 {
			t.Fatalf("編號 %d 在暖機期間要是 0：%d", i, v)
		}
		if i >= 1200 && v == 0 {
			t.Fatalf("編號 %d 不該被歸零", i)
		}
	}
}

// 共用同一個 Opener 重連：E1 的計數跨連線一直往上，所以續傳照常收得到；
// 用新的 Opener 才收得到「重設後的計數」，共用的會拒絕（M8）。
func TestDialWithSharedOpenerAcrossReconnect(t *testing.T) {
	r := newRig(t)
	o, err := NewOpener(r.key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := DialWith(r.ln.Addr().String(), r.key, 0, time.Second, o)
	if err != nil {
		t.Fatal(err)
	}
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	if _, _, err := c.Next(time.Second); err != nil {
		t.Fatal(err)
	}
	c.Close()
	// 重設計數器（新的會話金鑰以外的任何重設）：重做 sealer，同一把金鑰從 1 開始
	r.s.mu.Lock()
	r.s.sealer, _ = NewSealer(r.key)
	r.s.mu.Unlock()
	c2, err := DialWith(r.ln.Addr().String(), r.key, 0, time.Second, o)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, _, err := c2.Next(time.Second); err == nil {
		t.Fatal("計數器重設要被共用的 Opener 當成重放拒絕")
	}
}

// 麥已經用 MicOff 關掉（core 強制關麥也走這條）再中斷：擷取回來不能偷偷開新的一句（N1）。
func TestStreamMicOffBeforeInterruptionDoesNotResume(t *testing.T) {
	r := newRig(t)
	r.feed(t, 4800)
	r.s.MicOn(0, false)
	r.s.MicOff(0)
	r.s.SetCapture(false)
	r.s.SetCapture(true)
	r.s.mu.Lock()
	n, resume := len(r.s.pump.utts), r.s.resumeMic
	r.s.mu.Unlock()
	if n != 1 || resume {
		t.Fatalf("不能多開一句：%d 句、resumeMic %v", n, resume)
	}
}

// 會話有效、Wi-Fi 有 IP，但沒按錄音鍵、沒開麥：不開 arecord（省電，真機量過約 26 mA）。
func TestStreamNoCaptureWithoutKey(t *testing.T) {
	r := newIdleRig(t)
	if r.capturing() || r.opens() != 0 {
		t.Fatalf("沒按鍵不能開 arecord：開過 %d 次", r.opens())
	}
	r.s.SetCapture(false)
	r.s.SetCapture(true)
	r.s.SetConfig(Config{Rate: 96000, Gain: 1})
	if r.capturing() || r.opens() != 0 {
		t.Fatalf("切換擷取、換設定也不能開：開過 %d 次", r.opens())
	}
}

// 按下錄音鍵立刻開 arecord（不等 Voxa 的 mic on）；放開後寬限期內沒有 mic on 就關。
func TestStreamKeyDownStartsCaptureKeyUpStopsAfterLinger(t *testing.T) {
	r := newIdleRig(t)
	r.setLinger(300 * time.Millisecond)
	r.s.KeyDown()
	if !r.capturing() || r.opens() != 1 {
		t.Fatal("按下錄音鍵要立刻開 arecord")
	}
	r.feed(t, 480)
	r.s.KeyUp()
	if !r.capturing() {
		t.Fatal("放開後寬限期內要開著（Voxa 判斷單擊／雙擊之後才送 mic on）")
	}
	waitFor(t, "寬限到了關掉 arecord", func() bool { return !r.capturing() })
	if r.opens() != 1 {
		t.Fatalf("不能重開：%d", r.opens())
	}
}

// 寬限期內再按一次：取消寬限，按著就一直開著。
func TestStreamKeyDownAgainCancelsLinger(t *testing.T) {
	r := newIdleRig(t)
	r.setLinger(100 * time.Millisecond)
	r.s.KeyDown()
	r.s.KeyUp()
	r.s.KeyDown()
	time.Sleep(250 * time.Millisecond)
	if !r.capturing() || r.opens() != 1 {
		t.Fatalf("按著就要一直開著：開著 %v、開過 %d 次", r.capturing(), r.opens())
	}
}

// mic on 期間一直開著（寬限過了也是）；MicOff 之後等句尾 tail 錄完才關，end 照樣送得出去。
func TestStreamMicKeepsCaptureUntilTailCaptured(t *testing.T) {
	r := newIdleRig(t)
	r.setLinger(50 * time.Millisecond)
	r.s.KeyDown()
	r.feed(t, 4800)
	r.s.KeyUp()
	r.s.MicOn(0, false) // 從 2400 開始
	time.Sleep(200 * time.Millisecond)
	if !r.capturing() {
		t.Fatal("麥開著要一直擷取")
	}
	r.feed(t, 2400)
	r.s.MicOff(10) // 句尾 480 個：end = 7680
	if !r.capturing() {
		t.Fatal("句尾還沒錄不能關")
	}
	r.feed(t, 240)
	if !r.capturing() {
		t.Fatal("句尾錄了一半不能關")
	}
	r.feed(t, 240)
	waitFor(t, "句尾錄完關掉 arecord", func() bool { return !r.capturing() })
	c := r.dial(t, 0)
	types, end := recv(t, c, 0, 1<<62)
	if types[0] != TypeStart || types[len(types)-1] != TypeEnd || end != 7680 {
		t.Fatalf("擷取關了之後還要送完這一句：%v end %d", types, end)
	}
}

// tail 0：MicOff 後馬上關（沒按鍵、不在寬限內）。
func TestStreamMicOffWithoutTailStopsCaptureAtOnce(t *testing.T) {
	r := newIdleRig(t)
	r.s.MicOn(0, false)
	r.feed(t, 2400)
	r.s.MicOff(0)
	if r.capturing() {
		t.Fatal("句子已經錄完、沒有按鍵：要馬上關")
	}
}

// 沒按鍵時 Voxa 自己送 mic on（例如快捷鍵）也要開擷取。
func TestStreamMicOnWithoutKeyStartsCapture(t *testing.T) {
	r := newIdleRig(t)
	r.s.MicOn(0, false)
	if !r.capturing() || r.opens() != 1 {
		t.Fatal("Voxa 開麥要開擷取")
	}
	c := r.dial(t, 0)
	r.feed(t, 2400)
	types, next := recv(t, c, 0, 2400)
	if types[0] != TypeStart || next != 2400 {
		t.Fatalf("%v %d", types, next)
	}
}

// 第二次擷取：環裡還有第一次的聲音（編號接著算），新句子的起點不能早於第二次擷取開始的編號。
func TestStreamSecondCaptureDoesNotSendOldAudio(t *testing.T) {
	for _, viaKey := range []bool{true, false} {
		r := newIdleRig(t)
		r.setLinger(50 * time.Millisecond)
		r.s.KeyDown()
		r.feed(t, 4800) // 第一次擷取：0–4800，沒開麥
		r.s.KeyUp()
		waitFor(t, "第一次擷取結束", func() bool { return !r.capturing() })
		if viaKey {
			r.s.KeyDown() // 第二次擷取從 4800 開始
			r.s.MarkKey(1)
			r.feed(t, 960)
			r.s.MicOn(1, true)
		} else {
			r.s.MicOn(0, false) // 沒按鍵，Voxa 自己開麥
			r.feed(t, 960)
		}
		c := r.dial(t, 0)
		h, _, err := c.Next(time.Second)
		if err != nil || h.Type != TypeStart || h.Index != 4800 {
			t.Fatalf("按鍵 %v：句子要從第二次擷取開始的 4800 開始，不能送第一次的舊聲音：%+v %v", viaKey, h, err)
		}
		if _, next := recv(t, c, 4800, 5760); next != 5760 {
			t.Fatalf("按鍵 %v：%d", viaKey, next)
		}
	}
}

// 會話結束（或換會話）要回到「沒按著」：新的會話不能因為舊的按鍵狀態開著 arecord。
func TestStreamSetSessionResetsKey(t *testing.T) {
	r := newIdleRig(t)
	r.s.KeyDown()
	r.s.SetSession(nil)
	if r.capturing() {
		t.Fatal("會話結束要關擷取")
	}
	r.s.SetSession(r.key)
	if r.capturing() {
		t.Fatal("新的會話：錄音鍵不算按著")
	}
	r.s.KeyDown()
	r.s.KeyUp() // 寬限中換會話
	r.s.SetSession(bytes.Repeat([]byte{8}, 32))
	if r.capturing() {
		t.Fatal("換會話要取消寬限")
	}
}

// 沒按鍵、麥開著時擷取被中斷（Wi-Fi 沒有 IP）又回來：照舊開新的一句，擷取也要重開。
func TestStreamMicResumeWithoutKeyReopensCapture(t *testing.T) {
	r := newIdleRig(t)
	r.s.MicOn(0, false)
	r.feed(t, 4800)
	r.s.SetCapture(false)
	if r.capturing() {
		t.Fatal("讓出麥克風要關擷取")
	}
	r.s.SetCapture(true)
	if !r.capturing() || r.opens() != 2 {
		t.Fatal("麥還開著：擷取回來要重開")
	}
	r.s.mu.Lock()
	n, start := len(r.s.pump.utts), r.s.pump.utts[len(r.s.pump.utts)-1].start
	r.s.mu.Unlock()
	if n != 2 || start != 4800 {
		t.Fatalf("要在中斷點接著開新的一句：%d 句，起點 %d", n, start)
	}
}

// 擷取停了之後才連上（或重連）：積著的封包要一口氣送完，不能每秒只送 64 包。
func TestStreamBacklogDrainsAfterCaptureStops(t *testing.T) {
	r := newIdleRig(t)
	r.s.MicOn(0, false)
	r.feed(t, 48000) // 1 秒：200 包
	r.s.MicOff(0)
	if r.capturing() {
		t.Fatal("要已經停了擷取")
	}
	start := time.Now()
	c := r.dial(t, 0)
	types, end := recv(t, c, 0, 1<<62)
	if types[len(types)-1] != TypeEnd || end != 48000 {
		t.Fatalf("%d", end)
	}
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Fatalf("積著的封包送了 %v，太慢", d)
	}
}
